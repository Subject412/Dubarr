import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { SettingsPage } from '../pages/Settings'
import { isMethod, jsonResponse, renderWithProviders } from '../test/helpers'

function mockSettings(
  settings: Record<string, unknown>,
  restartRequired: string[] = [],
): ReturnType<typeof vi.fn> {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.includes('/api/settings') && isMethod(init, 'GET')) {
      return jsonResponse({ settings, restart_required: restartRequired })
    }
    if (url.includes('/api/settings') && isMethod(init, 'PUT')) {
      const body = JSON.parse(String(init?.body)) as { settings: Record<string, unknown> }
      const saved = { ...settings, ...body.settings }
      const before = settings['storage.paths'] as { watch_dir?: string } | undefined
      const nextPaths = body.settings['storage.paths'] as { watch_dir?: string } | undefined
      const pending =
        nextPaths && nextPaths.watch_dir !== before?.watch_dir
          ? ['storage.paths.watch_dir']
          : restartRequired
      return jsonResponse({ settings: saved, restart_required: pending })
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

// U11: the three source markers are fixed in the backend, so the card that let
// an operator edit them is gone. A legacy appliance can still serve the row; it
// must not resurrect a control nothing reads any more.
describe('source markers are fixed (U11)', () => {
  it('renders no source-pattern card or control, even when a legacy row is served', async () => {
    mockSettings({ 'imports.options': { source_patterns: ['PL.DUB'] } })
    renderWithProviders(<SettingsPage />, { route: '/settings' })

    expect(await screen.findByRole('heading', { name: 'Storage paths' })).toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: 'Source patterns' })).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Add source pattern')).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Save Source patterns')).not.toBeInTheDocument()
    expect(document.getElementById('settings-imports-options')).toBeNull()
  })
})

describe('watch scanner restart notice', () => {
  it('warns after a storage.paths save that changes watch_dir', async () => {
    const user = userEvent.setup()
    mockSettings({
      'storage.paths': {
        watch_dir: '/watch',
        vault_dir: '/vault',
        work_dir: '/work',
      },
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })

    expect(await screen.findByRole('heading', { name: 'Storage paths' })).toBeInTheDocument()
    expect(screen.queryByText(/Restart required/)).not.toBeInTheDocument()

    const watch = screen.getByLabelText('Watch folder')
    await user.clear(watch)
    await user.type(watch, '/new/watch')
    await user.click(screen.getByLabelText('Save Storage paths'))

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('heading', { name: 'Restart required' })).toBeInTheDocument()
    expect(within(dialog).getByText('Watch folder')).toBeInTheDocument()
  })

  it('does not warn when the backend reports no pending keys after a save', async () => {
    const user = userEvent.setup()
    mockSettings({
      'storage.paths': {
        watch_dir: '/watch',
        vault_dir: '/vault',
        work_dir: '/work',
      },
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })

    expect(await screen.findByRole('heading', { name: 'Storage paths' })).toBeInTheDocument()
    const vault = screen.getByLabelText('Audio Vault')
    await user.clear(vault)
    await user.type(vault, '/new/vault')
    await user.click(screen.getByLabelText('Save Storage paths'))

    await waitFor(() => {
      expect(screen.getByText('saved')).toBeInTheDocument()
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.queryByText(/Restart required/)).not.toBeInTheDocument()
  })

  it('applies the scan interval without a restart notice', async () => {
    const user = userEvent.setup()
    mockSettings({
      'watch.options': { scan_interval_sec: 10, stability_check_interval_sec: 4 },
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })

    expect(await screen.findByRole('heading', { name: 'Watch options' })).toBeInTheDocument()
    const interval = screen.getByLabelText('Scan interval (s)')
    await user.clear(interval)
    await user.type(interval, '30')
    await user.click(screen.getByLabelText('Save Watch options'))

    await waitFor(() => {
      expect(screen.getByText('saved')).toBeInTheDocument()
    })
    // The scanner re-reads the interval every loop, so no restart is needed.
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.queryByText(/Restart required/)).not.toBeInTheDocument()
  })

  it('applies a target.tag_filter edit without a restart notice', async () => {
    const user = userEvent.setup()
    mockSettings({
      'target.tag_filter': {
        required_filename_tags: ['[ArcA310]'],
        tag_match_mode: 'ANY',
        tag_case_sensitive: false,
        excluded_filename_tags: [],
        enforce_tag_filter: true,
      },
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })

    expect(await screen.findByRole('heading', { name: 'Target selection' })).toBeInTheDocument()
    await user.click(screen.getByRole('switch', { name: 'Case sensitive' }))
    await user.click(screen.getByLabelText('Save Target selection'))

    await waitFor(() => {
      expect(screen.getByText('saved')).toBeInTheDocument()
    })
    // The gate re-reads target.tag_filter per classification, so no restart.
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.queryByText(/Restart required/)).not.toBeInTheDocument()
  })
})
