import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { LibraryImportPage } from '../pages/LibraryImport'
import { isMethod, jsonResponse, renderWithProviders } from '../test/helpers'

/** One source track, so the row's own Approve logic stays out of the way. */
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

const readyCandidate = {
  id: 7,
  status: 'pending_approval',
  matched: true,
  state: 'ready',
  state_reason: '1 of 1 source track is wanted.',
  library_title: 'Minions and Monsters',
  year: 2026,
  media_type: 'movie',
  season_number: null,
  episode_number: null,
  target_filename: 'Minions and Monsters (2026) [ArcA310].mkv',
  target_path: '/media/Movies/Minions and Monsters (2026) [ArcA310].mkv',
  arr_instance_id: 1,
  arr_instance_name: 'Radarr',
  root_folder: '/media/Movies',
  parse_confidence: 'exact',
  matched_by: 'tmdb',
  parsed_title: 'Minions and Monsters',
  parsed_year: 2026,
  target_languages: ['pl'],
  target_languages_known: true,
  vault_languages: [],
  tracks: [track],
}

const readyFile = {
  path: '/watch/Minions and Monsters 2026 1080p.mp4',
  filename: 'Minions and Monsters 2026 1080p.mp4',
  file_size: 1024,
  modified_at: '2026-11-29T10:11:12Z',
  candidate: readyCandidate,
}

/** An unmatched row arr can still be asked about: it is inside the match gate. */
const notIdentifiedFile = {
  path: '/watch/Unknown Release 2024.mkv',
  filename: 'Unknown Release 2024.mkv',
  file_size: 300,
  modified_at: '2026-11-29T10:15:00Z',
  candidate: {
    ...readyCandidate,
    id: 4,
    matched: false,
    state: 'not_identified',
    state_reason: 'arr has not proved a title; identify it or match it manually.',
    library_title: '',
    year: 0,
    target_filename: '',
    target_path: '',
    arr_instance_id: 0,
    arr_instance_name: '',
    root_folder: '',
    parse_confidence: '',
    matched_by: '',
    parsed_title: '',
    parsed_year: 0,
    target_languages: [],
    target_languages_known: false,
    tracks: [],
    arr_status: 'reachable',
  },
}

const needsMatchFile = {
  path: '/watch/psig-encanto.2021.multi.1080p.br.x264.mkv',
  filename: 'psig-encanto.2021.multi.1080p.br.x264.mkv',
  file_size: 400,
  modified_at: '2026-11-29T10:15:30Z',
  candidate: {
    ...readyCandidate,
    id: 9,
    matched: false,
    state: 'needs_match',
    state_reason: 'The filename could not be read as a title.',
    library_title: '',
    year: 0,
    media_type: 'episode',
    target_filename: '',
    target_path: '',
    tracks: [],
  },
}

/** A failed row has left `pending_approval`: the drawer must never look it up. */
const failedFile = {
  path: '/watch/Failed 2022.mkv',
  filename: 'Failed 2022.mkv',
  file_size: 100,
  modified_at: '2026-11-28T09:00:00Z',
  candidate: {
    ...readyCandidate,
    id: 14,
    status: 'failed',
    state: 'failed',
    state_reason: 'no source tracks were recorded for this approval',
    tracks: [],
  },
}

/** A row matched to S01E06 by override, but parsed from the source as S01E01. */
const episodeFile = {
  path: '/watch/Smurfs.S01E01.1080p.mkv',
  filename: 'Smurfs.S01E01.1080p.mkv',
  file_size: 700,
  modified_at: '2026-11-29T11:00:00Z',
  candidate: {
    ...readyCandidate,
    id: 31,
    library_title: 'The Smurfs',
    year: 1981,
    media_type: 'episode',
    season_number: 1,
    episode_number: 6,
    target_filename: 'The Smurfs S01E06.mkv',
    target_path: '/media/TV/The Smurfs/Season 01/The Smurfs S01E06.mkv',
    parsed_title: 'The Smurfs',
    parsed_year: 1981,
    matched_by: 'tvdb',
    parse_confidence: 'exact',
    series_id: 901,
    override_series_id: 901,
    override_series_title: 'The Smurfs',
    override_series_year: 1981,
    override_season_number: 1,
    override_episode_numbers: [6],
    has_overrides: true,
    parsed_season_numbers: [1],
    parsed_episode_numbers: [1],
    multi_episode: false,
  },
}

