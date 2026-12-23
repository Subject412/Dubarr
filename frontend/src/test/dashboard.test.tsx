import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type {
  DashboardCoverageInstance,
  DashboardResponse,
  Health,
  MuxQueueItem,
  MuxQueueResponse,
  VaultRootHealth,
  WatchFile,
  WatchFileCandidate,
  WatchFileTrack,
  WatchFilesResponse,
} from '../lib/api'
import { useDashboardSummary } from '../lib/hooks'
import type { LibraryHealthInstance, LibraryHealthResponse } from '../lib/library'
import { DashboardPage } from '../pages/Dashboard'
import App from '../App'
import {
  emptyDashboardResponse,
  healthResponse,
  jsonResponse,
  libraryHealthResponse,
  libraryRootsResponse,
  renderWithProviders,
  watchFilesResponse,
} from './helpers'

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

function watchListing(
  items: WatchFile[],
  overrides: Partial<WatchFilesResponse> = {},
): WatchFilesResponse {
  return {
    watch_dir: '/watch',
    configured: true,
    scan_error: '',
    policy_error: '',
    items,
    ...overrides,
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

function coverageInstance(
  overrides: Partial<DashboardCoverageInstance> = {},
): DashboardCoverageInstance {
  return {
    kind: 'radarr',
    name: 'Radarr',
    configured: true,
    enabled: true,
    last_sync_at: '2026-12-20T11:00:00Z',
    last_attempt_at: '2026-12-20T11:00:00Z',
    last_ok: true,
    last_error: '',
    items_seen: 12,
    titles: 12,
    with_dub: 8,
    missing_wanted: 4,
    missing_by_language: [{ language: 'pl', titles: 4 }],
    ...overrides,
  }
}

function dashboardPayload({
  instances = [coverageInstance()],
  targetLanguages = ['pl', 'org'],
  vault = {},
  vaultRoot = {},
}: {
  instances?: DashboardCoverageInstance[]
  targetLanguages?: string[]
  vault?: Partial<DashboardResponse['vault']>
  vaultRoot?: Partial<VaultRootHealth>
} = {}): DashboardResponse {
  return {
    library: { instances, target_languages: targetLanguages },
    vault: {
      tracks: 5,
      complete_sets: 3,
      incomplete_sets: 1,
      size_bytes: 2 * 1024 * 1024 * 1024,
      missing_files: 0,
      ...vault,
    },
    health: {
      vault_root: {
        configured: true,
        available: true,
        free_bytes: 30 * 1024 * 1024 * 1024,
        total_bytes: 100 * 1024 * 1024 * 1024,
        error: '',
        ...vaultRoot,
      },
    },
  }
}

function healthPayload(overrides: Partial<Health> = {}): Health {
  return {
    status: 'ok',
    version: '0.9.0-test',
    db_ok: true,
    keyring_available: true,
    secrets_initialized: true,
    auth_initialized: true,
    tools: {
      ffmpeg: { available: true, version: '9.0', path: '/usr/bin/ffmpeg' },
      ffprobe: { available: true, version: '9.0', path: '/usr/bin/ffprobe' },
      mkvmerge: { available: true, version: '104', path: '/usr/bin/mkvmerge' },
    },
    ...overrides,
  }
}

function arrHealthInstance(
  overrides: Partial<LibraryHealthInstance> = {},
): LibraryHealthInstance {
  return {
    kind: 'radarr',
    name: 'Radarr',
    enabled: true,
    last_sync_at: '2026-12-20T11:00:00Z',
    last_attempt_at: '2026-12-20T11:00:00Z',
    last_ok: true,
    last_error: '',
    items_seen: 12,
    ...overrides,
  }
}

function libraryHealthPayload(
  instances: LibraryHealthInstance[] = [arrHealthInstance()],
  syncing = false,
): LibraryHealthResponse {
  return {
    instances,
    cache_items: instances.length,
    cache_movies: instances.filter((instance) => instance.kind === 'radarr').length,
    cache_series: instances.filter((instance) => instance.kind === 'sonarr').length,
    syncing,
  }
}

function defaultWatch(): WatchFilesResponse {
  return watchListing([
    watchFile(null, 1),
    watchFile(
      candidate({
        id: 2,
        state: 'ready',
        tracks: [track({ language: '', reason: 'untagged' })],
      }),
      2,
    ),
    watchFile(candidate({ id: 3, state: 'ready' }), 3),
    watchFile(candidate({ id: 4, state: 'target_missing' }), 4),
  ])
}

function mockDashboardFetch({
  dashboard = dashboardPayload(),
  health = healthPayload(),
  libraryHealth = libraryHealthPayload(),
  watch = defaultWatch(),
  mux = { items: [muxRow({ id: 1, state: 'held' }), muxRow({ id: 2, state: 'failed' })] },
}: {
  dashboard?: DashboardResponse
  health?: Health
  libraryHealth?: LibraryHealthResponse
  watch?: WatchFilesResponse
  mux?: MuxQueueResponse
} = {}) {
  const calls: string[] = []
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = new URL(String(input), 'http://localhost')
    calls.push(url.pathname)
    switch (url.pathname) {
      case '/api/dashboard':
        return jsonResponse(dashboard)
      case '/api/health':
        return jsonResponse(health)
      case '/api/library/health':
        return jsonResponse(libraryHealth)
      case '/api/watch/files':
        return jsonResponse(watch)
      case '/api/sync/queue':
        return jsonResponse(mux)
      default:
        return jsonResponse({ error: `unexpected ${url.pathname}` }, 404)
    }
  })
  vi.stubGlobal('fetch', fetchMock)
  return { fetchMock, calls }
}

