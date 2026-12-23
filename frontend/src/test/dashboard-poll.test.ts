import { describe, expect, it } from 'vitest'
import type {
  MuxQueueItem,
  MuxQueueResponse,
  SourceState,
  WatchFile,
  WatchFileCandidate,
  WatchFilesResponse,
  WatchFileTrack,
} from '../lib/api'
import {
  dashboardImportBuckets,
  dashboardMuxPollInterval,
  dashboardSummaryPollInterval,
  dashboardWorkItems,
  formatBytes,
  showLanguageBreakdown,
} from '../lib/dashboard'

function track(overrides: Partial<WatchFileTrack> = {}): WatchFileTrack {
  return {
    stream_index: 1,
    language: 'pl',
    language_raw: 'pol',
    title: '',
    codec: 'aac',
    channels: 2,
    channel_layout: 'stereo',
    wanted: true,
    mux: false,
    reuse_vault_track_id: 0,
    target_has: false,
    vault_has: false,
    reason: 'wanted_target_only',
    ...overrides,
  }
}

function candidate(overrides: Partial<WatchFileCandidate> = {}): WatchFileCandidate {
  return {
    id: 1,
    status: 'pending_approval',
    matched: true,
    state: 'ready',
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
    tracks: [track()],
    language_assignments: [],
    ...overrides,
  }
}

function watchFile(fileCandidate: WatchFileCandidate | null, id = 1): WatchFile {
  return {
    path: `/watch/${id}.mkv`,
    filename: `${id}.mkv`,
    file_size: 1,
    modified_at: '2026-12-20T10:00:00Z',
    candidate: fileCandidate,
  }
}

function listing(items: WatchFile[]): WatchFilesResponse {
  return {
    watch_dir: '/watch',
    configured: true,
    scan_error: '',
    policy_error: '',
    items,
  }
}

function muxRow(overrides: Partial<MuxQueueItem> = {}): MuxQueueItem {
  return {
    id: 1,
    state: 'queued',
    media_title: 'Shrek',
    media_year: 2001,
    media_type: 'movie',
    target_filename: 'Shrek (2001).mkv',
    target_path: '/media/Movies/Shrek (2001).mkv',
    source_filename: '',
    arr_instance_id: 0,
    arr_instance_name: '',
    root_folder: '',
    language: 'pl',
    language_name: 'Polish',
    calculated_offset_ms: 0,
    verdict: '',
    precision_ms: 0,
    state_reason: '',
    can_start: false,
    can_dismiss: false,
    can_hint: false,
    can_cancel: false,
    anchor_film_time_ms: 0,
    hint_count: 0,
    requested: false,
    ...overrides,
  }
}

function queue(...rows: MuxQueueItem[]): MuxQueueResponse {
  return { items: rows }
}

function stateOf(state: SourceState) {
  return candidate({ state })
}

describe('dashboardImportBuckets', () => {
  it('maps the Library Import listing to the four disjoint D3 buckets', () => {
    const items: WatchFile[] = [
      // Waiting for identification: no candidate plus the four identification states.
      watchFile(null, 1),
      watchFile(stateOf('not_picked_up'), 2),
      watchFile(stateOf('not_identified'), 3),
      watchFile(stateOf('not_in_library'), 4),
      watchFile(stateOf('needs_match'), 5),
      // Waiting for language: a fixable track still has an empty language.
      watchFile(
        candidate({
          state: 'ready',
          tracks: [track({ language: '', reason: 'untagged' })],
        }),
        6,
      ),
      watchFile(
        candidate({
          state: 'nothing_wanted',
          tracks: [track({ language: '', reason: 'wanted_target_only' })],
        }),
        7,
      ),
      // Ready to approve: commentary/duplicate empty tracks are not a gap.
      watchFile(
        candidate({
          state: 'ready',
          tracks: [track({ language: '', reason: 'commentary' })],
        }),
        8,
      ),
      watchFile(
        candidate({
          state: 'ready',
          tracks: [track({ language: '', reason: 'duplicate_language' })],
        }),
        9,
      ),
      watchFile(
        candidate({
          state: 'ready',
          tracks: [track({ language: 'pl', reason: 'wanted_target_only' })],
        }),
        10,
      ),
      // Parked: nothing_wanted without a gap, the three explicit parked states,
      // and any other non-terminal pending state.
      watchFile(stateOf('nothing_wanted'), 11),
      watchFile(stateOf('multi_episode_parked'), 12),
      watchFile(stateOf('target_missing'), 13),
      watchFile(stateOf('source_unreadable'), 14),
      watchFile(candidate({ state: 'some_new_pending' as SourceState }), 15),
      // Excluded: approved/extracting, completed grace, failed, rejected.
      watchFile(
        candidate({ state: 'approved', status: 'extracting' }),
        16,
      ),
      watchFile(candidate({ state: 'ready', status: 'extracting' }), 17),
      watchFile(candidate({ state: 'completed', status: 'completed' }), 18),
      watchFile(candidate({ state: 'failed', status: 'failed' }), 19),
      watchFile(candidate({ state: 'rejected', status: 'ignored' }), 20),
    ]

    expect(dashboardImportBuckets(items)).toEqual({
      identification: 5,
      language: 2,
      ready: 3,
      parked: 5,
    })
  })

  it('returns four zeroes for an empty listing', () => {
    expect(dashboardImportBuckets([])).toEqual({
      identification: 0,
      language: 0,
      ready: 0,
      parked: 0,
    })
  })
})