const candidatesFor = (id: number) =>
  id === 4
    ? {
        parse: { parsed: true, title: 'Kraina Lodu', year: 2013, quality: '', confidence: 1 },
        candidates: [
          {
            library_cache_id: 21,
            title: 'Kraina Lodu',
            year: 2013,
            media_type: 'movie',
            external_item_id: 812,
            confidence: 1,
            matched_by: 'parse',
          },
        ],
      }
    : {
        parse: { parsed: true, title: 'Minions and Monsters', year: 2026, quality: '', confidence: 1 },
        candidates: [
          {
            library_cache_id: 42,
            title: 'Minions & Monsters',
            year: 2026,
            media_type: 'movie',
            external_item_id: 912,
            confidence: 1,
            matched_by: 'parse_id',
          },
        ],
      }

const episodeCandidates = {
  parse: {
    parsed: true,
    title: 'The Smurfs',
    year: 1981,
    quality: '',
    confidence: 0.9,
    tvdb_id: 1234,
  },
  candidates: [
    {
      library_cache_id: 51,
      title: 'The Smurfs',
      year: 1981,
      media_type: 'episode',
      external_item_id: 101,
      confidence: 0.95,
      matched_by: 'parse',
      season_number: 1,
      episode_number: 1,
    },
    {
      library_cache_id: 51,
      title: 'The Smurfs',
      year: 1981,
      media_type: 'episode',
      external_item_id: 102,
      confidence: 0.9,
      matched_by: 'parse',
      season_number: 1,
      episode_number: 2,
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

type IdentifyAnswer = { body: unknown; status?: number }

/**
 * One mock for the drawer's page: the listing, the settings/languages reads, a
 * per-id identify answer (a function can vary it across calls) and the match
 * route. `hold` leaves a request pending until its signal aborts, which is how
 * a close-in-flight test observes the AbortController.
 */
function identifyFetch(options: {
  files: unknown[]
  identify: (id: number, call: number) => IdentifyAnswer | 'hold'
  reprocess?: (rows: Array<{ id: number; [key: string]: unknown }>) => Response
}) {
  const identifyCalls = new Map<number, number>()
  const signals: AbortSignal[] = []

  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.includes('/api/watch/files') && isMethod(init, 'GET')) {
      return jsonResponse({
        watch_dir: '/watch',
        configured: true,
        scan_error: '',
        policy_error: '',
        items: options.files,
        auto_match: { active: false, queued: 0 },
      })
    }
    if (url.includes('/api/languages')) return jsonResponse(LANGUAGE_VOCABULARY)
    if (url.includes('/api/settings') && isMethod(init, 'GET')) return jsonResponse(SETTINGS)
    const identify = /\/api\/library-import\/(\d+)\/identify/.exec(url)
    if (identify && isMethod(init, 'POST')) {
      const id = Number(identify[1])
      const signal = init?.signal
      if (signal) signals.push(signal)
      const call = (identifyCalls.get(id) ?? 0) + 1
      identifyCalls.set(id, call)
      const answer = options.identify(id, call)
      if (answer === 'hold') {
        return new Promise<Response>((_resolve, reject) => {
          signal?.addEventListener('abort', () =>
            reject(new DOMException('Aborted', 'AbortError')),
          )
        })
      }
      return jsonResponse(answer.body, answer.status ?? 200)
    }
    if (url.includes('/api/library-import/reprocess') && isMethod(init, 'POST')) {
      const rows = JSON.parse(String(init?.body)) as Array<{ id: number }>
      if (options.reprocess) return options.reprocess(rows)
      return jsonResponse({
        rows: rows.map((row) => ({ id: row.id, outcome: 'applied', status: 'pending_approval' })),
      })
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })

  return { fetchMock, signals }
}

function calls(fetchMock: ReturnType<typeof vi.fn>, fragment: string, method: string) {
  return fetchMock.mock.calls.filter(
    ([url, init]) => String(url).includes(fragment) && isMethod(init as RequestInit | undefined, method),
  )
}

type ScopeLabel = 'Auto (both libraries)' | 'Radarr' | 'Sonarr'

async function openIdentifyDrawer(user: ReturnType<typeof userEvent.setup>) {
  await screen.findByTestId('queue-select-all')
  await user.click(screen.getByTestId('queue-select-all'))
  await user.click(screen.getByTestId('bulk-action-identify'))
  return screen.findByRole('heading', { name: 'Identify sources' })
}

async function chooseScope(user: ReturnType<typeof userEvent.setup>, label: ScopeLabel) {
  const scope = screen.getByLabelText('Arr library')
  await user.selectOptions(scope, within(scope).getByRole('option', { name: label }))
}

async function startLookup(
  user: ReturnType<typeof userEvent.setup>,
  label: ScopeLabel = 'Auto (both libraries)',
) {
  await chooseScope(user, label)
  await user.click(screen.getByRole('button', { name: 'Start lookup' }))
}

async function flushTimers(ms = 0) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
}