function card(title: string): HTMLElement {
  const heading = screen.getByRole('heading', { name: title, level: 2 })
  const section = heading.closest('section')
  if (!section) throw new Error(`card "${title}" is not inside a section`)
  return section
}

function statValue(scope: HTMLElement, label: string): string | null {
  const term = within(scope).getByText(label)
  return term.parentElement?.querySelector('dd')?.textContent ?? null
}

describe('Dashboard page', () => {
  it('renders the header and all five cards with the summary numbers', async () => {
    mockDashboardFetch()
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
    expect(
      screen.getByText(
        'Library coverage, queues, Audio Vault and work in progress at a glance.',
      ),
    ).toBeInTheDocument()
    await screen.findByText('Tracks stored')

    // 1. Library coverage
    const coverage = card('Library coverage')
    const radarrLink = within(coverage).getByRole('link', { name: 'Radarr' })
    expect(radarrLink).toHaveAttribute('href', '/library/radarr')
    expect(within(coverage).getByText('Up to date')).toBeInTheDocument()
    expect(statValue(coverage, 'Titles')).toBe('12')
    expect(statValue(coverage, 'With a dub')).toBe('8')
    expect(statValue(coverage, 'Missing a wanted language')).toBe('4')
    expect(within(coverage).queryByTestId('missing-by-language-radarr')).toBeNull()

    // 2. Queues
    const queues = card('Queues')
    expect(within(queues).getByRole('link', { name: 'Open Library Import' })).toHaveAttribute(
      'href',
      '/library-import',
    )
    expect(statValue(queues, 'Waiting for identification')).toBe('1')
    expect(statValue(queues, 'Waiting for language')).toBe('1')
    expect(statValue(queues, 'Ready to approve')).toBe('1')
    expect(statValue(queues, 'Parked')).toBe('1')
    expect(within(queues).getByRole('link', { name: 'Open Mux Queue' })).toHaveAttribute(
      'href',
      '/mux',
    )
    expect(within(queues).getByText('2')).toBeInTheDocument()
    expect(within(queues).getByText('waiting')).toBeInTheDocument()

    // 3. Audio Vault
    const vault = card('Audio Vault')
    expect(within(vault).getByRole('link', { name: 'Open Audio Vault' })).toHaveAttribute(
      'href',
      '/vault',
    )
    expect(statValue(vault, 'Tracks stored')).toBe('5')
    expect(statValue(vault, 'Complete sets')).toBe('3')
    expect(statValue(vault, 'Incomplete sets')).toBe('1')
    expect(statValue(vault, 'Size on disk')).toBe('2.0 GiB')

    // 4. Work in progress
    const work = card('Work in progress')
    expect(within(work).getByText('No job is running.')).toBeInTheDocument()
    expect(within(work).getByRole('link', { name: 'Open History' })).toHaveAttribute(
      'href',
      '/history',
    )

    // 5. Health strip
    const health = card('Health')
    expect(within(health).getByTestId('tool-ffmpeg')).toHaveTextContent('available')
    expect(within(health).getByTestId('tool-mkvmerge')).toHaveTextContent('available')
    expect(within(health).getByText('Up to date')).toBeInTheDocument()
    expect(within(health).getByTestId('vault-free-space')).toHaveTextContent(
      '30.0 GiB free of 100.0 GiB',
    )
  })

  it('shows queue bucket counts, excluded rows and the queue scan error', async () => {
    const items: WatchFile[] = [
      watchFile(null, 1),
      watchFile(null, 2),
      watchFile(
        candidate({
          id: 3,
          state: 'ready',
          tracks: [track({ language: '', reason: 'untagged' })],
        }),
        3,
      ),
      watchFile(candidate({ id: 4, state: 'ready' }), 4),
      watchFile(candidate({ id: 5, state: 'ready' }), 5),
      watchFile(candidate({ id: 6, state: 'ready' }), 6),
      watchFile(candidate({ id: 7, state: 'target_missing' }), 7),
      watchFile(candidate({ id: 8, state: 'multi_episode_parked' }), 8),
      // Excluded from all four decision buckets.
      watchFile(candidate({ id: 9, status: 'extracting', state: 'approved' }), 9),
      watchFile(candidate({ id: 10, status: 'failed', state: 'failed' }), 10),
      watchFile(candidate({ id: 11, status: 'ignored', state: 'rejected' }), 11),
    ]
    mockDashboardFetch({
      watch: watchListing(items, { scan_error: 'Watch folder is unreadable.' }),
      mux: {
        items: [
          muxRow({ id: 1, state: 'held' }),
          muxRow({ id: 2, state: 'failed' }),
          muxRow({ id: 3, state: 'queued' }),
        ],
      },
    })
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    const queues = await screen.findByRole('heading', { name: 'Queues' }).then(() =>
      card('Queues'),
    )
    expect(await within(queues).findByText('Watch folder is unreadable.')).toBeInTheDocument()
    expect(statValue(queues, 'Waiting for identification')).toBe('2')
    expect(statValue(queues, 'Waiting for language')).toBe('1')
    expect(statValue(queues, 'Ready to approve')).toBe('3')
    expect(statValue(queues, 'Parked')).toBe('2')
    const muxSection = within(queues).getByRole('region', { name: 'Mux Queue' })
    expect(within(muxSection).getByText('3')).toBeInTheDocument()
    expect(within(queues).getByRole('link', { name: 'Open Library Import' })).toHaveAttribute(
      'href',
      '/library-import',
    )
    expect(within(queues).getByRole('link', { name: 'Open Mux Queue' })).toHaveAttribute(
      'href',
      '/mux',
    )
  })

  it('shows the per-language breakdown only when more than one concrete target language is configured', async () => {
    mockDashboardFetch({
      dashboard: dashboardPayload({
        targetLanguages: ['pl', 'de', 'org'],
        instances: [
          coverageInstance({
            missing_by_language: [
              { language: 'de', titles: 2 },
              { language: 'pl', titles: 4 },
            ],
          }),
        ],
      }),
    })
    const first = renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    const breakdown = await screen.findByTestId('missing-by-language-radarr')
    expect(within(breakdown).getByText('de: 2')).toBeInTheDocument()
    expect(within(breakdown).getByText('pl: 4')).toBeInTheDocument()
    first.unmount()

    mockDashboardFetch({
      dashboard: dashboardPayload({ targetLanguages: ['pl', 'org'] }),
    })
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })
    await screen.findByText('Tracks stored')
    const coverage = card('Library coverage')
    expect(statValue(coverage, 'Missing a wanted language')).toBe('4')
    expect(within(coverage).queryByTestId('missing-by-language-radarr')).toBeNull()
    expect(within(coverage).queryByText('Missing by language')).toBeNull()
  })

  it('renders readable empty, unconfigured and never-synced states with settings links', async () => {
    mockDashboardFetch({
      dashboard: dashboardPayload({
        instances: [],
        targetLanguages: [],
        vault: {
          tracks: 0,
          complete_sets: 0,
          incomplete_sets: 0,
          size_bytes: null,
          missing_files: 0,
        },
        vaultRoot: {
          configured: false,
          available: false,
          free_bytes: 0,
          total_bytes: 0,
          error: '',
        },
      }),
      health: healthPayload({
        status: 'degraded',
        tools: {
          ffmpeg: { available: true, version: '9.0' },
          ffprobe: { available: true, version: '9.0' },
          mkvmerge: { available: false },
        },
      }),
      libraryHealth: libraryHealthPayload([]),
      watch: watchListing([], { configured: false, watch_dir: '' }),
      mux: { items: [] },
    })
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    const coverage = await screen.findByRole('heading', { name: 'Library coverage' }).then(() =>
      card('Library coverage'),
    )
    expect(await within(coverage).findByText('No media manager connected')).toBeInTheDocument()
    expect(within(coverage).getByRole('link', { name: 'Connect Radarr' })).toHaveAttribute(
      'href',
      '/settings?section=arr.radarr',
    )
    expect(within(coverage).getByRole('link', { name: 'Connect Sonarr' })).toHaveAttribute(
      'href',
      '/settings?section=arr.sonarr',
    )
    expect(within(coverage).getByText(/No target languages are configured/)).toBeInTheDocument()
    expect(within(coverage).getByRole('link', { name: 'Configure languages' })).toHaveAttribute(
      'href',
      '/settings?section=languages.policy',
    )

    const queues = card('Queues')
    expect(within(queues).getByText(/Watch Folder is not configured/)).toBeInTheDocument()
    expect(within(queues).getByRole('link', { name: 'Configure storage paths' })).toHaveAttribute(
      'href',
      '/settings?section=storage.paths',
    )
    expect(within(queues).getByText('No mux jobs are waiting.')).toBeInTheDocument()

    const vault = card('Audio Vault')
    expect(within(vault).getByText('The Audio Vault is empty.')).toBeInTheDocument()
    expect(statValue(vault, 'Tracks stored')).toBe('0')
    expect(statValue(vault, 'Complete sets')).toBe('0')
    expect(statValue(vault, 'Incomplete sets')).toBe('0')
    expect(statValue(vault, 'Size on disk')).toBe('Not configured')
    expect(within(vault).getByRole('link', { name: 'Not configured' })).toHaveAttribute(
      'href',
      '/settings?section=storage.paths',
    )
    expect(within(card('Work in progress')).getByText('No job is running.')).toBeInTheDocument()

    const health = card('Health')
    expect(within(health).getByTestId('tool-mkvmerge')).toHaveTextContent('missing')
    expect(within(health).getByTestId('tool-ffmpeg')).toHaveTextContent('available')
    expect(within(health).getByText('No arr connections configured.')).toBeInTheDocument()
    const arrHealth = within(health).getByRole('region', { name: 'Arr sync health' })
    expect(within(arrHealth).getByRole('link', { name: 'Connect Radarr' })).toHaveAttribute(
      'href',
      '/settings?section=arr.radarr',
    )
    expect(within(arrHealth).getByRole('link', { name: 'Connect Sonarr' })).toHaveAttribute(
      'href',
      '/settings?section=arr.sonarr',
    )
    const vaultSpace = within(health).getByRole('region', { name: 'Vault free space' })
    expect(within(vaultSpace).getByText(/vault folder is not configured/)).toBeInTheDocument()
    expect(within(vaultSpace).getByRole('link', { name: 'Configure storage paths' })).toHaveAttribute(
      'href',
      '/settings?section=storage.paths',
    )
  })

  it('links never-synced and disabled arr instances to their connection settings', async () => {
    mockDashboardFetch({
      dashboard: dashboardPayload({
        instances: [
          coverageInstance({
            kind: 'radarr',
            name: 'Radarr',
            last_ok: null,
            last_sync_at: null,
            last_attempt_at: null,
            last_error: '',
          }),
          coverageInstance({
            kind: 'sonarr',
            name: 'Sonarr',
            enabled: false,
            last_ok: null,
            last_sync_at: null,
            last_attempt_at: null,
            last_error: '',
            missing_by_language: [],
          }),
        ],
      }),
    })
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    const coverage = card('Library coverage')
    expect(await within(coverage).findByText('Never synced')).toBeInTheDocument()
    expect(within(coverage).getByText('Disabled')).toBeInTheDocument()
    expect(within(coverage).getByText(/This connection has not synced yet/)).toBeInTheDocument()
    expect(within(coverage).getByText(/This connection is disabled/)).toBeInTheDocument()
    const settingsLinks = within(coverage).getAllByRole('link', {
      name: 'Open connection settings',
    })
    expect(settingsLinks.map((link) => link.getAttribute('href'))).toEqual([
      '/settings?section=arr.radarr',
      '/settings?section=arr.sonarr',
    ])
  })

  it('keeps the vault stats when empty and shows an unavailable size when the vault root cannot be read', async () => {
    mockDashboardFetch({
      dashboard: dashboardPayload({
        vault: {
          tracks: 0,
          complete_sets: 0,
          incomplete_sets: 0,
          size_bytes: null,
          missing_files: 0,
        },
        vaultRoot: {
          configured: true,
          available: false,
          free_bytes: 0,
          total_bytes: 0,
          error: 'vault root is unavailable',
        },
      }),
    })
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    await screen.findByText('The Audio Vault is empty.')
    const vault = card('Audio Vault')
    expect(statValue(vault, 'Tracks stored')).toBe('0')
    expect(statValue(vault, 'Complete sets')).toBe('0')
    expect(statValue(vault, 'Incomplete sets')).toBe('0')
    expect(statValue(vault, 'Size on disk')).toBe('Unavailable')
    expect(within(vault).getByTitle('vault root is unavailable')).toHaveTextContent(
      'Unavailable',
    )

    const health = card('Health')
    expect(
      await within(health).findByText(/Vault folder is unavailable: vault root is unavailable/),
    ).toBeInTheDocument()
  })

  it('shows running extraction and mux work with status and elapsed time, not queued work', async () => {
    const now = Date.now()
    mockDashboardFetch({
      watch: watchListing([
        watchFile(
          candidate({
            id: 7,
            status: 'extracting',
            state: 'approved',
            stage: 'verifying',
            started_at: new Date(now - 65_000).toISOString(),
            library_title: 'Shrek',
            year: 2001,
          }),
          1,
        ),
        watchFile(candidate({ id: 8, state: 'ready' }), 2),
      ]),
      mux: {
        items: [
          muxRow({
            id: 31,
            state: 'analyzing',
            media_title: 'The Office',
            media_type: 'series',
            season_number: 1,
            episode_number: 2,
            updated_at: new Date(now - 30_000).toISOString(),
          }),
          muxRow({
            id: 32,
            state: 'muxing',
            media_title: 'Dune',
            media_year: 2021,
            updated_at: new Date(now - 10_000).toISOString(),
          }),
          muxRow({ id: 33, state: 'queued', media_title: 'Queued Movie' }),
        ],
      },
    })
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    const work = await screen.findByRole('heading', { name: 'Work in progress' }).then(() =>
      card('Work in progress'),
    )
    expect(await within(work).findByText('Shrek (2001)')).toBeInTheDocument()
    expect(within(work).getByText(/Verifying/)).toBeInTheDocument()
    expect(within(work).getByText('The Office S1E2')).toBeInTheDocument()
    expect(within(work).getByText(/Analysing/)).toBeInTheDocument()
    expect(within(work).getByText('Dune (2021)')).toBeInTheDocument()
    expect(within(work).getByText(/Muxing/)).toBeInTheDocument()
    expect(within(work).queryByText('Queued Movie')).toBeNull()
    expect(within(work).getAllByText(/· \d+:\d{2}/)).toHaveLength(3)
    expect(within(work).getByRole('link', { name: 'Open History' })).toHaveAttribute(
      'href',
      '/history',
    )
  })

  it('renders live progress on running work and ticks elapsed every second', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:10Z'))
    mockDashboardFetch({
      watch: watchListing([
        watchFile(
          candidate({
            id: 7,
            status: 'extracting',
            state: 'approved',
            stage: 'extracting',
            started_at: '2026-12-23T17:00:05Z',
            library_title: 'Shrek',
            year: 2001,
            progress: {
              phase: 'extracting',
              label: 'Wrapping track 2 of 3',
              percent: 42.5,
            },
          }),
          1,
        ),
      ]),
      mux: {
        items: [
          muxRow({
            id: 31,
            state: 'muxing',
            media_title: 'Dune',
            media_year: 2021,
            updated_at: '2026-12-23T17:00:00Z',
            progress: { phase: 'muxing', label: 'Muxing', done: 2, total: 6 },
          }),
        ],
      },
    })
    const { client, unmount } = renderWithProviders(<DashboardPage />, { route: '/dashboard' })
    try {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0)
      })
      const work = card('Work in progress')
      const extractionBar = within(work).getByTestId('dashboard-progress-extraction-7')
      expect(extractionBar).toHaveAttribute('role', 'progressbar')
      expect(extractionBar).toHaveAttribute('aria-valuenow', '42')
      expect(extractionBar).toHaveTextContent('Wrapping track 2 of 3')
      expect(extractionBar).toHaveTextContent('42%')
      const muxBar = within(work).getByTestId('dashboard-progress-mux-31')
      expect(muxBar).toHaveTextContent('Muxing')
      expect(muxBar).toHaveTextContent('2 of 6')

      const elapsed = within(work).getByTestId('dashboard-elapsed-extraction-7')
      expect(elapsed).toHaveTextContent('0:05')
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1_000)
      })
      expect(within(work).getByTestId('dashboard-elapsed-extraction-7')).toHaveTextContent('0:06')
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('does not regress a lower same-phase dashboard sample, resets on phase change and clears when absent', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:10Z'))
    const watch = watchListing([
      watchFile(
        candidate({
          id: 7,
          status: 'extracting',
          state: 'approved',
          stage: 'extracting',
          started_at: '2026-12-23T17:00:05Z',
          library_title: 'Shrek',
          year: 2001,
          progress: {
            phase: 'extracting',
            label: 'Wrapping track 2 of 3',
            percent: 60,
          },
        }),
        1,
      ),
    ])
    mockDashboardFetch({ watch, mux: { items: [] } })
    const { client, unmount } = renderWithProviders(<DashboardPage />, { route: '/dashboard' })
    try {
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0)
      })
      const bar = () =>
        within(card('Work in progress')).getByTestId('dashboard-progress-extraction-7')
      expect(bar()).toHaveAttribute('aria-valuenow', '60')
      expect(bar()).toHaveTextContent('60%')

      watch.items = [
        watchFile(
          candidate({
            id: 7,
            status: 'extracting',
            state: 'approved',
            stage: 'extracting',
            started_at: '2026-12-23T17:00:05Z',
            library_title: 'Shrek',
            year: 2001,
            progress: {
              phase: 'extracting',
              label: 'Wrapping track 1 of 3',
              percent: 35,
            },
          }),
          1,
        ),
      ]
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1_000)
      })
      expect(bar()).toHaveAttribute('aria-valuenow', '60')
      expect(bar()).toHaveTextContent('60%')
      expect(bar()).not.toHaveTextContent('35%')

      watch.items = [
        watchFile(
          candidate({
            id: 7,
            status: 'extracting',
            state: 'approved',
            stage: 'verifying',
            started_at: '2026-12-23T17:00:05Z',
            library_title: 'Shrek',
            year: 2001,
            progress: {
              phase: 'verifying',
              label: 'Verifying',
              percent: 10,
            },
          }),
          1,
        ),
      ]
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1_000)
      })
      expect(bar()).toHaveAttribute('aria-valuenow', '10')
      expect(bar()).toHaveTextContent('Verifying')
      expect(bar()).toHaveTextContent('10%')

      watch.items = [
        watchFile(
          candidate({
            id: 7,
            status: 'extracting',
            state: 'approved',
            stage: 'verifying',
            started_at: '2026-12-23T17:00:05Z',
            library_title: 'Shrek',
            year: 2001,
          }),
          1,
        ),
      ]
      await act(async () => {
        await vi.advanceTimersByTimeAsync(1_000)
      })
      const work = card('Work in progress')
      expect(within(work).queryByTestId('dashboard-progress-extraction-7')).toBeNull()
      expect(within(work).getByText(/Verifying/)).toBeInTheDocument()
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('treats queued-only mux rows and pending import rows as idle', async () => {
    mockDashboardFetch({
      watch: watchListing([watchFile(candidate({ id: 1, state: 'ready' }), 1)]),
      mux: { items: [muxRow({ id: 1, state: 'queued' }), muxRow({ id: 2, state: 'held' })] },
    })
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    const work = await screen.findByRole('heading', { name: 'Work in progress' }).then(() =>
      card('Work in progress'),
    )
    expect(await within(work).findByText('No job is running.')).toBeInTheDocument()
  })

  it('surfaces failed arr health, missing tools and unavailable vault storage', async () => {
    mockDashboardFetch({
      dashboard: dashboardPayload({
        vaultRoot: {
          configured: true,
          available: false,
          free_bytes: 0,
          total_bytes: 0,
          error: 'vault root is unavailable',
        },
      }),
      health: healthPayload({
        status: 'degraded',
        tools: {
          ffmpeg: { available: true, version: '9.0' },
          ffprobe: { available: true, version: '9.0' },
          mkvmerge: { available: false },
        },
      }),
      libraryHealth: libraryHealthPayload([
        arrHealthInstance({
          last_ok: false,
          last_error: 'connection refused',
          last_sync_at: '2026-12-19T11:00:00Z',
        }),
        arrHealthInstance({
          kind: 'sonarr',
          name: 'Sonarr',
          enabled: false,
          last_ok: null,
          last_sync_at: null,
          last_error: '',
        }),
      ]),
    })
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    const health = await screen.findByRole('heading', { name: 'Health' }).then(() =>
      card('Health'),
    )
    expect(await within(health).findByTestId('tool-mkvmerge')).toHaveTextContent('missing')
    expect(await within(health).findByText('Sync failed')).toBeInTheDocument()
    expect(within(health).getByTitle('connection refused')).toBeInTheDocument()
    expect(within(health).getByText('Disabled')).toBeInTheDocument()
    expect(
      await within(health).findByText(/Vault folder is unavailable: vault root is unavailable/),
    ).toBeInTheDocument()
    expect(within(health).queryByTestId('vault-free-space')).toBeNull()
  })

  it('renders every card link as a real anchor with an href', async () => {
    mockDashboardFetch()
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })

    await screen.findByTestId('vault-free-space')
    const links = screen.getAllByRole('link')
    expect(links.length).toBeGreaterThanOrEqual(5)
    for (const link of links) {
      expect(link.tagName).toBe('A')
      expect(link.getAttribute('href')).toMatch(/^\//)
    }
    const hrefs = links.map((link) => link.getAttribute('href'))
    expect(hrefs).toEqual(
      expect.arrayContaining([
        '/library/radarr',
        '/library-import',
        '/mux',
        '/vault',
        '/history',
      ]),
    )
    const vaultLink = within(card('Audio Vault')).getByRole('link', {
      name: 'Open Audio Vault',
    })
    vaultLink.focus()
    expect(vaultLink).toHaveFocus()
  })

  it('refetches every dashboard query from the Refresh button', async () => {
    const user = userEvent.setup()
    const { calls } = mockDashboardFetch()
    renderWithProviders(<DashboardPage />, { route: '/dashboard' })
    await screen.findByTestId('vault-free-space')

    await user.click(screen.getByRole('button', { name: 'Refresh' }))

    for (const path of [
      '/api/dashboard',
      '/api/health',
      '/api/library/health',
      '/api/watch/files',
      '/api/sync/queue',
    ]) {
      await waitFor(() =>
        expect(calls.filter((call) => call === path).length).toBeGreaterThanOrEqual(2),
      )
    }
  })

  it('polls the dashboard summary every 5 s while work is active and stops when idle', async () => {
    vi.useFakeTimers()
    try {
      let calls = 0
      vi.stubGlobal(
        'fetch',
        vi.fn(async () => {
          calls += 1
          return jsonResponse(dashboardPayload())
        }),
      )
      const client = new QueryClient({
        defaultOptions: { queries: { retry: false } },
      })
      const wrapper = ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      )

      const { rerender } = renderHook(
        ({ active }: { active: boolean }) => useDashboardSummary(active),
        { wrapper, initialProps: { active: false } },
      )

      await act(async () => {
        await vi.advanceTimersByTimeAsync(0)
      })
      expect(calls).toBe(1)

      await act(async () => {
        await vi.advanceTimersByTimeAsync(12_000)
      })
      expect(calls).toBe(1)

      rerender({ active: true })
      await act(async () => {
        await vi.advanceTimersByTimeAsync(5_000)
      })
      expect(calls).toBeGreaterThanOrEqual(2)
      const activeCalls = calls
      await act(async () => {
        await vi.advanceTimersByTimeAsync(5_000)
      })
      expect(calls).toBeGreaterThan(activeCalls)

      const beforeStop = calls
      rerender({ active: false })
      await act(async () => {
        await vi.advanceTimersByTimeAsync(0)
      })
      // Stopping polling issues one final summary read for the completed work.
      expect(calls).toBe(beforeStop + 1)
      const stoppedAt = calls
      await act(async () => {
        await vi.advanceTimersByTimeAsync(12_000)
      })
      expect(calls).toBe(stoppedAt)
      client.clear()
    } finally {
      vi.useRealTimers()
    }
  })
})