describe('dashboardMuxPollInterval', () => {
  it('polls 1 s while analyzing/muxing, 3 s for other live waiting rows, and stops when empty or waiting-only', () => {
    expect(dashboardMuxPollInterval(undefined)).toBe(false)
    expect(dashboardMuxPollInterval(queue())).toBe(false)

    expect(dashboardMuxPollInterval(queue(muxRow({ state: 'analyzing' })))).toBe(1_000)
    expect(dashboardMuxPollInterval(queue(muxRow({ state: 'muxing' })))).toBe(1_000)
    for (const state of ['queued', 'needs_review', 'ready_for_review']) {
      expect(dashboardMuxPollInterval(queue(muxRow({ state })))).toBe(3_000)
    }
    expect(
      dashboardMuxPollInterval(queue(muxRow({ state: 'held' }), muxRow({ id: 2, state: 'muxing' }))),
    ).toBe(1_000)

    expect(dashboardMuxPollInterval(queue(muxRow({ state: 'held' })))).toBe(false)
    expect(dashboardMuxPollInterval(queue(muxRow({ state: 'failed' })))).toBe(false)
    expect(
      dashboardMuxPollInterval(
        queue(
          muxRow({ state: 'failed' }),
          muxRow({ id: 2, state: 'held' }),
          muxRow({ id: 3, state: 'completed' }),
          muxRow({ id: 4, state: 'cancelled' }),
        ),
      ),
    ).toBe(false)
  })
})

describe('dashboardSummaryPollInterval', () => {
  it('polls every 5 s only while running work is active', () => {
    expect(dashboardSummaryPollInterval(true)).toBe(5_000)
    expect(dashboardSummaryPollInterval(false)).toBe(false)
  })
})

