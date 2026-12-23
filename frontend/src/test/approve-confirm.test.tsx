import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { LibraryImportPage } from '../pages/LibraryImport'
import { queryKeys } from '../lib/hooks'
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

function manualCandidate(id: number, overrides: Record<string, unknown> = {}) {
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
    target_filename: `The Smurfs S01E0${id}.mkv`,
    target_path: `/media/tv/The Smurfs/Season 1/The Smurfs S01E0${id}.mkv`,
    arr_instance_id: 2,
    arr_instance_name: 'Sonarr',
    root_folder: '/media/tv',
    parse_confidence: 'manual',
    matched_by: '',
    parsed_title: 'smurfs',
    parsed_year: 1981,
    parsed_season_numbers: [1],
    parsed_episode_numbers: [1],
    multi_episode: false,
    override_series_id: 264,
    override_series_title: 'The Smurfs',
    override_series_year: 1981,
    override_season_number: 1,
    override_episode_numbers: [1],
    has_overrides: true,
    target_languages: ['pl'],
    target_languages_known: true,
    vault_languages: [],
    tracks: [track],
    language_assignments: [],
    ...overrides,
  }
}

function autoMovieCandidate(id: number, overrides: Record<string, unknown> = {}) {
  return {
    id,
    status: 'pending_approval',
    matched: true,
    state: 'ready',
    state_reason: '1 of 1 source track is wanted.',
    library_title: 'Encanto',
    year: 2021,
    media_type: 'movie',
    season_number: null,
    episode_number: null,
    series_id: 0,
    target_filename: 'Encanto (2021).mkv',
    target_path: '/media/movies/Encanto (2021)/Encanto (2021).mkv',
    arr_instance_id: 1,
    arr_instance_name: 'Radarr',
    root_folder: '/media/movies',
    parse_confidence: 'exact',
    matched_by: 'tmdb',
    parsed_title: 'Encanto',
    parsed_year: 2021,
    parsed_season_numbers: [],
    parsed_episode_numbers: [],
    multi_episode: false,
    has_overrides: false,
    target_languages: ['pl'],
    target_languages_known: true,
    vault_languages: [],
    tracks: [track],
    language_assignments: [],
    ...overrides,
  }
}

function watchFile(id: number, candidate: Record<string, unknown>, filename?: string) {
  const name = filename ?? `source-${id}.mkv`
  return {
    path: `/watch/${name}`,
    filename: name,
    file_size: 1024,
    modified_at: '2026-12-01T10:00:00Z',
    candidate,
  }
}

const LANGUAGE_VOCABULARY = {
  languages: [{ code: 'pl', iso3: 'pol', iso2b: 'pol', name: 'Polish' }],
}

const SETTINGS = {
  settings: {
    'watch.options': { scan_interval_sec: 10, stability_check_interval_sec: 5, process_mode: 'manual' },
    'security.options': { allow_force_tag_override: false },
  },
}

type Posted = { url: string; body: Record<string, unknown> }

function importsFetch(files: unknown[]) {
  const bulkPosts: Posted[] = []
  const singlePosts: Posted[] = []
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.includes('/api/watch/files') && isMethod(init, 'GET')) {
      return jsonResponse({
        watch_dir: '/watch',
        configured: true,
        scan_error: '',
        policy_error: '',
        items: files,
      })
    }
    if (url.includes('/api/languages')) return jsonResponse(LANGUAGE_VOCABULARY)
    if (url.includes('/api/settings') && isMethod(init, 'GET')) return jsonResponse(SETTINGS)
    if (url.includes('/api/library-import/bulk/approve') && isMethod(init, 'POST')) {
      const body = JSON.parse(String(init?.body)) as {
        rows: Array<{ id: number }>
        confirm?: boolean
      }
      bulkPosts.push({ url, body: body as unknown as Record<string, unknown> })
      return jsonResponse({
        results: body.rows.map((row) => ({
          id: row.id,
          outcome: 'applied',
          status: 'extracting',
        })),
      })
    }
    if (/\/api\/library-import\/\d+\/approve$/.test(url) && isMethod(init, 'POST')) {
      const body = JSON.parse(String(init?.body)) as Record<string, unknown>
      singlePosts.push({ url, body })
      return jsonResponse({ approved: true })
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
  return { fetchMock, bulkPosts, singlePosts }
}

function calls(fetchMock: ReturnType<typeof vi.fn>, fragment: string, method: string) {
  return fetchMock.mock.calls.filter(
    ([url, init]) =>
      String(url).includes(fragment) && isMethod(init as RequestInit | undefined, method),
  )
}

