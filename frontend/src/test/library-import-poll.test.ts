import { describe, expect, it } from 'vitest'
import type {
  AutoMatchStatus,
  WatchFile,
  WatchFilesResponse,
  WatchScanStatus,
} from '../lib/api'
import {
  LIBRARY_IMPORT_ACTIVE_POLL_MS,
  LIBRARY_IMPORT_EXTRACTION_POLL_MS,
  LIBRARY_IMPORT_IDLE_POLL_MS,
  WATCH_FILES_WAKE_POLL_WINDOW_MS,
  libraryImportPollInterval,
} from '../lib/hooks'

function file(status: string | null): WatchFile {
  return {
    path: `/watch/${status ?? 'new'}.mkv`,
    filename: `${status ?? 'new'}.mkv`,
    file_size: 1,
    modified_at: '2026-01-02T03:04:05Z',
    candidate:
      status === null
        ? null
        : {
            id: 1,
            status,
            matched: true,
            state: 'approved',
            state_reason: '',
            library_title: 'Shrek',
            year: 2001,
            media_type: 'movie',
            season_number: null,
            episode_number: null,
            target_filename: 'Shrek (2001).mkv',
            target_path: '/media/Movies/Shrek (2001).mkv',
            arr_instance_id: 1,
            arr_instance_name: 'Radarr',
            root_folder: '/media/Movies',
            parsed_title: 'Shrek',
            parsed_year: 2001,
            target_languages: ['pl'],
            target_languages_known: true,
            vault_languages: [],
            tracks: [],
            language_assignments: [],
          },
  }
}

function listing(
  ...statuses: Array<string | null | { status: string | null; autoMatch?: AutoMatchStatus }>
): WatchFilesResponse {
  const autoMatch = statuses
    .map((entry) => (typeof entry === 'object' && entry !== null ? entry.autoMatch : undefined))
    .find((entry): entry is AutoMatchStatus => entry !== undefined)
  const files = statuses.map((entry) =>
    file(typeof entry === 'object' && entry !== null ? entry.status : entry),
  )
  return {
    watch_dir: '/watch',
    configured: true,
    scan_error: '',
    policy_error: '',
    items: files,
    ...(autoMatch === undefined ? {} : { auto_match: autoMatch }),
  }
}

function withWatchScan(response: WatchFilesResponse, watchScan: WatchScanStatus): WatchFilesResponse {
  return { ...response, watch_scan: watchScan }
}