describe('dashboardWorkItems', () => {
  it('lists only extracting and analyzing/muxing work with stage/status and timestamps', () => {
    const watch = listing([
      watchFile(
        candidate({
          id: 11,
          status: 'extracting',
          state: 'approved',
          stage: 'verifying',
          started_at: '2026-12-20T10:00:00Z',
          library_title: 'Shrek',
          year: 2001,
        }),
        1,
      ),
      watchFile(
        candidate({
          id: 12,
          status: 'extracting',
          state: 'approved',
          stage: '',
          started_at: '2026-12-20T10:01:00Z',
          library_title: 'Dune',
          year: 2021,
        }),
        2,
      ),
      watchFile(candidate({ id: 13, status: 'pending_approval', state: 'ready' }), 3),
      watchFile(candidate({ id: 14, status: 'completed', state: 'completed' }), 4),
    ])
    const mux = queue(
      muxRow({
        id: 21,
        state: 'analyzing',
        media_title: 'The Office',
        media_type: 'series',
        season_number: 1,
        episode_number: 2,
        updated_at: '2026-12-20T10:02:00Z',
      }),
      muxRow({
        id: 22,
        state: 'muxing',
        media_title: 'Dune',
        media_year: 2021,
        updated_at: '2026-12-20T10:03:00Z',
      }),
      muxRow({ id: 23, state: 'queued' }),
      muxRow({ id: 24, state: 'ready_for_review' }),
      muxRow({ id: 25, state: 'needs_review' }),
      muxRow({ id: 26, state: 'held' }),
      muxRow({ id: 27, state: 'failed' }),
    )

    expect(dashboardWorkItems(watch, mux)).toEqual([
      {
        id: 'extraction-11',
        kind: 'extraction',
        title: 'Shrek (2001)',
        status: 'Verifying',
        since: '2026-12-20T10:00:00Z',
      },
      {
        id: 'extraction-12',
        kind: 'extraction',
        title: 'Dune (2021)',
        status: 'Starting',
        since: '2026-12-20T10:01:00Z',
      },
      {
        id: 'mux-21',
        kind: 'mux',
        title: 'The Office S1E2',
        status: 'Analysing',
        since: '2026-12-20T10:02:00Z',
      },
      {
        id: 'mux-22',
        kind: 'mux',
        title: 'Dune (2021)',
        status: 'Muxing',
        since: '2026-12-20T10:03:00Z',
      },
    ])
  })

  it('carries optional live progress on extracting and mux work items', () => {
    const watchProgress = {
      phase: 'extracting',
      label: 'Wrapping track 2 of 3',
      percent: 42.5,
    }
    const muxProgress = {
      phase: 'muxing',
      label: 'Muxing',
      percent: 70,
    }
    const watch = listing([
      watchFile(
        candidate({
          id: 11,
          status: 'extracting',
          state: 'approved',
          stage: 'extracting',
          started_at: '2026-12-20T10:00:00Z',
          progress: watchProgress,
        }),
        1,
      ),
    ])
    const mux = queue(
      muxRow({
        id: 21,
        state: 'muxing',
        updated_at: '2026-12-20T10:02:00Z',
        progress: muxProgress,
      }),
    )
    expect(dashboardWorkItems(watch, mux)).toEqual([
      {
        id: 'extraction-11',
        kind: 'extraction',
        title: 'Shrek (2001)',
        status: 'Extracting audio',
        since: '2026-12-20T10:00:00Z',
        progress: watchProgress,
      },
      {
        id: 'mux-21',
        kind: 'mux',
        title: 'Shrek (2001)',
        status: 'Muxing',
        since: '2026-12-20T10:02:00Z',
        progress: muxProgress,
      },
    ])
  })

  it('caps the running list at five items and handles missing responses', () => {
    const watch = listing(
      Array.from({ length: 7 }, (_, index) =>
        watchFile(
          candidate({ id: index + 1, status: 'extracting', state: 'approved' }),
          index + 1,
        ),
      ),
    )
    expect(dashboardWorkItems(watch, undefined)).toHaveLength(5)
    expect(dashboardWorkItems(undefined, undefined)).toEqual([])
  })
})

describe('showLanguageBreakdown', () => {
  it('shows only when more than one distinct concrete language is configured', () => {
    expect(showLanguageBreakdown(['pl', 'org'])).toBe(false)
    expect(showLanguageBreakdown(['pl', 'pl', 'org'])).toBe(false)
    expect(showLanguageBreakdown(['org'])).toBe(false)
    expect(showLanguageBreakdown([])).toBe(false)
    expect(showLanguageBreakdown(['pl', 'de'])).toBe(true)
    expect(showLanguageBreakdown(['pl', 'de', 'org'])).toBe(true)
    expect(showLanguageBreakdown(['pl', 'DE', 'org'])).toBe(true)
  })
})

describe('formatBytes', () => {
  it('renders null as a dash and humanises byte counts', () => {
    expect(formatBytes(null)).toBe('—')
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(1023)).toBe('1023 B')
    expect(formatBytes(1024)).toBe('1.0 KiB')
    expect(formatBytes(1536)).toBe('1.5 KiB')
    expect(formatBytes(1024 * 1024)).toBe('1.0 MiB')
    expect(formatBytes(2.5 * 1024 * 1024 * 1024)).toBe('2.5 GiB')
  })
})