describe('approval confirmation for manually assigned sources', () => {
  it('bulk approve of a manual assignment asks for confirmation and cancel posts nothing', async () => {
    const { fetchMock, bulkPosts } = importsFetch([
      watchFile(21, manualCandidate(21, { target_filename: 'The Smurfs S01E01.mkv' })),
      watchFile(
        22,
        manualCandidate(22, {
          episode_number: 2,
          override_episode_numbers: [2],
          target_filename: 'The Smurfs S01E02.mkv',
        }),
      ),
    ])
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-21')
    await user.click(screen.getByTestId('queue-select-all'))
    await user.click(screen.getByTestId('bulk-action-approve'))

    expect(
      await screen.findByRole('heading', { name: 'Approve 2 sources?' }),
    ).toBeInTheDocument()
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByText('source-21.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E01')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E02')).toBeInTheDocument()
    expect(within(dialog).getAllByText('Manual')).toHaveLength(2)
    expect(within(dialog).getByText('The Smurfs S01E01.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E02.mkv')).toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: 'Cancel' }))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(bulkPosts).toHaveLength(0)
    expect(calls(fetchMock, '/api/library-import/bulk/approve', 'POST')).toHaveLength(0)
    expect(screen.getByTestId('bulk-selection-count')).toHaveTextContent('2 selected rows')
  })

  it('confirming bulk approve shows the rows and assignments and sends confirm true', async () => {
    const rows: unknown[] = [watchFile(1, manualCandidate(1, { target_filename: 'The Smurfs S01E01.mkv' }), 'manual-source.mkv')]
    for (let id = 2; id <= 51; id += 1) {
      rows.push(watchFile(id, autoMovieCandidate(id)))
    }
    const { fetchMock, bulkPosts } = importsFetch(rows)
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-1')
    await user.click(screen.getByTestId('queue-select-all'))
    expect(screen.getByTestId('bulk-selection-count')).toHaveTextContent('51 selected rows')
    await user.click(screen.getByTestId('bulk-action-approve'))

    expect(
      await screen.findByRole('heading', { name: 'Approve 51 sources?' }),
    ).toBeInTheDocument()
    const dialog = screen.getByRole('dialog')
    const manualRow = within(dialog).getByTestId('approve-confirm-row-1')
    expect(within(manualRow).getByText('manual-source.mkv')).toBeInTheDocument()
    expect(within(manualRow).getByText('The Smurfs S01E01')).toBeInTheDocument()
    expect(within(manualRow).getByText('Manual')).toBeInTheDocument()
    expect(within(manualRow).getByText('The Smurfs S01E01.mkv')).toBeInTheDocument()
    const autoRow = within(dialog).getByTestId('approve-confirm-row-2')
    expect(within(autoRow).getByText('source-2.mkv')).toBeInTheDocument()
    expect(within(autoRow).getByText('Encanto (2021)')).toBeInTheDocument()
    expect(within(autoRow).queryByText('Manual')).not.toBeInTheDocument()
    expect(within(autoRow).getByText('Encanto (2021).mkv')).toBeInTheDocument()
    expect(
      within(dialog).getAllByTestId(/^approve-confirm-row-/),
    ).toHaveLength(51)

    await user.click(within(dialog).getByRole('button', { name: 'Approve 51 sources' }))

    await waitFor(() => expect(bulkPosts).toHaveLength(2))
    expect(bulkPosts[0].body.confirm).toBe(true)
    expect(bulkPosts[1].body.confirm).toBe(true)
    const firstRows = bulkPosts[0].body.rows as Array<{ id: number }>
    const secondRows = bulkPosts[1].body.rows as Array<{ id: number }>
    expect(firstRows).toHaveLength(50)
    expect(secondRows).toHaveLength(1)
    expect([...firstRows, ...secondRows].map((row) => row.id)).toEqual(
      Array.from({ length: 51 }, (_, index) => index + 1),
    )
    await waitFor(() =>
      expect(screen.getByTestId('bulk-result-summary')).toHaveTextContent(
        'Approve: 51 applied, 0 skipped, 0 failed.',
      ),
    )
  })

  it('bulk approve of exact automatic rows stays immediate without confirm', async () => {
    const { fetchMock, bulkPosts } = importsFetch([
      watchFile(7, autoMovieCandidate(7)),
      watchFile(8, autoMovieCandidate(8, { target_filename: 'Encanto 2.mkv' })),
    ])
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-7')
    await user.click(screen.getByTestId('queue-select-all'))
    await user.click(screen.getByTestId('bulk-action-approve'))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await waitFor(() => expect(bulkPosts).toHaveLength(1))
    expect(bulkPosts[0].body).not.toHaveProperty('confirm')
    const bodyRows = bulkPosts[0].body.rows as Array<{ id: number }>
    expect(bodyRows.map((row) => row.id)).toEqual([7, 8])
  })

  it('single manually matched row asks for confirmation and sends confirm true', async () => {
    const { fetchMock, singlePosts } = importsFetch([
      watchFile(21, manualCandidate(21, { target_filename: 'The Smurfs S01E01.mkv' }), 'manual-source.mkv'),
    ])
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    const row = await screen.findByTestId('source-item-21')
    await user.click(within(row).getByRole('button', { name: 'Approve' }))

    expect(
      await screen.findByRole('heading', { name: 'Approve this source?' }),
    ).toBeInTheDocument()
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByRole('button', { name: 'Cancel' })).toHaveFocus()
    expect(within(dialog).getByText('manual-source.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E01')).toBeInTheDocument()
    expect(within(dialog).getByText('Manual')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E01.mkv')).toBeInTheDocument()

    // Escape cancels and writes nothing.
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(singlePosts).toHaveLength(0)

    await user.click(within(row).getByRole('button', { name: 'Approve' }))
    const secondDialog = await screen.findByRole('dialog')
    const confirm = within(secondDialog).getByRole('button', { name: 'Approve source' })
    confirm.focus()
    await user.keyboard('{Enter}')
    expect(singlePosts).toHaveLength(0)
    expect(screen.getByRole('dialog')).toBeInTheDocument()

    await user.click(confirm)
    await waitFor(() => expect(singlePosts).toHaveLength(1))
    expect(singlePosts[0].url).toContain('/api/library-import/21/approve')
    expect(singlePosts[0].body).toEqual({
      tracks: [{ stream_index: 1, lang_iso2: 'pl', language_confirmed: false }],
      confirm: true,
    })
  })

  it('exact row single-click approval is unchanged and sends no confirm key', async () => {
    const { fetchMock, singlePosts } = importsFetch([watchFile(7, autoMovieCandidate(7))])
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    const row = await screen.findByTestId('source-item-7')
    await user.click(within(row).getByRole('button', { name: 'Approve' }))

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await waitFor(() => expect(singlePosts).toHaveLength(1))
    expect(singlePosts[0].url).toContain('/api/library-import/7/approve')
    expect(singlePosts[0].body).toEqual({
      tracks: [{ stream_index: 1, lang_iso2: 'pl', language_confirmed: false }],
    })
    expect(calls(fetchMock, '/api/library-import/7/approve', 'POST')).toHaveLength(1)
  })

  it('keeps the open snapshot while the listing changes and confirms the captured rows', async () => {
    const files: unknown[] = [
      watchFile(
        21,
        manualCandidate(21, { target_filename: 'The Smurfs S01E01.mkv' }),
        'manual-source-21.mkv',
      ),
      watchFile(
        22,
        manualCandidate(22, {
          episode_number: 2,
          override_episode_numbers: [2],
          target_filename: 'The Smurfs S01E02.mkv',
        }),
        'manual-source-22.mkv',
      ),
    ]
    const { fetchMock, bulkPosts } = importsFetch(files)
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    const { client } = renderWithProviders(<LibraryImportPage />, { route: '/library-import' })

    await screen.findByTestId('source-item-21')
    await user.click(screen.getByTestId('queue-select-all'))
    await user.click(screen.getByTestId('bulk-action-approve'))
    expect(
      await screen.findByRole('heading', { name: 'Approve 2 sources?' }),
    ).toBeInTheDocument()
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByText('manual-source-21.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E01')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E01.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('manual-source-22.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E02')).toBeInTheDocument()

    files.splice(
      0,
      files.length,
      watchFile(
        21,
        manualCandidate(21, {
          episode_number: 9,
          override_episode_numbers: [9],
          target_filename: 'CHANGED-21.mkv',
          tracks: [{ ...track, stream_index: 2, language: 'en', language_raw: 'eng' }],
        }),
        'changed-21.mkv',
      ),
      watchFile(
        22,
        manualCandidate(22, {
          episode_number: 8,
          override_episode_numbers: [8],
          target_filename: 'CHANGED-22.mkv',
          tracks: [{ ...track, stream_index: 2, language: 'en', language_raw: 'eng' }],
        }),
        'changed-22.mkv',
      ),
    )
    await client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    await waitFor(() =>
      expect(within(screen.getByTestId('source-item-21')).getByText('changed-21.mkv')).toBeInTheDocument(),
    )

    // The open dialog still shows the snapshot from when it opened.
    expect(within(dialog).getByText('manual-source-21.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E01')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E01.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('manual-source-22.mkv')).toBeInTheDocument()
    expect(within(dialog).getByText('The Smurfs S01E02')).toBeInTheDocument()
    expect(within(dialog).queryByText('changed-21.mkv')).not.toBeInTheDocument()
    expect(within(dialog).queryByText('CHANGED-21.mkv')).not.toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: 'Approve 2 sources' }))
    await waitFor(() => expect(bulkPosts).toHaveLength(1))
    expect(bulkPosts[0].body.confirm).toBe(true)
    expect(bulkPosts[0].body.rows).toEqual([
      {
        id: 21,
        tracks: [{ stream_index: 1, lang_iso2: 'pl', language_confirmed: false }],
      },
      {
        id: 22,
        tracks: [{ stream_index: 1, lang_iso2: 'pl', language_confirmed: false }],
      },
    ])
  })
})
