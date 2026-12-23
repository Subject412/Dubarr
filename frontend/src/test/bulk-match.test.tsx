import { createEvent, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { LibraryImportPage } from '../pages/LibraryImport'
import type { WatchFileCandidate } from '../lib/api'
import { effectiveEpisodeLabel, effectiveMulti } from '../lib/library-import-identify'
import { isMethod, jsonResponse, renderWithProviders } from '../test/helpers'

const track = {
  stream_index: 1,
  language: 'pl',
  language_raw: 'pol',
  title: 'Polski dubbing',
  codec: 'eac3',
  channels: 6,
  channel_layout: '5.1',
  wanted: true,
  mux: true,
  reuse_vault_track_id: 0,
  target_has: true,
  vault_has: false,
  reason: 'wanted_vault_only',
}

function episodeCandidate(id: number, overrides: Record<string, unknown> = {}) {
  return {
    id,
    status: 'pending_approval',
    matched: true,
    state: 'ready',
    state_reason: '1 of 1 source track is wanted.',
    library_title: 'The Smurfs',
    year: 1981,
    media_type: 'episode',
    season_number: 1,
    episode_number: 1,
    series_id: 264,
    target_filename: 'The Smurfs S01E01.mkv',
    target_path: '/media/tv/The Smurfs/Season 1/The Smurfs S01E01.mkv',
    arr_instance_id: 2,
    arr_instance_name: 'Sonarr',
    root_folder: '/media/tv',
    parse_confidence: 'exact',
    matched_by: 'tvdb',
    parsed_title: 'The Smurfs',
    parsed_year: 1981,
    parsed_season_numbers: [1],
    parsed_episode_numbers: [1],
    multi_episode: false,
    target_languages: ['pl'],
    target_languages_known: true,
    vault_languages: [],
    tracks: [track],
    language_assignments: [],
    ...overrides,
  }
}

function watchFile(id: number, candidate: Record<string, unknown>) {
  return {
    path: `/watch/source-${id}.mkv`,
    filename: `source-${id}.mkv`,
    file_size: 1024,
    modified_at: '2026-12-01T10:00:00Z',
    candidate,
  }
}

const episodeOne = watchFile(11, episodeCandidate(11))
const episodeTwo = watchFile(12, episodeCandidate(12, { episode_number: 2 }))
const otherSeries = watchFile(
  13,
  episodeCandidate(13, { library_title: 'Bluey', series_id: 999, year: 2018 }),
)
const episodeSeasonTwo = watchFile(
  15,
  episodeCandidate(15, { season_number: 2, episode_number: 1 }),
)
const manualOne = watchFile(
  21,
  episodeCandidate(21, {
    matched: false,
    state: 'not_in_library',
    state_reason: 'No mirrored title matches this release.',
    library_title: '',
    media_type: '',
    series_id: 0,
    season_number: null,
    episode_number: null,
    parse_confidence: 'manual',
    matched_by: '',
    parsed_title: 'smurfs.s01e01',
    parsed_year: 1981,
    parsed_season_numbers: [],
    parsed_episode_numbers: [],
    override_series_id: 264,
    override_series_title: 'The Smurfs',
    override_series_year: 1981,
    override_season_number: null,
    has_overrides: true,
    tracks: [],
  }),
)
const manualTwo = watchFile(
  22,
  episodeCandidate(22, {
    matched: false,
    state: 'not_in_library',
    state_reason: 'No mirrored title matches this release.',
    library_title: '',
    media_type: '',
    series_id: 0,
    season_number: null,
    episode_number: null,
    parse_confidence: 'manual',
    matched_by: '',
    parsed_title: 'smurfs.s01e02',
    parsed_year: 1981,
    parsed_season_numbers: [],
    parsed_episode_numbers: [],
    override_series_id: 264,
    override_series_title: 'The Smurfs',
    override_series_year: 1981,
    override_season_number: null,
    has_overrides: true,
    tracks: [],
  }),
)
const clearedManualOne = watchFile(
  21,
  episodeCandidate(21, {
    matched: false,
    state: 'not_in_library',
    state_reason: 'No mirrored title matches this release.',
    library_title: '',
    media_type: '',
    series_id: 0,
    season_number: null,
    episode_number: null,
    parse_confidence: 'unmatched',
    matched_by: '',
    parsed_title: 'smurfs.s01e01',
    parsed_year: 1981,
    parsed_season_numbers: [],
    parsed_episode_numbers: [],
    has_overrides: false,
    tracks: [],
  }),
)
const normalEpisode = watchFile(23, episodeCandidate(23, { has_overrides: false }))

// Pinned override fixtures: effective coordinates win over the raw parse.
const overrideMulti = watchFile(
  24,
  episodeCandidate(24, {
    override_season_number: 2,
    override_episode_numbers: [3, 4],
    has_overrides: true,
  }),
)
const overrideSingleUnparked = watchFile(
  25,
  episodeCandidate(25, {
    multi_episode: true,
    parsed_episode_numbers: [1, 2],
    override_season_number: 2,
    override_episode_numbers: [3],
    has_overrides: true,
  }),
)
const overrideSeasonTwoRawOne = watchFile(
  26,
  episodeCandidate(26, {
    season_number: 1,
    episode_number: 9,
    override_season_number: 2,
    override_episode_numbers: [3],
    has_overrides: true,
  }),
)
const overrideSeasonTwoRawThree = watchFile(
  27,
  episodeCandidate(27, {
    season_number: 3,
    episode_number: 9,
    override_season_number: 2,
    override_episode_numbers: [4],
    has_overrides: true,
  }),
)
const overrideSeasonOneRawThree = watchFile(
  28,
  episodeCandidate(28, {
    season_number: 3,
    episode_number: 1,
    override_season_number: 1,
    override_episode_numbers: [5],
    has_overrides: true,
  }),
)

const TITLE_ITEMS = [
  {
    library_cache_id: 501,
    media_type: 'movie',
    series_id: 0,
    title: 'Encanto',
    year: 2021,
    tvdb_id: 0,
    imdb_id: 'tt0123456',
  },
  {
    library_cache_id: 601,
    media_type: 'series',
    series_id: 264,
    title: 'The Smurfs',
    year: 1981,
    tvdb_id: 75719,
    imdb_id: 'tt0081933',
  },
]

const SEASONS: Record<number, Array<{ season_number: number; episode_count: number }>> = {
  264: [
    { season_number: 0, episode_count: 2 },
    { season_number: 1, episode_count: 8 },
    { season_number: 2, episode_count: 10 },
  ],
}

const EPISODES: Record<string, Array<Record<string, unknown>>> = {
  '264:1': [
    {
      library_cache_id: 401,
      series_id: 264,
      season_number: 1,
      episode_number: 1,
      title: 'Pilot',
      air_date: '1981-09-12',
    },
    {
      library_cache_id: 402,
      series_id: 264,
      season_number: 1,
      episode_number: 2,
      title: 'The Magic Forest',
      air_date: '',
    },
    {
      library_cache_id: 403,
      series_id: 264,
      season_number: 1,
      episode_number: 3,
      title: 'A Trip to the Moon',
      air_date: '1981-09-26',
    },
  ],
}

const LANGUAGE_VOCABULARY = {
  languages: [
    { code: 'en', iso3: 'eng', iso2b: 'eng', name: 'English' },
    { code: 'pl', iso3: 'pol', iso2b: 'pol', name: 'Polish' },
  ],
}

const SETTINGS = {
  settings: {
    'watch.options': { scan_interval_sec: 10, stability_check_interval_sec: 5, process_mode: 'manual' },
    'security.options': { allow_force_tag_override: false },
  },
}

type ReprocessAnswer = { body: unknown; status?: number }

function importsFetch(options: {
  files: unknown[]
  filesAfterClear?: unknown[]
  titles?: unknown[]
  seasons?: Record<number, Array<{ season_number: number; episode_count: number }>>
  episodes?: Record<string, unknown[]>
  reprocess?: (rows: Array<Record<string, unknown>>) => ReprocessAnswer
  clear?: (ids: number[]) => ReprocessAnswer
  identify?: Record<number, unknown>
}) {
  let cleared = false
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.includes('/api/watch/files') && isMethod(init, 'GET')) {
      return jsonResponse({
        watch_dir: '/watch',
        configured: true,
        scan_error: '',
        policy_error: '',
        items:
          cleared && options.filesAfterClear ? options.filesAfterClear : options.files,
      })
    }
    if (url.includes('/api/languages')) return jsonResponse(LANGUAGE_VOCABULARY)
    if (url.includes('/api/settings') && isMethod(init, 'GET')) return jsonResponse(SETTINGS)
    const searchTitles = url.includes('/api/library-import/search-titles') && isMethod(init, 'GET')
    if (searchTitles) {
      const q = new URL(url, 'http://localhost').searchParams.get('q') ?? ''
      const needle = q.trim().toLowerCase()
      const items = (options.titles ?? TITLE_ITEMS).filter(
        (item) =>
          needle === '' ||
          (item as { title: string }).title.toLowerCase().includes(needle),
      )
      return jsonResponse({ items })
    }
    const episodesMatch = /\/api\/library-import\/series\/(\d+)\/seasons\/(\d+)\/episodes$/.exec(url)
    if (episodesMatch && isMethod(init, 'GET')) {
      const key = `${episodesMatch[1]}:${episodesMatch[2]}`
      const source = options.episodes ?? EPISODES
      return jsonResponse({ items: source[key] ?? [] })
    }
    const seasonsMatch = /\/api\/library-import\/series\/(\d+)\/seasons$/.exec(url)
    if (seasonsMatch && isMethod(init, 'GET')) {
      const source = options.seasons ?? SEASONS
      return jsonResponse({ items: source[Number(seasonsMatch[1])] ?? [] })
    }
    if (url.includes('/api/library-import/reprocess') && isMethod(init, 'POST')) {
      const rows = JSON.parse(String(init?.body)) as Array<Record<string, unknown>>
      const answer = options.reprocess?.(rows) ?? {
        body: {
          rows: rows.map((row) => ({
            id: row.id,
            outcome: 'applied',
            status: 'pending_approval',
          })),
        },
      }
      return jsonResponse(answer.body, answer.status ?? 200)
    }
    if (url.includes('/api/library-import/bulk/clear-overrides') && isMethod(init, 'POST')) {
      const body = JSON.parse(String(init?.body)) as { ids: number[] }
      const answer = options.clear?.(body.ids) ?? {
        body: {
          results: body.ids.map((id) => ({
            id,
            outcome: 'applied',
            status: 'pending_approval',
          })),
        },
      }
      if ((answer.status ?? 200) < 300 && options.filesAfterClear) cleared = true
      return jsonResponse(answer.body, answer.status ?? 200)
    }
    const identifyMatch = /\/api\/library-import\/(\d+)\/identify$/.exec(url)
    if (identifyMatch && isMethod(init, 'POST')) {
      return jsonResponse(options.identify?.[Number(identifyMatch[1])] ?? { parse: {}, candidates: [] })
    }
    if (url.includes('/api/library-import/search-library')) {
      return jsonResponse({ items: [] })
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
  return fetchMock
}

function calls(fetchMock: ReturnType<typeof vi.fn>, fragment: string, method: string) {
  return fetchMock.mock.calls.filter(
    ([url, init]) =>
      String(url).includes(fragment) && isMethod(init as RequestInit | undefined, method),
  )
}

async function selectSource(user: ReturnType<typeof userEvent.setup>, id: number) {
  const row = await screen.findByTestId(`source-item-${id}`)
  await user.click(within(row).getByRole('checkbox'))
}

describe('bulk match actions', () => {
  it('bulk actions appear with the existing selection and set series sends one reprocess call for the selection', async () => {
    const fetchMock = importsFetch({ files: [episodeOne, episodeTwo, otherSeries] })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-11')
    await selectSource(user, 11)
    await selectSource(user, 12)

    expect(screen.getByTestId('bulk-action-set-series')).toBeEnabled()
    expect(screen.getByTestId('bulk-action-set-season')).toBeEnabled()
    expect(screen.getByTestId('bulk-action-set-episodes')).toBeEnabled()
    expect(screen.getByTestId('bulk-action-clear-overrides')).toBeDisabled()

    const beforeReads = calls(fetchMock, '/api/watch/files', 'GET').length
    await user.click(screen.getByTestId('bulk-action-set-series'))
    expect(await screen.findByRole('heading', { name: 'Set series/film' })).toBeInTheDocument()
    await user.click(await screen.findByRole('button', { name: /Encanto/ }))

    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      { id: 11, library_cache_id: 501 },
      { id: 12, library_cache_id: 501 },
    ])
    await waitFor(() =>
      expect(screen.getByTestId('bulk-result-summary')).toHaveTextContent(
        'Set series/film: 2 applied, 0 skipped, 0 failed.',
      ),
    )
    expect(screen.queryByRole('heading', { name: 'Set series/film' })).not.toBeInTheDocument()
    await waitFor(() =>
      expect(calls(fetchMock, '/api/watch/files', 'GET').length).toBeGreaterThan(beforeReads),
    )
  })

  it('search titles modal filters the mirror and shows title year tvdb id imdb id', async () => {
    const fetchMock = importsFetch({ files: [episodeOne] })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-11')
    await selectSource(user, 11)
    await user.click(screen.getByTestId('bulk-action-set-series'))
    await screen.findByRole('heading', { name: 'Set series/film' })

    expect(await screen.findByRole('columnheader', { name: 'Title' })).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'Year' })).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'TVDB ID' })).toBeInTheDocument()
    expect(screen.getByRole('columnheader', { name: 'IMDB ID' })).toBeInTheDocument()

    const movieRow = await screen.findByTestId('set-title-row-movie-501')
    const seriesRow = screen.getByTestId('set-title-row-series-601')
    expect(within(movieRow).getByText('Film')).toBeInTheDocument()
    expect(within(movieRow).getByText('Encanto')).toBeInTheDocument()
    expect(within(movieRow).getByText('2021')).toBeInTheDocument()
    expect(within(movieRow).getByText('tt0123456')).toBeInTheDocument()
    expect(within(movieRow).getAllByText('—').length).toBeGreaterThan(0)
    expect(within(seriesRow).getByText('Series')).toBeInTheDocument()
    expect(within(seriesRow).getByText('1981')).toBeInTheDocument()
    expect(within(seriesRow).getByText('75719')).toBeInTheDocument()
    expect(within(seriesRow).getByText('tt0081933')).toBeInTheDocument()

    // Mirror-only: no live arr lookup and no row-picker search route.
    expect(calls(fetchMock, '/lookup', 'GET')).toHaveLength(0)
    expect(calls(fetchMock, '/api/library-import/search-library', 'GET')).toHaveLength(0)

    await user.type(screen.getByLabelText('Filter series and films'), 'smurfs')
    await waitFor(() =>
      expect(
        calls(fetchMock, '/api/library-import/search-titles', 'GET').some(([url]) =>
          String(url).includes('q=smurfs'),
        ),
      ).toBe(true),
    )
    await waitFor(() =>
      expect(screen.queryByTestId('set-title-row-movie-501')).not.toBeInTheDocument(),
    )
    const filteredSeriesRow = screen.getByTestId('set-title-row-series-601')
    expect(filteredSeriesRow).toBeInTheDocument()

    await user.click(within(filteredSeriesRow).getByRole('button', { name: /The Smurfs/ }))
    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      { id: 11, library_cache_id: 601 },
    ])
  })

  it('set season modal is disabled when selected rows disagree on series and lists mirrored seasons when they agree', async () => {
    const fetchMock = importsFetch({ files: [episodeOne, episodeTwo, otherSeries] })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-11')
    await selectSource(user, 11)
    await selectSource(user, 13)

    const disabledSeason = screen.getByTestId('bulk-action-set-season')
    expect(disabledSeason).toBeDisabled()
    expect(disabledSeason.getAttribute('title')).toMatch(/one series first/i)

    await user.click(screen.getByTestId('bulk-clear-selection'))
    await selectSource(user, 11)
    await selectSource(user, 12)
    const seasonAction = screen.getByTestId('bulk-action-set-season')
    expect(seasonAction).toBeEnabled()

    await user.click(seasonAction)
    expect(await screen.findByRole('heading', { name: 'Set season' })).toBeInTheDocument()
    const specials = await screen.findByRole('button', { name: /Specials/ })
    expect(within(specials).getByText('2 episodes')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Season 1/ })).toBeInTheDocument()
    const seasonTwo = screen.getByRole('button', { name: /Season 2/ })
    expect(within(seasonTwo).getByText('10 episodes')).toBeInTheDocument()

    await user.click(seasonTwo)
    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      { id: 11, season_number: 2 },
      { id: 12, season_number: 2 },
    ])
    await waitFor(() =>
      expect(screen.getByTestId('bulk-result-summary')).toHaveTextContent(
        'Set season: 2 applied, 0 skipped, 0 failed.',
      ),
    )
  })

  it('set episodes requires one series and season, filters by number or title, shows air date and sends multi-select episode_numbers', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo, episodeSeasonTwo],
      reprocess: (rows) => ({
        body: {
          rows: rows.map((row) =>
            row.id === 12
              ? {
                  id: 12,
                  outcome: 'skipped',
                  status: 'pending_approval',
                  code: 'row_changed',
                  reason:
                    'The row changed while it was being reprocessed; review it and try again.',
                }
              : { id: row.id, outcome: 'applied', status: 'pending_approval' },
          ),
        },
      }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-11')
    await selectSource(user, 11)
    await selectSource(user, 15)
    const disabledEpisodes = screen.getByTestId('bulk-action-set-episodes')
    expect(disabledEpisodes).toBeDisabled()
    expect(disabledEpisodes.getAttribute('title')).toMatch(/series and season/i)

    await user.click(screen.getByTestId('bulk-clear-selection'))
    await selectSource(user, 11)
    await selectSource(user, 12)
    expect(screen.getByTestId('bulk-action-set-episodes')).toBeEnabled()
    await user.click(screen.getByTestId('bulk-action-set-episodes'))

    expect(await screen.findByRole('heading', { name: 'Select episodes' })).toBeInTheDocument()
    const confirm = screen.getByRole('button', { name: 'Select episode(s)' })
    expect(confirm).toBeDisabled()
    expect(screen.getByTestId('set-episodes-selected')).toHaveTextContent('0 selected')

    const pilot = await screen.findByTestId('set-episodes-row-1')
    expect(within(pilot).getByText('Pilot')).toBeInTheDocument()
    expect(within(pilot).getByText('1981-09-12')).toBeInTheDocument()
    const magic = screen.getByTestId('set-episodes-row-2')
    expect(within(magic).getByText('The Magic Forest')).toBeInTheDocument()
    expect(within(magic).getByText('—')).toBeInTheDocument()

    const filter = screen.getByLabelText('Filter episodes by title or number')
    await user.type(filter, 'magic')
    expect(screen.getByTestId('set-episodes-row-2')).toBeInTheDocument()
    expect(screen.queryByTestId('set-episodes-row-1')).not.toBeInTheDocument()

    await user.clear(filter)
    await user.type(filter, '3')
    expect(screen.getByTestId('set-episodes-row-3')).toBeInTheDocument()
    expect(screen.queryByTestId('set-episodes-row-1')).not.toBeInTheDocument()

    await user.clear(filter)
    await user.click(within(screen.getByTestId('set-episodes-row-3')).getByRole('checkbox'))
    await user.click(within(screen.getByTestId('set-episodes-row-1')).getByRole('checkbox'))
    expect(screen.getByTestId('set-episodes-selected')).toHaveTextContent('2 selected')
    expect(confirm).toBeEnabled()

    await user.click(confirm)
    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      { id: 11, episode_numbers: [1, 3] },
      { id: 12, episode_numbers: [1, 3] },
    ])
    await waitFor(() =>
      expect(screen.getByTestId('bulk-result-summary')).toHaveTextContent(
        'Set episodes: 1 applied, 1 skipped, 0 failed.',
      ),
    )
    expect(screen.getByTestId('bulk-result-12')).toHaveTextContent(
      'The row changed while it was being reprocessed; review it and try again.',
    )
    expect(screen.queryByRole('heading', { name: 'Select episodes' })).not.toBeInTheDocument()
  })

  it('set episodes sends a single chosen episode as a one-element array', async () => {
    const fetchMock = importsFetch({ files: [episodeOne, episodeTwo] })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-11')
    await selectSource(user, 11)
    await selectSource(user, 12)
    await user.click(screen.getByTestId('bulk-action-set-episodes'))
    await screen.findByRole('heading', { name: 'Select episodes' })
    await user.click(
      within(await screen.findByTestId('set-episodes-row-2')).getByRole('checkbox'),
    )
    await user.click(screen.getByRole('button', { name: 'Select episode(s)' }))

    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      { id: 11, episode_numbers: [2] },
      { id: 12, episode_numbers: [2] },
    ])
  })

  it('clear overrides confirms once, calls bulk/clear-overrides and leaves selection', async () => {
    const fetchMock = importsFetch({
      files: [manualOne, manualTwo, normalEpisode],
      filesAfterClear: [clearedManualOne, manualTwo, normalEpisode],
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-21')
    await user.click(screen.getByTestId('queue-select-all'))
    expect(screen.getByTestId('bulk-action-clear-overrides')).toBeEnabled()

    await user.click(screen.getByTestId('bulk-action-clear-overrides'))
    expect(
      await screen.findByRole('heading', { name: 'Clear overrides on 2 sources?' }),
    ).toBeInTheDocument()
    const firstDialog = screen.getByRole('dialog')
    await user.click(within(firstDialog).getByRole('button', { name: 'Cancel' }))
    expect(calls(fetchMock, '/api/library-import/bulk/clear-overrides', 'POST')).toHaveLength(0)
    expect(screen.getByTestId('bulk-selection-count')).toHaveTextContent('3 selected rows')

    await user.click(screen.getByTestId('bulk-action-clear-overrides'))
    await screen.findByRole('heading', { name: 'Clear overrides on 2 sources?' })
    const dialog = screen.getByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Clear overrides' }))

    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/bulk/clear-overrides', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/bulk/clear-overrides', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual({
      ids: [21, 22],
    })
    await waitFor(() =>
      expect(screen.getByTestId('bulk-result-summary')).toHaveTextContent(
        'Clear overrides: 2 applied, 0 skipped, 0 failed.',
      ),
    )
    expect(screen.getByTestId('bulk-selection-count')).toHaveTextContent('3 selected rows')
  })

  it('row menu Clear overrides confirms, uses one-element ids and returns the row to its parsed display', async () => {
    const fetchMock = importsFetch({
      files: [manualOne],
      filesAfterClear: [clearedManualOne],
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    const row = await screen.findByTestId('source-item-21')
    expect(within(row).getByText('The Smurfs (1981)')).toBeInTheDocument()

    await user.click(within(row).getByRole('button', { name: /^Actions for/ }))
    await user.click(await screen.findByRole('menuitem', { name: 'Clear overrides' }))
    const cancelDialog = await screen.findByRole('dialog')
    expect(within(cancelDialog).getByRole('heading', { name: 'Clear overrides?' })).toBeInTheDocument()
    expect(cancelDialog).toHaveTextContent('The Smurfs (1981)')
    await user.click(within(cancelDialog).getByRole('button', { name: 'Cancel' }))
    expect(calls(fetchMock, '/api/library-import/bulk/clear-overrides', 'POST')).toHaveLength(0)

    await user.click(within(row).getByRole('button', { name: /^Actions for/ }))
    await user.click(await screen.findByRole('menuitem', { name: 'Clear overrides' }))
    const confirmDialog = await screen.findByRole('dialog')
    await user.click(within(confirmDialog).getByRole('button', { name: 'Clear overrides' }))

    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/bulk/clear-overrides', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/bulk/clear-overrides', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual({ ids: [21] })

    await waitFor(() =>
      expect(within(screen.getByTestId('source-item-21')).getByText('smurfs.s01e01 (1981)')).toBeInTheDocument(),
    )
  })

  it('row menu Clear overrides surfaces a skipped row reason in the result panel', async () => {
    const fetchMock = importsFetch({
      files: [manualOne],
      clear: (ids) => ({
        body: {
          results: ids.map((id) => ({
            id,
            outcome: 'skipped',
            status: 'pending_approval',
            code: 'no_overrides',
            reason: 'The row has no manual overrides to clear.',
          })),
        },
      }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    const row = await screen.findByTestId('source-item-21')
    await user.click(within(row).getByRole('button', { name: /^Actions for/ }))
    await user.click(await screen.findByRole('menuitem', { name: 'Clear overrides' }))
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Clear overrides' }))

    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/bulk/clear-overrides', 'POST')).toHaveLength(1),
    )
    await waitFor(() =>
      expect(screen.getByTestId('bulk-result-summary')).toHaveTextContent(
        'Clear overrides: 0 applied, 1 skipped, 0 failed.',
      ),
    )
    expect(screen.getByTestId('bulk-result-21')).toHaveTextContent(
      'The row has no manual overrides to clear.',
    )
  })
})

describe('single-row match picks through reprocess', () => {
  it('picking an identify episode candidate sends one-element reprocess with its season and episode coordinates', async () => {
    const identifyCandidate = {
      library_cache_id: 77,
      title: 'The Smurfs',
      year: 1981,
      media_type: 'episode',
      external_item_id: 11,
      confidence: 1,
      matched_by: 'parse',
      season_number: 2,
      episode_number: 3,
    }
    const fetchMock = importsFetch({
      files: [
        watchFile(
          31,
          episodeCandidate(31, {
            matched: false,
            state: 'not_identified',
            state_reason: 'arr has not proved a title; identify it or match it manually.',
            library_title: '',
            year: 0,
            media_type: 'episode',
            season_number: null,
            episode_number: null,
            series_id: 0,
            arr_status: 'reachable',
            tracks: [],
          }),
        ),
      ],
      identify: {
        31: {
          parse: { parsed: true, title: 'The Smurfs', year: 1981, quality: '', confidence: 1 },
          candidates: [identifyCandidate],
        },
      },
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    const row = await screen.findByTestId('source-item-31')
    await user.click(within(row).getByRole('button', { name: 'Identify' }))
    await user.click(within(row).getByRole('button', { name: /Identify with arr/ }))
    const result = await within(row).findByTestId('identify-result')
    const candidate = within(result).getByRole('button', { name: /The Smurfs \(1981\)/ })
    // Looking up writes nothing; only the click reprocesses.
    expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(0)

    await user.click(candidate)
    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      {
        id: 31,
        library_cache_id: 77,
        season_number: 2,
        episode_numbers: [3],
      },
    ])
  })

  it('picking a movie candidate sends only library_cache_id', async () => {
    const fetchMock = importsFetch({
      files: [
        watchFile(
          32,
          episodeCandidate(32, {
            matched: false,
            state: 'not_identified',
            state_reason: 'arr has not proved a title; identify it or match it manually.',
            library_title: '',
            year: 0,
            media_type: 'movie',
            season_number: null,
            episode_number: null,
            series_id: 0,
            arr_status: 'reachable',
            tracks: [],
          }),
        ),
      ],
      identify: {
        32: {
          parse: { parsed: true, title: 'Encanto', year: 2021, quality: '', confidence: 1 },
          candidates: [
            {
              library_cache_id: 88,
              title: 'Encanto',
              year: 2021,
              media_type: 'movie',
              external_item_id: 12,
              confidence: 1,
              matched_by: 'parse',
            },
          ],
        },
      },
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    const row = await screen.findByTestId('source-item-32')
    await user.click(within(row).getByRole('button', { name: 'Identify' }))
    await user.click(within(row).getByRole('button', { name: /Identify with arr/ }))
    await user.click(await within(row).findByRole('button', { name: /Encanto \(2021\)/ }))

    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      { id: 32, library_cache_id: 88 },
    ])
  })

  it('a skipped row outcome shows the reason as the pick error and keeps the identify panel', async () => {
    const fetchMock = importsFetch({
      files: [
        watchFile(
          33,
          episodeCandidate(33, {
            matched: false,
            state: 'not_identified',
            state_reason: 'arr has not proved a title; identify it or match it manually.',
            library_title: '',
            year: 0,
            media_type: 'movie',
            season_number: null,
            episode_number: null,
            series_id: 0,
            arr_status: 'reachable',
            tracks: [],
          }),
        ),
      ],
      identify: {
        33: {
          parse: { parsed: true, title: 'Encanto', year: 2021, quality: '', confidence: 1 },
          candidates: [
            {
              library_cache_id: 88,
              title: 'Encanto',
              year: 2021,
              media_type: 'movie',
              external_item_id: 12,
              confidence: 1,
              matched_by: 'parse',
            },
          ],
        },
      },
      reprocess: (rows) => ({
        body: {
          rows: rows.map((row) => ({
            id: row.id,
            outcome: 'skipped',
            status: 'pending_approval',
            code: 'not_pending',
            reason: 'queue item is no longer pending approval',
          })),
        },
      }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    const row = await screen.findByTestId('source-item-33')
    await user.click(within(row).getByRole('button', { name: 'Identify' }))
    await user.click(within(row).getByRole('button', { name: /Identify with arr/ }))
    await user.click(await within(row).findByRole('button', { name: /Encanto \(2021\)/ }))

    expect(
      await within(row).findByText(/Could not match: queue item is no longer pending approval/),
    ).toBeInTheDocument()
    expect(within(row).getByTestId('identify-result')).toBeInTheDocument()
  })
})

describe('override coordinates', () => {
  it('derives effective multi state and episode label from pinned episode overrides', () => {
    const multi = overrideMulti.candidate as unknown as WatchFileCandidate
    expect(effectiveMulti(multi)).toBe(true)
    expect(effectiveEpisodeLabel(multi)).toBe('S02E03E04')

    // A single pinned episode un-parks a parsed multi-episode row.
    const unparked = overrideSingleUnparked.candidate as unknown as WatchFileCandidate
    expect(effectiveMulti(unparked)).toBe(false)
    expect(effectiveEpisodeLabel(unparked)).toBe('S02E03')
  })

  it('uses override season and episodes for row listing, sorting, and Set season/episodes eligibility', async () => {
    const fetchMock = importsFetch({
      files: [overrideSeasonTwoRawOne, overrideSeasonTwoRawThree, overrideSeasonOneRawThree],
      episodes: {
        '264:2': [
          {
            library_cache_id: 701,
            series_id: 264,
            season_number: 2,
            episode_number: 3,
            title: 'Override episode',
            air_date: '1981-10-03',
          },
        ],
      },
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import?sort=season' })

    const row26 = await screen.findByTestId('source-item-26')
    expect(within(row26).getByTestId('source-heading')).toHaveTextContent(
      'The Smurfs (1981) S02E03',
    )
    expect(within(row26).queryByText('S01E09')).not.toBeInTheDocument()
    const row28 = screen.getByTestId('source-item-28')
    expect(within(row28).getByTestId('source-heading')).toHaveTextContent(
      'The Smurfs (1981) S01E05',
    )

    // Season sort follows effective overrides: row 28 (season 1) before rows
    // whose raw parse was season 1 and 3 but whose pinned season is 2.
    const ordered = within(screen.getByTestId('library-import-group-waiting'))
      .getAllByTestId(/^source-item-/)
      .map((row) => row.getAttribute('data-testid'))
    expect(ordered).toEqual(['source-item-28', 'source-item-26', 'source-item-27'])

    // Selecting the two rows whose raw seasons disagree (1 and 3) but whose
    // overrides agree on season 2 enables Set season and Set episodes.
    await user.click(within(screen.getByTestId('source-item-26')).getByRole('checkbox'))
    await user.click(within(screen.getByTestId('source-item-27')).getByRole('checkbox'))
    expect(screen.getByTestId('bulk-action-set-season')).toBeEnabled()
    expect(screen.getByTestId('bulk-action-set-episodes')).toBeEnabled()

    await user.click(screen.getByTestId('bulk-action-set-episodes'))
    expect(await screen.findByRole('heading', { name: 'Select episodes' })).toBeInTheDocument()
    expect(await screen.findByTestId('set-episodes-row-3')).toBeInTheDocument()
    expect(
      calls(fetchMock, '/api/library-import/series/264/seasons/2/episodes', 'GET').length,
    ).toBeGreaterThan(0)
  })

  it('sorts by override episode numbers rather than the raw parsed episode', async () => {
    const fetchMock = importsFetch({
      files: [overrideSeasonTwoRawOne, overrideSeasonTwoRawThree, overrideSeasonOneRawThree],
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithProviders(<LibraryImportPage />, { route: '/library-import?sort=episode' })

    await screen.findByTestId('source-item-26')
    await screen.findByTestId('source-item-28')

    // Override episodes [3], [4], [5] order 26, 27, 28; the raw parses (9, 9,
    // 1) would put row 28 first instead.
    const ordered = within(screen.getByTestId('library-import-group-waiting'))
      .getAllByTestId(/^source-item-/)
      .map((row) => row.getAttribute('data-testid'))
    expect(ordered).toEqual(['source-item-26', 'source-item-27', 'source-item-28'])
  })

  it('distinguishes an empty title library from a filter with no matches', async () => {
    const fetchMock = importsFetch({ files: [episodeOne] })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-11')
    await selectSource(user, 11)
    await user.click(screen.getByTestId('bulk-action-set-series'))
    await screen.findByRole('heading', { name: 'Set series/film' })
    await screen.findByTestId('set-title-row-series-601')

    await user.type(screen.getByLabelText('Filter series and films'), 'no-such-title')
    expect(await screen.findByTestId('set-title-no-match')).toHaveTextContent(
      'No series or films match this filter.',
    )
    expect(screen.queryByTestId('set-title-empty')).not.toBeInTheDocument()
  })

  it('shows the empty library state when the mirror holds no titles', async () => {
    const fetchMock = importsFetch({ files: [episodeOne], titles: [] })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-11')
    await selectSource(user, 11)
    await user.click(screen.getByTestId('bulk-action-set-series'))
    expect(await screen.findByTestId('set-title-empty')).toHaveTextContent(
      'No series or films in the synced library.',
    )
    expect(screen.queryByTestId('set-title-no-match')).not.toBeInTheDocument()
  })
})

const FOUR_EPISODES = {
  '264:1': [
    {
      library_cache_id: 401,
      series_id: 264,
      season_number: 1,
      episode_number: 1,
      title: 'Pilot',
      air_date: '1981-09-12',
    },
    {
      library_cache_id: 402,
      series_id: 264,
      season_number: 1,
      episode_number: 2,
      title: 'The Magic Forest',
      air_date: '',
    },
    {
      library_cache_id: 403,
      series_id: 264,
      season_number: 1,
      episode_number: 3,
      title: 'A Trip to the Moon',
      air_date: '1981-09-26',
    },
    {
      library_cache_id: 404,
      series_id: 264,
      season_number: 1,
      episode_number: 4,
      title: 'The Howlibird',
      air_date: '1981-10-03',
    },
  ],
}

async function openEpisodePicker(
  user: ReturnType<typeof userEvent.setup>,
  fetchMock: ReturnType<typeof vi.fn>,
) {
  vi.stubGlobal('fetch', fetchMock)
  renderWithProviders(<LibraryImportPage />, { route: '/library-import' })
  await screen.findByTestId('source-item-11')
  await selectSource(user, 11)
  await selectSource(user, 12)
  await user.click(screen.getByTestId('bulk-action-set-episodes'))
  await screen.findByRole('heading', { name: 'Select episodes' })
}

const episodeRowBox = (episode: number) =>
  within(screen.getByTestId(`set-episodes-row-${episode}`)).getByRole('checkbox')

const selectedCount = () => screen.getByTestId('set-episodes-selected')

describe('episode picker multi-select', () => {
  it('supports shift ranges and ctrl/meta toggles and confirms the sorted selection', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo],
      episodes: FOUR_EPISODES,
    })
    const user = userEvent.setup()
    await openEpisodePicker(user, fetchMock)
    await screen.findByTestId('set-episodes-row-4')

    await user.click(episodeRowBox(1))
    expect(episodeRowBox(1)).toBeChecked()
    expect(selectedCount()).toHaveTextContent('1 selected')
    await user.click(episodeRowBox(1))
    expect(episodeRowBox(1)).not.toBeChecked()
    expect(selectedCount()).toHaveTextContent('0 selected')
    await user.click(episodeRowBox(1))
    expect(episodeRowBox(1)).toBeChecked()
    expect(selectedCount()).toHaveTextContent('1 selected')

    fireEvent.click(episodeRowBox(3), { shiftKey: true })
    expect(selectedCount()).toHaveTextContent('3 selected')
    expect(episodeRowBox(1)).toBeChecked()
    expect(episodeRowBox(2)).toBeChecked()
    expect(episodeRowBox(3)).toBeChecked()

    // Shift on an already selected row deselects the inclusive anchor range.
    await user.keyboard('{Shift>}')
    await user.click(episodeRowBox(2))
    await user.keyboard('{/Shift}')
    expect(selectedCount()).toHaveTextContent('1 selected')
    expect(episodeRowBox(1)).not.toBeChecked()
    expect(episodeRowBox(2)).not.toBeChecked()
    expect(episodeRowBox(3)).toBeChecked()

    await user.keyboard('{Control>}')
    await user.click(episodeRowBox(1))
    await user.keyboard('{/Control}')
    expect(selectedCount()).toHaveTextContent('2 selected')

    await user.keyboard('{Meta>}')
    await user.click(episodeRowBox(4))
    await user.keyboard('{/Meta}')
    expect(selectedCount()).toHaveTextContent('3 selected')
    expect(episodeRowBox(3)).toBeChecked()

    await user.click(screen.getByRole('button', { name: 'Select episode(s)' }))
    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      { id: 11, episode_numbers: [1, 3, 4] },
      { id: 12, episode_numbers: [1, 3, 4] },
    ])
  })

  it('header select-all covers visible rows only with partial indeterminate and disabled at zero', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo],
      episodes: FOUR_EPISODES,
    })
    const user = userEvent.setup()
    await openEpisodePicker(user, fetchMock)
    await screen.findByTestId('set-episodes-row-4')

    const selectAll = screen.getByRole('checkbox', {
      name: 'Select all 4 filtered episodes',
    }) as HTMLInputElement
    expect(selectAll).not.toBeChecked()
    expect(selectAll.indeterminate).toBe(false)
    expect(selectAll).toBeEnabled()

    await user.click(episodeRowBox(2))
    expect(selectAll.indeterminate).toBe(true)
    expect(selectAll).not.toBeChecked()

    await user.click(selectAll)
    expect(selectAll).toBeChecked()
    expect(selectAll.indeterminate).toBe(false)
    for (const episode of [1, 2, 3, 4]) expect(episodeRowBox(episode)).toBeChecked()

    const filter = screen.getByLabelText('Filter episodes by title or number')
    await user.type(filter, 'Pilot')
    expect(screen.getByTestId('set-episodes-row-1')).toBeInTheDocument()
    expect(screen.queryByTestId('set-episodes-row-2')).not.toBeInTheDocument()
    const filteredSelectAll = screen.getByRole('checkbox', {
      name: 'Select all 1 filtered episodes',
    }) as HTMLInputElement
    expect(filteredSelectAll).toBeChecked()

    await user.click(filteredSelectAll)
    expect(episodeRowBox(1)).not.toBeChecked()
    expect(selectedCount()).toHaveTextContent('0 selected')
    expect(screen.getByTestId('set-episodes-hidden')).toHaveTextContent('3 hidden — not included')
    expect(screen.getByRole('button', { name: 'Select episode(s)' })).toBeDisabled()

    await user.clear(filter)
    expect(episodeRowBox(1)).not.toBeChecked()
    for (const episode of [2, 3, 4]) expect(episodeRowBox(episode)).toBeChecked()
    expect(selectedCount()).toHaveTextContent('3 selected')

    await user.type(filter, 'no-such-episode')
    expect(screen.queryByTestId('set-episodes-row-1')).not.toBeInTheDocument()
    expect(screen.getByTestId('set-episodes-no-match')).toBeInTheDocument()
    const emptySelectAll = screen.getByRole('checkbox', {
      name: 'Select all 0 filtered episodes',
    })
    expect(emptySelectAll).toBeDisabled()
    expect(emptySelectAll).not.toBeChecked()
  })

  it('keeps filter-hidden episodes selected but excludes them from footer counts and confirm payload', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo],
      episodes: FOUR_EPISODES,
    })
    const user = userEvent.setup()
    await openEpisodePicker(user, fetchMock)
    await screen.findByTestId('set-episodes-row-4')

    await user.click(episodeRowBox(1))
    await user.click(episodeRowBox(3))
    expect(selectedCount()).toHaveTextContent('2 selected')
    expect(screen.queryByTestId('set-episodes-hidden')).not.toBeInTheDocument()

    const filter = screen.getByLabelText('Filter episodes by title or number')
    await user.type(filter, 'magic')
    expect(screen.getByTestId('set-episodes-row-2')).toBeInTheDocument()
    expect(screen.queryByTestId('set-episodes-row-1')).not.toBeInTheDocument()
    expect(selectedCount()).toHaveTextContent('0 selected')
    expect(screen.getByTestId('set-episodes-hidden')).toHaveTextContent('2 hidden — not included')
    expect(screen.getByRole('button', { name: 'Select episode(s)' })).toBeDisabled()

    await user.click(episodeRowBox(2))
    expect(selectedCount()).toHaveTextContent('1 selected')
    expect(screen.getByTestId('set-episodes-hidden')).toHaveTextContent('2 hidden — not included')
    expect(screen.getByRole('button', { name: 'Select episode(s)' })).toBeEnabled()

    // Hidden selections survive clearing the filter and reappear as checked.
    await user.clear(filter)
    expect(selectedCount()).toHaveTextContent('3 selected')
    expect(screen.queryByTestId('set-episodes-hidden')).not.toBeInTheDocument()
    for (const episode of [1, 2, 3]) expect(episodeRowBox(episode)).toBeChecked()
    expect(episodeRowBox(4)).not.toBeChecked()

    await user.type(filter, 'magic')
    expect(selectedCount()).toHaveTextContent('1 selected')
    await user.click(screen.getByRole('button', { name: 'Select episode(s)' }))
    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1),
    )
    const [call] = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(JSON.parse(String((call[1] as RequestInit | undefined)?.body))).toEqual([
      { id: 11, episode_numbers: [2] },
      { id: 12, episode_numbers: [2] },
    ])
  })

  it('Clear clears visible and hidden selections and is disabled when the selection is empty', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo],
      episodes: FOUR_EPISODES,
    })
    const user = userEvent.setup()
    await openEpisodePicker(user, fetchMock)
    await screen.findByTestId('set-episodes-row-4')

    const clear = screen.getByRole('button', { name: 'Clear' })
    expect(clear).toBeDisabled()

    await user.click(episodeRowBox(1))
    await user.click(episodeRowBox(3))
    expect(clear).toBeEnabled()

    const filter = screen.getByLabelText('Filter episodes by title or number')
    await user.type(filter, 'magic')
    expect(screen.getByTestId('set-episodes-hidden')).toHaveTextContent('2 hidden — not included')

    await user.click(clear)
    expect(clear).toBeDisabled()
    expect(selectedCount()).toHaveTextContent('0 selected')
    expect(screen.queryByTestId('set-episodes-hidden')).not.toBeInTheDocument()

    await user.clear(filter)
    for (const episode of [1, 2, 3, 4]) expect(episodeRowBox(episode)).not.toBeChecked()
    expect(
      screen.getByRole('checkbox', { name: 'Select all 4 filtered episodes' }),
    ).not.toBeChecked()
  })

  it('wires Space, Shift+Space and Ctrl+A to the shared selection inside the list only', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo],
      episodes: FOUR_EPISODES,
    })
    const user = userEvent.setup()
    await openEpisodePicker(user, fetchMock)
    await screen.findByTestId('set-episodes-row-4')

    episodeRowBox(1).focus()
    await user.keyboard(' ')
    expect(episodeRowBox(1)).toBeChecked()
    expect(selectedCount()).toHaveTextContent('1 selected')

    episodeRowBox(3).focus()
    fireEvent.keyDown(episodeRowBox(3), { key: ' ', shiftKey: true })
    expect(selectedCount()).toHaveTextContent('3 selected')
    expect(episodeRowBox(2)).toBeChecked()
    expect(episodeRowBox(3)).toBeChecked()

    await user.click(screen.getByRole('button', { name: 'Clear' }))
    await user.click(episodeRowBox(4))
    expect(selectedCount()).toHaveTextContent('1 selected')

    const filter = screen.getByLabelText('Filter episodes by title or number')
    await user.type(filter, 'Pilot')
    expect(screen.queryByTestId('set-episodes-row-4')).not.toBeInTheDocument()
    expect(selectedCount()).toHaveTextContent('0 selected')

    // The filter sits outside the list container: Ctrl+A there is left to the
    // text input and never selects episodes.
    filter.focus()
    const filterCtrlA = createEvent.keyDown(filter, { key: 'a', ctrlKey: true })
    fireEvent(filter, filterCtrlA)
    expect(filterCtrlA.defaultPrevented).toBe(false)
    expect(selectedCount()).toHaveTextContent('0 selected')

    const list = screen.getByTestId('set-episodes-list')
    list.focus()
    fireEvent.keyDown(list, { key: 'a', ctrlKey: true })
    expect(selectedCount()).toHaveTextContent('1 selected')
    expect(episodeRowBox(1)).toBeChecked()
    expect(screen.getByTestId('set-episodes-hidden')).toHaveTextContent('1 hidden — not included')
  })

  it('Escape clears a non-empty selection inside the list without closing, then closes when empty', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo],
      episodes: FOUR_EPISODES,
    })
    const user = userEvent.setup()
    await openEpisodePicker(user, fetchMock)
    await screen.findByTestId('set-episodes-row-4')

    await user.click(episodeRowBox(2))
    expect(selectedCount()).toHaveTextContent('1 selected')
    const box = episodeRowBox(2)
    box.focus()
    fireEvent.keyDown(box, { key: 'Escape' })
    expect(selectedCount()).toHaveTextContent('0 selected')
    expect(screen.getByRole('heading', { name: 'Select episodes' })).toBeInTheDocument()

    fireEvent.keyDown(box, { key: 'Escape' })
    await waitFor(() =>
      expect(
        screen.queryByRole('heading', { name: 'Select episodes' }),
      ).not.toBeInTheDocument(),
    )
  })

  it('Escape with focus outside the list lets the drawer close even with a non-empty selection', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo],
      episodes: FOUR_EPISODES,
    })
    const user = userEvent.setup()
    await openEpisodePicker(user, fetchMock)
    await screen.findByTestId('set-episodes-row-4')

    await user.click(episodeRowBox(1))
    expect(selectedCount()).toHaveTextContent('1 selected')
    const filter = screen.getByLabelText('Filter episodes by title or number')
    filter.focus()
    fireEvent.keyDown(filter, { key: 'Escape' })
    await waitFor(() =>
      expect(
        screen.queryByRole('heading', { name: 'Select episodes' }),
      ).not.toBeInTheDocument(),
    )
  })

  it('reopening resets the filter and selection', async () => {
    const fetchMock = importsFetch({
      files: [episodeOne, episodeTwo],
      episodes: FOUR_EPISODES,
    })
    const user = userEvent.setup()
    await openEpisodePicker(user, fetchMock)
    await screen.findByTestId('set-episodes-row-4')

    await user.click(episodeRowBox(1))
    const filter = screen.getByLabelText('Filter episodes by title or number')
    await user.type(filter, 'Pilot')
    expect(selectedCount()).toHaveTextContent('1 selected')

    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() =>
      expect(
        screen.queryByRole('heading', { name: 'Select episodes' }),
      ).not.toBeInTheDocument(),
    )

    await user.click(screen.getByTestId('bulk-action-set-episodes'))
    await screen.findByRole('heading', { name: 'Select episodes' })
    expect(screen.getByLabelText('Filter episodes by title or number')).toHaveValue('')
    expect(selectedCount()).toHaveTextContent('0 selected')
    expect(episodeRowBox(1)).not.toBeChecked()
    expect(screen.queryByTestId('set-episodes-hidden')).not.toBeInTheDocument()
  })
})