/** The full App fetch mock: auth gate plus the shell/Dashboard reads. */
function mockAppFetch({ authenticated = true }: { authenticated?: boolean } = {}) {
  let authed = authenticated
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = new URL(String(input), 'http://localhost')
    const path = url.pathname
    if (path === '/api/auth/status') {
      return jsonResponse({ initialized: true, authenticated: authed, keyring_available: true })
    }
    if (path === '/api/auth/login' && (init?.method ?? 'GET').toUpperCase() === 'POST') {
      authed = true
      return jsonResponse({ id: 1, username: 'admin', is_admin: true })
    }
    if (path === '/api/auth/me') {
      return jsonResponse({ id: 1, username: 'admin', is_admin: true })
    }
    if (path === '/api/dashboard') return jsonResponse(emptyDashboardResponse())
    if (path === '/api/health') return jsonResponse(healthResponse())
    if (path === '/api/library/health') return jsonResponse(libraryHealthResponse())
    if (path === '/api/watch/files') return jsonResponse(watchFilesResponse())
    if (path === '/api/sync/queue') return jsonResponse({ items: [] })
    if (path === '/api/library/roots') return jsonResponse(libraryRootsResponse())
    return jsonResponse({ error: `unexpected ${path}` }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('Dashboard routing and navigation (#549)', () => {
  it('renders /dashboard inside the shell', async () => {
    mockAppFetch()
    renderWithProviders(<App />, { route: '/dashboard' })

    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
    expect(await screen.findByText('No media manager connected')).toBeInTheDocument()
  })

  it('sends / and unknown paths to /dashboard', async () => {
    mockAppFetch()
    const root = renderWithProviders(<App />, { route: '/' })
    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
    root.unmount()

    renderWithProviders(<App />, { route: '/does-not-exist' })
    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
  })

  it('lands a fresh login on /dashboard', async () => {
    const user = userEvent.setup()
    mockAppFetch({ authenticated: false })
    renderWithProviders(<App />, { route: '/login' })

    await user.type(await screen.findByLabelText('Username'), 'admin')
    await user.type(screen.getByLabelText('Password'), 'longenough')
    await user.click(screen.getByRole('button', { name: 'Login' }))

    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Dashboard' })).toHaveAttribute('href', '/dashboard')
  })

  it('navigates to /dashboard from the brand link on another page', async () => {
    const user = userEvent.setup()
    mockAppFetch()
    renderWithProviders(<App />, { route: '/library' })
    await screen.findByRole('heading', { name: 'Radarr' })

    const brand = screen.getByRole('link', { name: 'Dubarr — dashboard' })
    expect(brand).toHaveAttribute('href', '/dashboard')
    await user.click(brand)

    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
  })

  it('keeps /library redirecting to Radarr while the menu lists Dashboard first', async () => {
    mockAppFetch()
    renderWithProviders(<App />, { route: '/library' })

    expect(await screen.findByRole('heading', { name: 'Radarr' })).toBeInTheDocument()
    const links = within(screen.getByRole('complementary'))
      .getAllByRole('link')
      .map((link) => link.getAttribute('href'))
    expect(links[0]).toBe('/dashboard')
    expect(links[1]).toBe('/vault')
  })
})
