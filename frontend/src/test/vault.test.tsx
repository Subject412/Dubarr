import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Route, Routes } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { VaultPage } from '../pages/Vault'
import { isMethod, jsonResponse, renderWithProviders } from '../test/helpers'

const items = [
  {
    id: 7,
    title: 'Shrek',
    media_type: 'movie',
    season_number: null,
    episode_number: null,
    filename: 'Shrek.2001.pl.mka',
    file_size: 20 * 1024 * 1024,
    missing: false,
    sha256: '0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef',
    language: 'pl',
    language_iso3: 'pol',
    variant: 'dubbing',
    codec: 'eac3',
    channels: '5.1',
    channel_count: 6,
    source_release_name: 'Shrek.2001.PL.DUB.mkv',
    created_at: '2026-11-22 10:00:00',
    folder: '',
    path: 'Shrek.2001.pl.mka',
    expected_path: '',
    location_state: 'in_place' as const,
    path_shape: 'relative' as const,
  },
  {
    id: 8,
    title: 'Minions and Monsters',
    media_type: 'series',
    season_number: 1,
    episode_number: 2,
    filename: 'Minions.S01E02.pl.mka',
    file_size: 1024,
    missing: false,
    sha256: 'fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210',
    language: 'pl',
    variant: 'dubbing',
    codec: 'ac3',
    channels: '2.0',
    channel_count: 2,
    source_release_name: 'Minions.S01E02.PL.DUB.mkv',
    created_at: '2026-11-22 11:00:00',
    folder: '',
    path: 'Minions.S01E02.pl.mka',
    expected_path: '',
    location_state: 'in_place' as const,
    path_shape: 'relative' as const,
  },
]

function vaultFetch(
  itemsBody: unknown = { items },
  importStatus: unknown = { ready: true, vault_root: '/vault', reasons: [] },
) {
  return vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.endsWith('/api/vault/import/status') && isMethod(init, 'GET')) {
      return jsonResponse(importStatus)
    }
    if (url.endsWith('/api/vault') && isMethod(init, 'GET')) {
      return jsonResponse(itemsBody)
    }
    if (url.includes('/api/vault/organise/runs') && isMethod(init, 'GET')) {
      return jsonResponse({ items: [] })
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
}

/** Both fixtures live at the vault root, so one header opens the whole table. */
async function openRootGroup() {
  const user = userEvent.setup()
  const group = await screen.findByTestId('vault-group-root')
  await user.click(within(group).getByRole('button'))
  return group
}

