import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { VaultImportPage } from '../pages/VaultImport'
import { queryKeys } from '../lib/hooks'
import { isMethod, jsonResponse, renderWithProviders } from '../test/helpers'

const MATCHED_PATH =
  'movies/Matched Movie (2001) [tmdb-100] [imdb-tt1000001] [Dubbing] [Archival].pl.mka'
const ORPHAN_PATH =
  'orphan/Orphan Movie (1999) [tmdb-999] [Dubbing] [Archival].pl.mka'
const MANUAL_PATH =
  'manual/Old Movie (1998) [tmdb-777] [Lektor] [Archival].en.mka'
const ALREADY_PATH =
  'already/Already (2002) [tmdb-101] [Standard] [Archival].en.mka'
const DUPLICATE_PATH =
  'dupes/a/Dupe (2004) [tmdb-103] [Dubbing] [Archival].pl.mka'
const UNIMPORTABLE_PATH = 'bad/Unparseable.mka'

// Real nanosecond mtime values exceed Number.MAX_SAFE_INTEGER; the raw JSON
// token is kept exact between scan and apply.
const MTIME_NS = '1700000000123456789'
const MTIME_NUMBER = Number(MTIME_NS)

const STATUS_READY = { ready: true, vault_root: '/vault', reasons: [] }

const STATUS_NOT_READY = {
  ready: false,
  vault_root: '/vault',
  reasons: [
    {
      code: 'arr_not_configured',
      message: 'Configure an enabled Radarr or Sonarr connection before importing into the vault',
      link: 'settings-connections',
    },
    {
      code: 'library_not_synced',
      message: 'Sync the library from Radarr or Sonarr so titles can be matched',
      link: 'library-refresh',
    },
  ],
}

function parsed(overrides: Record<string, unknown> = {}) {
  return {
    media_type: 'movie',
    title: 'Matched Movie',
    year: 2001,
    season: null,
    episode: null,
    tmdb_id: 100,
    tvdb_id: 0,
    imdb_id: 'tt1000001',
    variant: 'dubbing',
    role: 'archival',
    lang_iso2: 'pl',
    ...overrides,
  }
}

function vaultMedia(overrides: Record<string, unknown> = {}) {
  return {
    media_type: 'movie',
    title: 'Matched Movie',
    year: 2001,
    tmdb_id: 100,
    tvdb_id: 0,
    imdb_id: 'tt1000001',
    original_language_iso2: 'en',
    vault_folder_path: 'movies/Matched Movie (2001)',
    ...overrides,
  }
}

function wireRow(overrides: Record<string, unknown> = {}) {
  return {
    path: MATCHED_PATH,
    size: 1024,
    mtime_ns: MTIME_NS,
    status: 'matched',
    reason: '',
    selectable: true,
    recommended: true,
    warning: '',
    parsed: parsed(),
    vault_media: vaultMedia(),
    existing_track_id: null,
    ...overrides,
  }
}

const MATCHED_ROW = wireRow()

const ORPHAN_ROW = wireRow({
  path: ORPHAN_PATH,
  status: 'not_in_mirror',
  parsed: parsed({ title: 'Orphan Movie', year: 1999, tmdb_id: 999, imdb_id: '' }),
  vault_media: vaultMedia({
    title: 'Orphan Movie',
    year: 1999,
    tmdb_id: 999,
    imdb_id: '',
    vault_folder_path: 'orphan',
  }),
  recommended: false,
})

const RESOLVED_ORPHAN_ROW = wireRow({
  path: ORPHAN_PATH,
  status: 'manual',
  warning: 'filename_disagrees',
  recommended: false,
  parsed: parsed({ title: 'Orphan Movie', year: 1999, tmdb_id: 999, imdb_id: '' }),
  vault_media: vaultMedia({
    title: 'Picked Movie',
    year: 2020,
    tmdb_id: 500,
    imdb_id: 'tt5000005',
    vault_folder_path: 'movies/Picked Movie (2020)',
  }),
})

const MANUAL_ROW = wireRow({
  path: MANUAL_PATH,
  status: 'manual',
  warning: 'filename_disagrees',
  recommended: false,
  parsed: parsed({
    title: 'Old Movie',
    year: 1998,
    tmdb_id: 777,
    variant: 'lektor',
    lang_iso2: 'en',
    imdb_id: '',
  }),
  vault_media: vaultMedia({
    title: 'Picked Movie',
    year: 2020,
    tmdb_id: 500,
    imdb_id: 'tt5000005',
    vault_folder_path: 'movies/Picked Movie (2020)',
  }),
})

