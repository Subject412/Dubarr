import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import App from '../App'
import {
  emptyDashboardResponse,
  healthResponse,
  jsonResponse,
  libraryHealthResponse,
  renderWithProviders,
  watchFilesResponse,
} from '../test/helpers'

function mockStatus(
  status: { initialized: boolean; authenticated: boolean },
  { isAdmin = true }: { isAdmin?: boolean } = {},
): void {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/api/auth/status')) {
        return jsonResponse({ ...status, keyring_available: true })
      }
      if (url.includes('/api/auth/me')) {
        return jsonResponse({ id: 1, username: 'admin', is_admin: isAdmin })
      }
      if (url.includes('/api/dashboard')) return jsonResponse(emptyDashboardResponse())
      if (url.includes('/api/library/health')) return jsonResponse(libraryHealthResponse())
      if (url.includes('/api/health')) return jsonResponse(healthResponse())
      if (url.includes('/api/watch/files')) return jsonResponse(watchFilesResponse())
      if (url.includes('/api/sync/queue')) return jsonResponse({ items: [] })
      return jsonResponse({ error: 'not found' }, 404)
    }),
  )
}

describe('auth gate routing', () => {
  it('sends an uninitialised appliance to /setup', async () => {
    mockStatus({ initialized: false, authenticated: false })
    renderWithProviders(<App />, { route: '/library' })

    expect(await screen.findByRole('heading', { name: /first-run setup/i })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: /administrator account/i })).toBeInTheDocument()
  })

  it('sends an unauthenticated visitor to /login', async () => {
    mockStatus({ initialized: true, authenticated: false })
    renderWithProviders(<App />, { route: '/library' })

    expect(await screen.findByRole('heading', { name: /sign in/i })).toBeInTheDocument()
  })

  it('renders the shell and library page when authenticated', async () => {
    mockStatus({ initialized: true, authenticated: true })
    renderWithProviders(<App />, { route: '/library' })

    expect(await screen.findByRole('heading', { name: 'Radarr' })).toBeInTheDocument()
    expect(
      screen.getByText('Movies from Radarr, one tab per root folder. Dubarr mirrors this library read-only.'),
    ).toBeInTheDocument()
    expect(screen.getAllByRole('link', { name: /Settings/i }).length).toBeGreaterThan(0)
  })

  it('sends a non-admin from an admin-only route to the Dashboard', async () => {
    mockStatus({ initialized: true, authenticated: true }, { isAdmin: false })
    renderWithProviders(<App />, { route: '/tokens' })

    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
  })

  it('lands / and unknown paths on the Dashboard when authenticated', async () => {
    mockStatus({ initialized: true, authenticated: true })
    const root = renderWithProviders(<App />, { route: '/' })
    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
    root.unmount()

    renderWithProviders(<App />, { route: '/no-such-page' })
    expect(await screen.findByRole('heading', { name: 'Dashboard' })).toBeInTheDocument()
  })
})