describe('vault page', () => {
  it('renders archived tracks read-only with metadata', async () => {
    vi.stubGlobal('fetch', vaultFetch())
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const group = await openRootGroup()
    const first = within(group).getByTestId('vault-item-8')
    expect(within(first).getByText('Minions.S01E02.pl.mka')).toBeInTheDocument()
    expect(within(first).getByText('S01E02')).toBeInTheDocument()
    expect(within(first).getByText('ac3')).toBeInTheDocument()
    expect(within(first).getByText('2.0')).toBeInTheDocument()
    expect(within(first).getByText('1.0 KiB')).toBeInTheDocument()
    expect(within(first).getByText('pl')).toBeInTheDocument()

    const movie = within(group).getByTestId('vault-item-7')
    expect(within(movie).getByText('Shrek')).toBeInTheDocument()
    expect(within(movie).getByText('5.1')).toBeInTheDocument()
    // The digest still travels in the API model, but the page never shows it.
    expect(within(movie).queryByText(/0123456789abcdef/)).toBeNull()

    // Read-only: no delete/remove controls anywhere on the page.
    expect(screen.queryByRole('button', { name: /delete|remove/i })).toBeNull()
  })

  it('renders an em dash for an unknown file size', async () => {
    vi.stubGlobal(
      'fetch',
      vaultFetch({
        items: [{ ...items[0], file_size: null }, items[1]],
      }),
    )
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const group = await openRootGroup()
    const unknown = within(group).getByTestId('vault-item-7')
    expect(within(unknown).getByText('—')).toBeInTheDocument()

    // A known size keeps its existing rendering.
    const known = within(group).getByTestId('vault-item-8')
    expect(within(known).getByText('1.0 KiB')).toBeInTheDocument()
  })

  it('marks a reference track as reference only', async () => {
    vi.stubGlobal(
      'fetch',
      vaultFetch({
        items: [
          { ...items[0], track_role: 'reference' },
          { ...items[1], track_role: 'archival' },
        ],
      }),
    )
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const group = await openRootGroup()
    const reference = within(group).getByTestId('vault-item-7')
    const badge = within(reference).getByTitle(
      'Kept only as a timing reference; it is never a mux source.',
    )
    expect(badge).toHaveTextContent('Reference only')
    // The archival row carries no reference badge.
    expect(within(within(group).getByTestId('vault-item-8')).queryByText('Reference only')).toBeNull()
  })

  it('marks a missing file on its row and in the summary', async () => {
    vi.stubGlobal(
      'fetch',
      vaultFetch({
        items: [{ ...items[0], missing: true, file_size: null }, items[1]],
        missing: 1,
      }),
    )
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const group = await openRootGroup()
    const lost = within(group).getByTestId('vault-item-7')
    expect(
      within(lost).getByTitle('The archived file is missing from disk.'),
    ).toHaveTextContent('File missing')
    // A present row carries no missing badge.
    expect(within(within(group).getByTestId('vault-item-8')).queryByText('File missing')).toBeNull()

    const summary = screen.getByTestId('vault-location-summary')
    expect(summary).toHaveTextContent('1 track is missing from disk and cannot be muxed.')
  })

  it('shows a count badge', async () => {
    vi.stubGlobal('fetch', vaultFetch())
    renderWithProviders(<VaultPage />, { route: '/vault' })
    // The page badge and the group header both say "2 tracks".
    expect(await screen.findAllByText('2 tracks')).toHaveLength(2)
    const nav = await screen.findByRole('navigation', { name: 'Breadcrumb' })
    expect(within(nav).getByText('Media')).toBeInTheDocument()
    expect(within(nav).getByText('Library')).toBeInTheDocument()
  })

  it('explains how the vault fills when empty', async () => {
    vi.stubGlobal('fetch', vaultFetch({ items: [] }))
    renderWithProviders(<VaultPage />, { route: '/vault' })

    expect(await screen.findByText('Vault is empty')).toBeInTheDocument()
    expect(screen.getByText(/fills as approvals complete/i)).toBeInTheDocument()
    expect(screen.getByText('0 tracks')).toBeInTheDocument()
  })

  it('offers Import media in the toolbar and empty state, linking to /vault/import', async () => {
    vi.stubGlobal('fetch', vaultFetch({ items: [] }))
    const user = userEvent.setup()
    renderWithProviders(
      <Routes>
        <Route path="/vault" element={<VaultPage />} />
        <Route path="/vault/import" element={<div>import-page</div>} />
      </Routes>,
      { route: '/vault' },
    )

    const empty = await screen.findByTestId('vault-empty')
    const emptyAction = within(empty).getByRole('button', { name: 'Import media' })
    expect(emptyAction).toBeEnabled()
    const toolbar = screen.getByTestId('vault-import-toolbar-action')
    expect(within(toolbar).getByRole('button', { name: 'Import media' })).toBeEnabled()

    await user.click(emptyAction)
    expect(await screen.findByText('import-page')).toBeInTheDocument()
  })

  it('disables Import media with the server reason and links when not ready', async () => {
    vi.stubGlobal(
      'fetch',
      vaultFetch(
        { items: [] },
        {
          ready: false,
          vault_root: '/vault',
          reasons: [
            {
              code: 'arr_not_configured',
              message: 'Configure an enabled Radarr or Sonarr connection',
              link: 'settings-connections',
            },
            {
              code: 'library_not_synced',
              message: 'Sync the library from Radarr or Sonarr',
              link: 'library-refresh',
            },
          ],
        },
      ),
    )
    renderWithProviders(<VaultPage />, { route: '/vault' })

    const notice = await screen.findByTestId('vault-import-unavailable')
    expect(
      within(notice).getByText(/Configure an enabled Radarr or Sonarr connection/),
    ).toBeInTheDocument()
    expect(
      within(notice).getByRole('link', { name: 'Settings → Connections' }),
    ).toHaveAttribute('href', '/settings?section=arr.radarr')
    expect(within(notice).getByRole('link', { name: 'Library Refresh' })).toHaveAttribute(
      'href',
      '/library/radarr',
    )

    const empty = await screen.findByTestId('vault-empty')
    expect(within(empty).getByRole('button', { name: 'Import media' })).toBeDisabled()
    const toolbar = screen.getByTestId('vault-import-toolbar-action')
    expect(within(toolbar).getByRole('button', { name: 'Import media' })).toBeDisabled()
  })
})