// The source poll policy is pure, so it needs no query client or fake timers:
// an in-flight extraction (and the completed grace that follows it) or an
// active auto-match worker polls every 2 s; an in-flight extraction polls
// every 1 s, faster than the 2 s auto-match/scan cadence; Library Import can opt into a slow
// 5 s idle poll, while Dashboard's default stops entirely when idle.
describe('Library Import poll interval', () => {
  it('exposes the poll timing contract', () => {
    expect(LIBRARY_IMPORT_EXTRACTION_POLL_MS).toBe(1_000)
    expect(LIBRARY_IMPORT_ACTIVE_POLL_MS).toBe(2_000)
    expect(LIBRARY_IMPORT_IDLE_POLL_MS).toBe(5_000)
    expect(WATCH_FILES_WAKE_POLL_WINDOW_MS).toBe(15_000)
  })

  it('polls while a row is extracting or inside the completed grace, and stops otherwise by default', () => {
    expect(libraryImportPollInterval(undefined)).toBe(false)
    expect(libraryImportPollInterval(listing())).toBe(false)

    expect(libraryImportPollInterval(listing('extracting'))).toBe(1_000)
    expect(libraryImportPollInterval(listing('completed'))).toBe(1_000)
    expect(libraryImportPollInterval(listing('pending_approval', 'extracting'))).toBe(1_000)

    expect(libraryImportPollInterval(listing('pending_approval'))).toBe(false)
    expect(libraryImportPollInterval(listing(null))).toBe(false)
    expect(libraryImportPollInterval(listing('failed', 'ignored'))).toBe(false)

    expect(
      libraryImportPollInterval(
        listing('pending_approval', {
          status: null,
          autoMatch: { active: false, queued: 0 },
        }),
      ),
    ).toBe(false)
  })

  it('polls while the server reports auto-match activity', () => {
    expect(
      libraryImportPollInterval(
        listing({ status: null, autoMatch: { active: true, queued: 3 } }),
      ),
    ).toBe(2_000)
    expect(
      libraryImportPollInterval(
        listing({ status: 'pending_approval', autoMatch: { active: true, queued: 0 } }),
      ),
    ).toBe(2_000)
    expect(
      libraryImportPollInterval(
        listing({ status: null, autoMatch: { active: false, queued: 0 } }),
      ),
    ).toBe(false)
  })

  it('opts into a 5 s idle poll only when idlePoll is requested', () => {
    expect(libraryImportPollInterval(listing(), { idlePoll: true })).toBe(5_000)
    expect(libraryImportPollInterval(undefined, { idlePoll: true })).toBe(5_000)
    expect(libraryImportPollInterval(listing('pending_approval'), { idlePoll: true })).toBe(5_000)
    expect(
      libraryImportPollInterval(
        listing({ status: null, autoMatch: { active: false, queued: 0 } }),
        { idlePoll: true },
      ),
    ).toBe(5_000)
    expect(
      libraryImportPollInterval(
        listing({ status: 'pending_approval', autoMatch: { active: false, queued: 0 } }),
        { idlePoll: true },
      ),
    ).toBe(5_000)

    // Dashboard's default (and an explicit false) stays non-polling.
    expect(libraryImportPollInterval(listing(), { idlePoll: false })).toBe(false)
    expect(libraryImportPollInterval(listing('pending_approval'), { idlePoll: false })).toBe(false)

    // Active work and auto-match keep the 2 s cadence even with idlePoll on.
    expect(libraryImportPollInterval(listing('extracting'), { idlePoll: true })).toBe(1_000)
    expect(libraryImportPollInterval(listing('completed'), { idlePoll: true })).toBe(1_000)
    expect(
      libraryImportPollInterval(
        listing({ status: null, autoMatch: { active: true, queued: 0 } }),
        { idlePoll: true },
      ),
    ).toBe(2_000)
  })

  it('boosts opted-in idle polling to 2 s while scanning or files are settling', () => {
    const scanning = withWatchScan(listing(null), {
      scanning: true,
      pending_stability: 0,
      stability_window_ms: 4_000,
    })
    const settling = withWatchScan(listing(null), {
      scanning: false,
      pending_stability: 405,
      stability_window_ms: 4_000,
    })
    const scanIdle = withWatchScan(listing(), {
      scanning: false,
      pending_stability: 0,
      stability_window_ms: 4_000,
    })

    expect(libraryImportPollInterval(scanning, { idlePoll: true })).toBe(2_000)
    expect(libraryImportPollInterval(settling, { idlePoll: true })).toBe(2_000)
    expect(libraryImportPollInterval(scanIdle, { idlePoll: true })).toBe(5_000)

    // Scan-only status never enables Dashboard polling (idlePoll absent or false).
    expect(libraryImportPollInterval(scanning)).toBe(false)
    expect(libraryImportPollInterval(settling)).toBe(false)
    expect(libraryImportPollInterval(scanning, { idlePoll: false })).toBe(false)
    expect(libraryImportPollInterval(settling, { idlePoll: false })).toBe(false)
  })

  it('polls at 2 s while an optimistic wake window expects auto-match', () => {
    expect(libraryImportPollInterval(listing(), { expectingAutoMatch: true })).toBe(2_000)
    expect(
      libraryImportPollInterval(listing(), { idlePoll: true, expectingAutoMatch: true }),
    ).toBe(2_000)
    expect(
      libraryImportPollInterval(listing('pending_approval'), { expectingAutoMatch: true }),
    ).toBe(2_000)
    expect(libraryImportPollInterval(listing('extracting'), { expectingAutoMatch: false })).toBe(
      1_000,
    )
  })
})