const ALREADY_ROW = wireRow({
  path: ALREADY_PATH,
  status: 'already_in_vault',
  reason: 'path_exists',
  selectable: false,
  recommended: false,
  parsed: parsed({ title: 'Already', year: 2002, tmdb_id: 101 }),
  vault_media: vaultMedia({ title: 'Already', year: 2002, tmdb_id: 101 }),
  existing_track_id: 7,
})

const DUPLICATE_ROW = wireRow({
  path: DUPLICATE_PATH,
  status: 'duplicate_conflict',
  reason: 'duplicate_conflict',
  selectable: false,
  recommended: false,
  parsed: parsed({ title: 'Dupe', year: 2004, tmdb_id: 103 }),
  vault_media: vaultMedia({ title: 'Dupe', year: 2004, tmdb_id: 103 }),
})

const UNIMPORTABLE_ROW = wireRow({
  path: UNIMPORTABLE_PATH,
  status: 'unimportable',
  reason: 'naming: missing language suffix',
  selectable: false,
  recommended: false,
  parsed: null,
  vault_media: null,
})

const SCAN_ROWS = [
  MATCHED_ROW,
  ORPHAN_ROW,
  MANUAL_ROW,
  ALREADY_ROW,
  DUPLICATE_ROW,
  UNIMPORTABLE_ROW,
]

const SEARCH_ITEMS = [
  {
    media_type: 'movie',
    tmdb_id: 500,
    tvdb_id: 0,
    series_id: 0,
    title: 'Picked Movie',
    year: 2020,
    imdb_id: 'tt5000005',
  },
  {
    media_type: 'series',
    tmdb_id: 0,
    tvdb_id: 81189,
    series_id: 3,
    title: 'Picked Series',
    year: 2010,
    imdb_id: '',
  },
]

type ApiHandlers = {
  status?: () => Response | Promise<Response>
  scan?: (body: unknown) => Response | Promise<Response>
  apply?: (body: unknown) => Response | Promise<Response>
  search?: (url: string) => Response | Promise<Response>
}

function rawScanWithNumericMtime(rows: unknown[]): Response {
  const text = JSON.stringify({ vault_root: '/vault', rows }).replaceAll(
    `"mtime_ns":"${MTIME_NS}"`,
    `"mtime_ns":${MTIME_NS}`,
  )
  return new Response(text, {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  })
}

function readBody(init: RequestInit | undefined): unknown {
  return JSON.parse(String(init?.body ?? '{}'))
}

function mockImportApi(handlers: ApiHandlers = {}) {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.endsWith('/api/vault/import/status') && isMethod(init, 'GET')) {
      return handlers.status?.() ?? jsonResponse(STATUS_READY)
    }
    if (url.endsWith('/api/vault/import/scan') && isMethod(init, 'POST')) {
      return (
        handlers.scan?.(readBody(init)) ??
        jsonResponse({ vault_root: '/vault', rows: SCAN_ROWS })
      )
    }
    if (url.includes('/api/vault/import/search-titles') && isMethod(init, 'GET')) {
      return handlers.search?.(url) ?? jsonResponse({ items: SEARCH_ITEMS })
    }
    if (url.endsWith('/api/vault/import/apply') && isMethod(init, 'POST')) {
      return (
        handlers.apply?.(readBody(init)) ??
        jsonResponse({
          results: [
            {
              path: MATCHED_PATH,
              status: 'imported',
              track_id: 42,
              vault_media_id: 3,
              set_id: 5,
            },
          ],
          imported: 1,
          failed: 0,
        })
      )
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function scanIntoPreview(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: 'Scan' }))
  return screen.findByRole('table', { name: 'Vault import preview' })
}