function openIdentifyDrawerNow() {
  fireEvent.click(screen.getByTestId('queue-select-all'))
  fireEvent.click(screen.getByTestId('bulk-action-identify'))
}

function startLookupNow(label: ScopeLabel = 'Auto (both libraries)') {
  const scope = screen.getByLabelText('Arr library') as HTMLSelectElement
  const value = label === 'Radarr' ? 'radarr' : label === 'Sonarr' ? 'sonarr' : ''
  fireEvent.change(scope, { target: { value } })
  fireEvent.click(screen.getByRole('button', { name: 'Start lookup' }))
}

function watchGets(fetchMock: ReturnType<typeof vi.fn>) {
  return calls(fetchMock, '/api/watch/files', 'GET').length
}

describe('bulk Identify', () => {
  it('opens idle, waits for a scope and Start, then looks up each eligible row', async () => {
    const { fetchMock } = identifyFetch({
      files: [readyFile, notIdentifiedFile, failedFile],
      identify: (id) => ({ body: candidatesFor(id) }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    // Two of the three selected rows are inside the match gate.
    expect(screen.getByTestId('bulk-action-identify')).toHaveTextContent(
      'Identify 2 filtered rows',
    )

    // Opening is idle: no lookup and no scope chosen yet.
    const start = screen.getByRole('button', { name: 'Start lookup' })
    expect(start).toBeDisabled()
    expect((screen.getByLabelText('Arr library') as HTMLSelectElement).value).toBe('unset')
    expect(screen.getByTestId('bulk-identify-row-14')).toHaveTextContent('Not looked up yet.')
    expect(calls(fetchMock, '/identify', 'POST')).toHaveLength(0)

    // Selecting a scope without Start still sends nothing.
    await chooseScope(user, 'Radarr')
    expect(start).toBeEnabled()
    expect(calls(fetchMock, '/identify', 'POST')).toHaveLength(0)

    await user.click(start)

    // One POST per eligible row, and the failed row is not requested at all.
    await waitFor(() => {
      expect(calls(fetchMock, '/api/library-import/7/identify', 'POST')).toHaveLength(1)
      expect(calls(fetchMock, '/api/library-import/4/identify', 'POST')).toHaveLength(1)
    })
    expect(calls(fetchMock, '/api/library-import/14/identify', 'POST')).toHaveLength(0)

    // Lookup alone writes nothing: no /reprocess before an operator pick.
    expect(
      fetchMock.mock.calls.filter(([url]) => String(url).includes('/reprocess')),
    ).toHaveLength(0)

    const readyRow = screen.getByTestId('bulk-identify-row-7')
    const unmatchedRow = screen.getByTestId('bulk-identify-row-4')
    expect(
      await within(readyRow).findByRole('button', { name: /Minions & Monsters \(2026\)/ }),
    ).toBeInTheDocument()
    expect(
      await within(unmatchedRow).findByRole('button', { name: /Kraina Lodu \(2013\)/ }),
    ).toBeInTheDocument()

    const skippedRow = screen.getByTestId('bulk-identify-row-14')
    expect(within(skippedRow).getByText('This row is not waiting for a match.')).toBeInTheDocument()
  })

  it('sends the chosen Radarr scope on every start request', async () => {
    const { fetchMock } = identifyFetch({
      files: [readyFile, notIdentifiedFile],
      identify: (id) => ({ body: candidatesFor(id) }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    await startLookup(user, 'Radarr')

    await waitFor(() => {
      expect(calls(fetchMock, '/api/library-import/7/identify', 'POST')).toHaveLength(1)
      expect(calls(fetchMock, '/api/library-import/4/identify', 'POST')).toHaveLength(1)
    })
    for (const fragment of ['/api/library-import/7/identify', '/api/library-import/4/identify']) {
      const call = calls(fetchMock, fragment, 'POST')[0]
      expect(JSON.parse(String((call[1] as RequestInit).body))).toEqual({ kind: 'radarr' })
    }
  })

  it('sends no kind for an Auto start', async () => {
    const { fetchMock } = identifyFetch({
      files: [readyFile],
      identify: () => ({ body: candidatesFor(7) }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    await startLookup(user, 'Auto (both libraries)')

    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/7/identify', 'POST')).toHaveLength(1),
    )
    const init = calls(fetchMock, '/api/library-import/7/identify', 'POST')[0][1] as RequestInit
    expect(init.body).toBeUndefined()
  })

  it('heads each row from the parsed source coordinates, not a pinned override', async () => {
    const { fetchMock } = identifyFetch({
      files: [episodeFile],
      identify: () => ({
        body: {
          parse: { parsed: true, title: 'The Smurfs', year: 1981, quality: '', confidence: 0.9 },
          candidates: [],
        },
      }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-31')
    await openIdentifyDrawer(user)

    const row = screen.getByTestId('bulk-identify-row-31')
    expect(within(row).getByText('The Smurfs (1981) S01E01')).toBeInTheDocument()
    expect(within(row).queryByText(/S01E06/)).not.toBeInTheDocument()

    await startLookup(user)
    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/31/identify', 'POST')).toHaveLength(1),
    )
    expect(within(row).getByText('The Smurfs (1981) S01E01')).toBeInTheDocument()
    expect(within(row).queryByText(/S01E06/)).not.toBeInTheDocument()
  })

  it('shows episode coordinates, distinct candidate keys and only the picked match state', async () => {
    const { fetchMock } = identifyFetch({
      files: [episodeFile],
      identify: () => ({ body: episodeCandidates }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-31')
    await openIdentifyDrawer(user)
    await startLookup(user)

    const row = screen.getByTestId('bulk-identify-row-31')
    const first = await within(row).findByRole('button', {
      name: /The Smurfs \(1981\) S01E01/,
    })
    const second = within(row).getByRole('button', { name: /The Smurfs \(1981\) S01E02/ })
    expect(first).toHaveAttribute('aria-pressed', 'false')
    expect(second).toHaveAttribute('aria-pressed', 'false')

    await user.click(first)

    await waitFor(() =>
      expect(within(row).getByTestId('bulk-identify-matched-31')).toHaveTextContent(
        'Match set — The Smurfs (1981) S01E01',
      ),
    )
    const matchedStatus = within(row).getByTestId('bulk-identify-matched-31')
    expect(matchedStatus).toHaveAttribute('role', 'status')
    expect(first).toHaveAttribute('aria-pressed', 'true')
    expect(within(first).getByTestId('candidate-selected')).toHaveTextContent('Match set')
    expect(second).toHaveAttribute('aria-pressed', 'false')
    expect(within(second).queryByTestId('candidate-selected')).not.toBeInTheDocument()

    const picks = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(picks).toHaveLength(1)
    expect(JSON.parse(String((picks[0][1] as RequestInit | undefined)?.body))).toEqual([
      { id: 31, library_cache_id: 51, season_number: 1, episode_numbers: [1] },
    ])
  })

  it('reports a failure on that row only and retries it with its current kind', async () => {
    const { fetchMock } = identifyFetch({
      files: [readyFile, notIdentifiedFile],
      identify: (id, call) => {
        if (id === 4 && call === 1) {
          return { body: { error: 'arr could not be reached' }, status: 500 }
        }
        return { body: candidatesFor(id) }
      },
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    await startLookup(user, 'Radarr')

    const failedRow = screen.getByTestId('bulk-identify-row-4')
    expect(
      await within(failedRow).findByText(/Identify failed: arr could not be reached/),
    ).toBeInTheDocument()
    // The other row still rendered its candidates.
    expect(
      await within(screen.getByTestId('bulk-identify-row-7')).findByRole('button', {
        name: /Minions & Monsters \(2026\)/,
      }),
    ).toBeInTheDocument()

    await user.click(within(failedRow).getByRole('button', { name: 'Retry' }))

    expect(
      await within(failedRow).findByRole('button', { name: /Kraina Lodu \(2013\)/ }),
    ).toBeInTheDocument()
    const retries = calls(fetchMock, '/api/library-import/4/identify', 'POST')
    expect(retries).toHaveLength(2)
    expect(JSON.parse(String((retries[1][1] as RequestInit).body))).toEqual({ kind: 'radarr' })
    // The retry never re-runs the healthy row.
    expect(calls(fetchMock, '/api/library-import/7/identify', 'POST')).toHaveLength(1)
  })

  it('ambiguous kind offers the kind buttons for that row and uses the chosen kind', async () => {
    const { fetchMock } = identifyFetch({
      files: [notIdentifiedFile],
      identify: (_id, call) =>
        call === 1
          ? {
              body: {
                error: 'Two arr libraries are configured; choose one.',
                code: 'ambiguous_kind',
                kinds: ['radarr', 'sonarr'],
              },
              status: 409,
            }
          : { body: candidatesFor(4) },
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-4')
    await openIdentifyDrawer(user)
    await startLookup(user)

    const row = screen.getByTestId('bulk-identify-row-4')
    expect(await within(row).findByTestId('identify-ambiguous')).toBeInTheDocument()
    expect(within(row).getByRole('button', { name: 'Radarr' })).toBeInTheDocument()
    const sonarr = within(row).getByRole('button', { name: 'Sonarr' })

    // Choosing one of arr's kinds re-runs only that row with that kind.
    await user.click(sonarr)
    expect(
      await within(row).findByRole('button', { name: /Kraina Lodu \(2013\)/ }),
    ).toBeInTheDocument()
    const posts = calls(fetchMock, '/api/library-import/4/identify', 'POST')
    expect(posts).toHaveLength(2)
    expect(JSON.parse(String((posts[1][1] as RequestInit).body))).toEqual({ kind: 'sonarr' })
  })

  it('picking a candidate matches that row only', async () => {
    const { fetchMock } = identifyFetch({
      files: [readyFile, notIdentifiedFile],
      identify: (id) => ({ body: candidatesFor(id) }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    await startLookup(user)

    const unmatchedRow = screen.getByTestId('bulk-identify-row-4')
    await user.click(await within(unmatchedRow).findByRole('button', { name: /Kraina Lodu/ }))

    await waitFor(() =>
      expect(within(unmatchedRow).getByTestId('bulk-identify-matched-4')).toHaveTextContent(
        'Match set — Kraina Lodu (2013)',
      ),
    )
    const picks = calls(fetchMock, '/api/library-import/reprocess', 'POST')
    expect(picks).toHaveLength(1)
    expect(JSON.parse(String((picks[0][1] as RequestInit | undefined)?.body))).toEqual([
      { id: 4, library_cache_id: 21 },
    ])
  })

  it('keeps the previous match and shows the error when a pick fails', async () => {
    let reprocessCall = 0
    const { fetchMock } = identifyFetch({
      files: [readyFile],
      identify: (id) => ({ body: candidatesFor(id) }),
      reprocess: (rows) => {
        reprocessCall += 1
        if (reprocessCall === 1) {
          return jsonResponse({
            rows: rows.map((row) => ({
              id: row.id,
              outcome: 'applied',
              status: 'pending_approval',
            })),
          })
        }
        return jsonResponse({
          rows: rows.map((row) => ({
            id: row.id,
            outcome: 'skipped',
            reason: 'The library row is gone.',
            code: 'not_found',
          })),
        })
      },
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    await startLookup(user)

    const row = screen.getByTestId('bulk-identify-row-7')
    const candidate = await within(row).findByRole('button', {
      name: /Minions & Monsters \(2026\)/,
    })
    await user.click(candidate)
    await waitFor(() =>
      expect(within(row).getByTestId('bulk-identify-matched-7')).toHaveTextContent(
        'Match set — Minions & Monsters (2026)',
      ),
    )
    expect(candidate).toHaveAttribute('aria-pressed', 'true')

    await user.click(candidate)
    expect(await within(row).findByText('Could not match: The library row is gone.')).toBeInTheDocument()
    expect(within(row).getByTestId('bulk-identify-matched-7')).toHaveTextContent(
      'Match set — Minions & Monsters (2026)',
    )
    expect(candidate).toHaveAttribute('aria-pressed', 'true')
    expect(candidate).toBeEnabled()
  })

  it('changing scope after start re-runs eligible rows and preserves an already matched row', async () => {
    const { fetchMock } = identifyFetch({
      files: [readyFile, notIdentifiedFile, failedFile],
      identify: (id) => ({ body: candidatesFor(id) }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    await startLookup(user, 'Auto (both libraries)')

    await waitFor(() => {
      expect(calls(fetchMock, '/api/library-import/7/identify', 'POST')).toHaveLength(1)
      expect(calls(fetchMock, '/api/library-import/4/identify', 'POST')).toHaveLength(1)
    })

    const unmatchedRow = screen.getByTestId('bulk-identify-row-4')
    await user.click(
      await within(unmatchedRow).findByRole('button', { name: /Kraina Lodu \(2013\)/ }),
    )
    await waitFor(() =>
      expect(within(unmatchedRow).getByTestId('bulk-identify-matched-4')).toHaveTextContent(
        'Match set — Kraina Lodu (2013)',
      ),
    )

    await chooseScope(user, 'Radarr')

    // Only the unmatched eligible row is looked up again, now with Radarr.
    await waitFor(() =>
      expect(calls(fetchMock, '/api/library-import/7/identify', 'POST')).toHaveLength(2),
    )
    expect(calls(fetchMock, '/api/library-import/4/identify', 'POST')).toHaveLength(1)
    expect(calls(fetchMock, '/api/library-import/14/identify', 'POST')).toHaveLength(0)
    const rerun = calls(fetchMock, '/api/library-import/7/identify', 'POST')[1]
    expect(JSON.parse(String((rerun[1] as RequestInit).body))).toEqual({ kind: 'radarr' })
    expect(within(unmatchedRow).getByTestId('bulk-identify-matched-4')).toHaveTextContent(
      'Match set — Kraina Lodu (2013)',
    )
    expect(
      within(unmatchedRow).getByRole('button', { name: /Kraina Lodu \(2013\)/ }),
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(screen.getByTestId('bulk-identify-row-14')).getByText(
        'This row is not waiting for a match.',
      ),
    ).toBeInTheDocument()
  })

  it('closing before start sends nothing and reopening resets to idle', async () => {
    const { fetchMock } = identifyFetch({
      files: [readyFile, notIdentifiedFile],
      identify: (id) => ({ body: candidatesFor(id) }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    await chooseScope(user, 'Radarr')
    await user.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() =>
      expect(screen.queryByRole('heading', { name: 'Identify sources' })).not.toBeInTheDocument(),
    )
    expect(calls(fetchMock, '/identify', 'POST')).toHaveLength(0)

    // Reopening starts idle again: scope unset, Start disabled, nothing sent.
    await user.click(screen.getByTestId('bulk-action-identify'))
    await screen.findByRole('heading', { name: 'Identify sources' })
    expect((screen.getByLabelText('Arr library') as HTMLSelectElement).value).toBe('unset')
    expect(screen.getByRole('button', { name: 'Start lookup' })).toBeDisabled()
    expect(screen.getByTestId('bulk-identify-row-7')).toHaveTextContent('Not looked up yet.')
    expect(calls(fetchMock, '/identify', 'POST')).toHaveLength(0)

    // Pick a match, close, reopen: the match state is discarded too.
    await startLookup(user)
    const unmatchedRow = screen.getByTestId('bulk-identify-row-4')
    await user.click(
      await within(unmatchedRow).findByRole('button', { name: /Kraina Lodu \(2013\)/ }),
    )
    await waitFor(() =>
      expect(within(unmatchedRow).getByTestId('bulk-identify-matched-4')).toHaveTextContent(
        'Match set — Kraina Lodu (2013)',
      ),
    )
    const postsBeforeClose = calls(fetchMock, '/identify', 'POST').length
    await user.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() =>
      expect(screen.queryByRole('heading', { name: 'Identify sources' })).not.toBeInTheDocument(),
    )
    await user.click(screen.getByTestId('bulk-action-identify'))
    await screen.findByRole('heading', { name: 'Identify sources' })
    expect(screen.queryByTestId('bulk-identify-matched-4')).not.toBeInTheDocument()
    expect(screen.getByTestId('bulk-identify-row-7')).toHaveTextContent('Not looked up yet.')
    expect((screen.getByLabelText('Arr library') as HTMLSelectElement).value).toBe('unset')
    expect(calls(fetchMock, '/identify', 'POST')).toHaveLength(postsBeforeClose)
  })

  it('closing the drawer aborts the lookups still in flight', async () => {
    const { fetchMock, signals } = identifyFetch({
      files: [readyFile, notIdentifiedFile, needsMatchFile],
      identify: () => 'hold',
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await openIdentifyDrawer(user)
    await startLookup(user)

    // Concurrency 2: two lookups are open and the third is still queued.
    await waitFor(() => expect(signals).toHaveLength(2))

    await user.click(screen.getByRole('button', { name: 'Close' }))

    await waitFor(() => {
      expect(signals.every((signal) => signal.aborted)).toBe(true)
    })
    expect(calls(fetchMock, '/api/library-import/9/identify', 'POST')).toHaveLength(0)
    expect(screen.queryByRole('heading', { name: 'Identify sources' })).not.toBeInTheDocument()
  })

  it('signals a wake after a lookup settles so polling boosts to 2 s while inactive', async () => {
    vi.useFakeTimers()
    const { fetchMock } = identifyFetch({
      files: [notIdentifiedFile],
      identify: (id) => ({ body: candidatesFor(id) }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const { client, unmount } = renderWithProviders(<LibraryImportPage />, {
      route: '/library-import',
    })
    try {
      await flushTimers()
      expect(watchGets(fetchMock)).toBe(1)

      openIdentifyDrawerNow()
      startLookupNow()
      await flushTimers()
      expect(calls(fetchMock, '/api/library-import/4/identify', 'POST')).toHaveLength(1)
      expect(screen.getByTestId('bulk-identify-row-4')).toBeInTheDocument()

      // The next idle tick still runs at 5 s; the open wake window then boosts
      // the following inactive refetch to 2 s.
      await flushTimers(5_000)
      expect(watchGets(fetchMock)).toBe(2)
      await flushTimers(2_000)
      expect(watchGets(fetchMock)).toBe(3)
      unmount()
      client.clear()
    } finally {
      vi.useRealTimers()
    }
  })

  it('does not open a wake window for aborted lookups', async () => {
    vi.useFakeTimers()
    const { fetchMock, signals } = identifyFetch({
      files: [notIdentifiedFile],
      identify: () => 'hold',
    })
    vi.stubGlobal('fetch', fetchMock)
    const { client, unmount } = renderWithProviders(<LibraryImportPage />, {
      route: '/library-import',
    })
    try {
      await flushTimers()
      openIdentifyDrawerNow()
      startLookupNow()
      await flushTimers()
      expect(signals).toHaveLength(1)

      fireEvent.click(screen.getByRole('button', { name: 'Close' }))
      await flushTimers()
      expect(signals[0]?.aborted).toBe(true)
      expect(watchGets(fetchMock)).toBe(1)

      await flushTimers(5_000)
      expect(watchGets(fetchMock)).toBe(2)
      await flushTimers(2_000)
      expect(watchGets(fetchMock)).toBe(2)
      await flushTimers(3_000)
      expect(watchGets(fetchMock)).toBe(3)
      unmount()
      client.clear()
    } finally {
      vi.useRealTimers()
    }
  })

  it('signals a wake after a successful match pick keeps polling at 2 s', async () => {
    vi.useFakeTimers()
    const { fetchMock } = identifyFetch({
      files: [notIdentifiedFile],
      identify: (id) => ({ body: candidatesFor(id) }),
    })
    vi.stubGlobal('fetch', fetchMock)
    const { client, unmount } = renderWithProviders(<LibraryImportPage />, {
      route: '/library-import',
    })
    try {
      await flushTimers()
      openIdentifyDrawerNow()
      startLookupNow()
      await flushTimers()

      // Let the lookup's own 15 s wake window expire and idle polls settle, so
      // only the pick's wake signal can produce the 2 s cadence asserted below.
      await flushTimers(20_000)
      const beforePick = watchGets(fetchMock)

      const unmatchedRow = screen.getByTestId('bulk-identify-row-4')
      fireEvent.click(within(unmatchedRow).getByRole('button', { name: /Kraina Lodu/ }))
      await flushTimers()

      expect(calls(fetchMock, '/api/library-import/reprocess', 'POST')).toHaveLength(1)
      expect(screen.getByTestId('bulk-identify-matched-4')).toHaveTextContent(
        'Match set — Kraina Lodu (2013)',
      )
      // The pick invalidated the listing; its inactive refetch still polls at 2 s.
      expect(watchGets(fetchMock)).toBe(beforePick + 1)
      await flushTimers(2_000)
      expect(watchGets(fetchMock)).toBe(beforePick + 2)
      unmount()
      client.clear()
    } finally {
      vi.useRealTimers()
    }
  })
})