describe('Vault Import page', () => {
  it('renders the Import media heading, Vault Import term and read-only vault root', async () => {
    mockImportApi()
    renderWithProviders(<VaultImportPage />, { route: '/vault/import' })

    expect(screen.getByRole('heading', { name: 'Import media' })).toBeInTheDocument()
    expect(screen.getAllByText(/Vault Import/).length).toBeGreaterThan(0)
    await waitFor(() =>
      expect(screen.getByTestId('vault-import-root')).toHaveTextContent('/vault'),
    )
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.getByRole('button', { name: 'Scan' })).toBeEnabled()
  })

  it('disables Scan and shows readiness reasons with links when not ready', async () => {
    mockImportApi({ status: () => jsonResponse(STATUS_NOT_READY) })
    renderWithProviders(<VaultImportPage />, { route: '/vault/import' })

    expect(await screen.findByText('Vault Import is not ready yet.')).toBeInTheDocument()
    expect(
      screen.getByText(/Configure an enabled Radarr or Sonarr connection before importing/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Settings → Connections' }),
    ).toHaveAttribute('href', '/settings?section=arr.radarr')
    expect(screen.getByRole('link', { name: 'Library Refresh' })).toHaveAttribute(
      'href',
      '/library/radarr',
    )
    expect(screen.getByTestId('vault-import-root')).toHaveTextContent('/vault')
    expect(screen.getByRole('button', { name: 'Scan' })).toBeDisabled()
  })

  it('recovers from a failed status read with Retry', async () => {
    let calls = 0
    mockImportApi({
      status: () => {
        calls += 1
        return calls === 1
          ? jsonResponse({ error: 'boom' }, 500)
          : jsonResponse(STATUS_READY)
      },
    })
    const user = userEvent.setup()
    renderWithProviders(<VaultImportPage />, { route: '/vault/import' })

    expect(
      await screen.findByText(/Could not check Vault Import readiness: boom/),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Scan' })).toBeDisabled()

    await user.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() =>
      expect(screen.getByTestId('vault-import-root')).toHaveTextContent('/vault'),
    )
    expect(screen.getByRole('button', { name: 'Scan' })).toBeEnabled()
  })

  it('scans into a preview with server statuses, defaults and selectable rules', async () => {
    const user = userEvent.setup()
    const fetchMock = mockImportApi()
    renderWithProviders(<VaultImportPage />, { route: '/vault/import' })

    const table = await scanIntoPreview(user)
    const scanCall = fetchMock.mock.calls.find(
      ([url, init]) =>
        String(url).endsWith('/api/vault/import/scan') && isMethod(init, 'POST'),
    )
    expect(JSON.parse(String(scanCall?.[1]?.body))).toEqual({ overrides: [] })

    const matched = within(table).getByTestId(`vault-import-row-${MATCHED_PATH}`)
    expect(within(matched).getByText('Matched')).toBeInTheDocument()
    expect(within(matched).getByText('Matched Movie (2001)')).toBeInTheDocument()
    expect(
      within(matched).getByRole('checkbox', { name: `Select ${MATCHED_PATH}` }),
    ).toBeChecked()

    const orphan = within(table).getByTestId(`vault-import-row-${ORPHAN_PATH}`)
    expect(within(orphan).getByText('Not in mirror')).toBeInTheDocument()
    expect(
      within(orphan).getByRole('checkbox', { name: `Select ${ORPHAN_PATH}` }),
    ).not.toBeChecked()

    const manual = within(table).getByTestId(`vault-import-row-${MANUAL_PATH}`)
    expect(within(manual).getAllByText('Manual match').length).toBeGreaterThan(0)
    expect(
      within(manual).getByText('filename disagrees — Organise will rename'),
    ).toBeInTheDocument()
    expect(
      within(manual).getByRole('checkbox', { name: `Select ${MANUAL_PATH}` }),
    ).not.toBeChecked()
    expect(within(manual).getByRole('button', { name: 'Manual match' })).toBeEnabled()

    const already = within(table).getByTestId(`vault-import-row-${ALREADY_PATH}`)
    expect(within(already).getByText('Already in vault')).toBeInTheDocument()
    expect(
      within(already).getByText('This file path is already in the vault.'),
    ).toBeInTheDocument()
    expect(within(already).getByRole('checkbox')).toBeDisabled()
    expect(within(already).getByRole('button', { name: 'Manual match' })).toBeEnabled()

    const duplicate = within(table).getByTestId(`vault-import-row-${DUPLICATE_PATH}`)
    expect(within(duplicate).getByText('Duplicate conflict')).toBeInTheDocument()
    expect(within(duplicate).getByRole('checkbox')).toBeDisabled()

    const unimportable = within(table).getByTestId(
      `vault-import-row-${UNIMPORTABLE_PATH}`,
    )
    expect(within(unimportable).getByText('Unimportable')).toBeInTheDocument()
    expect(
      within(unimportable).getByText('naming: missing language suffix'),
    ).toBeInTheDocument()
    expect(within(unimportable).queryByRole('button', { name: 'Manual match' })).toBeNull()
    expect(within(unimportable).getByRole('checkbox')).toBeDisabled()

    // Only the recommended clean match is preselected.
    expect(screen.getByText('1 selected')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Apply selected' })).toBeEnabled()
  })

  it('shows the empty scan state when no .mka files are found', async () => {
    mockImportApi({
      scan: () => jsonResponse({ vault_root: '/vault', rows: [] }),
    })
    const user = userEvent.setup()
    renderWithProviders(<VaultImportPage />, { route: '/vault/import' })

    await user.click(await screen.findByRole('button', { name: 'Scan' }))
    const empty = await screen.findByTestId('vault-import-empty')
    expect(empty).toHaveTextContent('No .mka files found')
    expect(empty).toHaveTextContent('/vault')
  })

  it('manual match searches the mirror, re-scans with the override and warns', async () => {
    const user = userEvent.setup()
    const scanBodies: unknown[] = []
    const applyBodies: unknown[] = []
    const searchUrls: string[] = []
    let overrideApplied = false
    mockImportApi({
      scan: (body) => {
        scanBodies.push(body)
        const overrides = (body as { overrides?: unknown[] }).overrides ?? []
        if (overrides.length > 0) {
          overrideApplied = true
          return jsonResponse({
            vault_root: '/vault',
            rows: [RESOLVED_ORPHAN_ROW, MANUAL_ROW],
          })
        }
        return jsonResponse({ vault_root: '/vault', rows: [ORPHAN_ROW, MATCHED_ROW] })
      },
      search: (url) => {
        searchUrls.push(url)
        return jsonResponse({ items: SEARCH_ITEMS })
      },
      apply: (body) => {
        applyBodies.push(body)
        return jsonResponse({
          results: [{ path: ORPHAN_PATH, status: 'imported', track_id: 12 }],
          imported: 1,
          failed: 0,
        })
      },
    })
    renderWithProviders(<VaultImportPage />, { route: '/vault/import' })

    await user.click(await screen.findByRole('button', { name: 'Scan' }))
    const orphanRow = await screen.findByTestId(`vault-import-row-${ORPHAN_PATH}`)
    await user.click(within(orphanRow).getByRole('button', { name: 'Manual match' }))

    const dialog = await screen.findByRole('dialog', { name: 'Manual match' })
    const mirrorTable = await within(dialog).findByRole('table', {
      name: 'Library mirror titles',
    })
    // Only the filename's media kind is offered.
    expect(within(mirrorTable).getByText('Picked Movie')).toBeInTheDocument()
    expect(within(mirrorTable).queryByText('Picked Series')).toBeNull()
    expect(
      searchUrls.some((url) =>
        url.includes('/api/vault/import/search-titles?q=Orphan%20Movie'),
      ),
    ).toBe(true)

    await user.click(within(mirrorTable).getByRole('button', { name: /Picked Movie/ }))

    await waitFor(() => expect(scanBodies).toHaveLength(2))
    expect(scanBodies[1]).toEqual({
      overrides: [{ path: ORPHAN_PATH, media_type: 'movie', tmdb_id: 500 }],
    })
    expect(overrideApplied).toBe(true)
    expect(screen.queryByRole('dialog', { name: 'Manual match' })).not.toBeInTheDocument()

    const rescanned = await screen.findByTestId(`vault-import-row-${ORPHAN_PATH}`)
    expect(within(rescanned).getAllByText('Manual match').length).toBeGreaterThan(0)
    expect(
      within(rescanned).getByText('filename disagrees — Organise will rename'),
    ).toBeInTheDocument()
    expect(within(rescanned).getByText('Picked Movie (2020)')).toBeInTheDocument()

    // The manual override rides along on apply.
    await user.click(within(rescanned).getByRole('checkbox'))
    await user.click(screen.getByRole('button', { name: 'Apply selected' }))
    await waitFor(() => expect(applyBodies).toHaveLength(1))
    expect(applyBodies[0]).toEqual({
      rows: [
        {
          path: ORPHAN_PATH,
          size: 1024,
          mtime_ns: MTIME_NUMBER,
          match: { media_type: 'movie', tmdb_id: 500 },
        },
      ],
    })
  })

  it('applies selected rows with exact stats and renders per-row results', async () => {
    const user = userEvent.setup()
    const applyBodies: unknown[] = []
    const fetchMock = mockImportApi({
      scan: () => rawScanWithNumericMtime(SCAN_ROWS),
      apply: (body) => {
        applyBodies.push(body)
        return jsonResponse({
          results: [
            {
              path: MATCHED_PATH,
              status: 'imported',
              track_id: 42,
              vault_media_id: 3,
              set_id: 5,
            },
            {
              path: ORPHAN_PATH,
              status: 'failed',
              code: 'changed_since_preview',
              message: 'The file changed since the preview',
            },
          ],
          imported: 1,
          failed: 1,
        })
      },
    })
    const view = renderWithProviders(<VaultImportPage />, { route: '/vault/import' })
    view.client.setQueryData(queryKeys.vaultSets, { sets: [], legacy: [] })

    const table = await scanIntoPreview(user)
    // Default selection is the recommended row; also select the orphan.
    await user.click(
      within(table).getByRole('checkbox', { name: `Select ${ORPHAN_PATH}` }),
    )
    expect(screen.getByText('2 selected')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Apply selected' }))

    await waitFor(() => expect(applyBodies).toHaveLength(1))
    const applyCall = fetchMock.mock.calls.find(
      ([url, init]) =>
        String(url).endsWith('/api/vault/import/apply') && isMethod(init, 'POST'),
    )
    const rawBody = String(applyCall?.[1]?.body)
    expect(rawBody).toContain(`"mtime_ns":${MTIME_NS}`)
    expect(rawBody).not.toContain('"mtime_ns":"')
    expect(applyBodies[0]).toEqual({
      rows: [
        { path: MATCHED_PATH, size: 1024, mtime_ns: MTIME_NUMBER, match: null },
        { path: ORPHAN_PATH, size: 1024, mtime_ns: MTIME_NUMBER, match: null },
      ],
    })

    const matched = screen.getByTestId(`vault-import-row-${MATCHED_PATH}`)
    expect(within(matched).getByText('Imported')).toBeInTheDocument()
    expect(within(matched).getByText('Track #42')).toBeInTheDocument()
    const orphan = screen.getByTestId(`vault-import-row-${ORPHAN_PATH}`)
    expect(within(orphan).getByText('Failed')).toBeInTheDocument()
    expect(within(orphan).getByText('The file changed since the preview')).toBeInTheDocument()
    expect(
      screen.getByText('Imported 1 of 2 selected files; 1 failed.'),
    ).toBeInTheDocument()

    // Selection is cleared after apply and the vault queries go stale.
    expect(screen.getByText('0 selected')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Apply selected' })).toBeDisabled()
    await waitFor(() =>
      expect(view.client.getQueryState(queryKeys.vaultSets)?.isInvalidated).toBe(true),
    )
  })

  it('shows a 409 scan refusal with its message and link', async () => {
    mockImportApi({
      scan: () =>
        jsonResponse(
          {
            code: 'library_not_synced',
            error: 'Sync the library from Radarr or Sonarr so titles can be matched',
            link: 'library-refresh',
          },
          409,
        ),
    })
    const user = userEvent.setup()
    renderWithProviders(<VaultImportPage />, { route: '/vault/import' })

    await user.click(await screen.findByRole('button', { name: 'Scan' }))
    expect(
      await screen.findByText(
        'Sync the library from Radarr or Sonarr so titles can be matched',
      ),
    ).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Library Refresh' })).toHaveAttribute(
      'href',
      '/library/radarr',
    )
    expect(screen.queryByRole('table', { name: 'Vault import preview' })).toBeNull()
  })

  it('shows an apply 409 refusal without inventing row results', async () => {
    mockImportApi({
      apply: () =>
        jsonResponse(
          {
            code: 'arr_not_configured',
            error: 'Configure an enabled Radarr or Sonarr connection before importing into the vault',
            link: 'settings-connections',
          },
          409,
        ),
    })
    const user = userEvent.setup()
    renderWithProviders(<VaultImportPage />, { route: '/vault/import' })

    const table = await scanIntoPreview(user)
    await user.click(screen.getByRole('button', { name: 'Apply selected' }))

    expect(
      await screen.findByText(
        'Configure an enabled Radarr or Sonarr connection before importing into the vault',
      ),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Settings → Connections' }),
    ).toHaveAttribute('href', '/settings?section=arr.radarr')
    const matched = within(table).getByTestId(`vault-import-row-${MATCHED_PATH}`)
    expect(within(matched).queryByText('Imported')).toBeNull()
    expect(within(matched).queryByText('Failed')).toBeNull()
  })
})
