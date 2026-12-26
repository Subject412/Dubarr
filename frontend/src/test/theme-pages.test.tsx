import { Route, Routes } from 'react-router-dom'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import App from '../App'
import { DashboardPage } from '../pages/Dashboard'
import { HistoryPage } from '../pages/History'
import { LibraryImportPage } from '../pages/LibraryImport'
import { LoginPage } from '../pages/Login'
import { LogsPage } from '../pages/Logs'
import { MuxQueuePage } from '../pages/MuxQueue'
import { SetupPage } from '../pages/Setup'
import { SyncPage } from '../pages/Sync'
import { SystemPage } from '../pages/System'
import { TokensPage } from '../pages/Tokens'
import { VaultPage } from '../pages/Vault'
import { VaultImportPage } from '../pages/VaultImport'
import { RadarrPage } from '../pages/library/Radarr'
import { RadarrDetailPage } from '../pages/library/RadarrDetail'
import { SonarrPage } from '../pages/library/Sonarr'
import { SonarrDetailPage } from '../pages/library/SonarrDetail'
import {
  emptyDashboardResponse,
  healthResponse,
  isMethod,
  jsonResponse,
  libraryHealthResponse,
  libraryRootsResponse,
  renderWithProviders,
  watchFilesResponse,
} from './helpers'

const branchMovie = {
  id: 1,
  title: 'Arrival',
  year: 2016,
  monitored: true,
  available: true,
  target_file_path: '/media/movies/Arrival (2016)/Arrival.2016.mkv',
  root_folder_path: '/media/movies',
  eligibility: 'eligible',
  updated_at: '2026-11-25 09:30:00',
}

const branchSeries = {
  id: 1,
  title: 'The Office',
  year: 2005,
  season_count: 2,
  episode_count: 32,
  episode_file_count: 30,
  monitored_episode_count: 32,
  unmonitored_episode_count: 0,
  eligible_count: 30,
  eligibility: 'partial',
  root_folder_path: '/media/tv',
  updated_at: '2026-11-25 09:00:00',
}

/** A representative authenticated-page API: common reads succeed, the rest 404. */
function mockPageApi() {
  const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url.includes('/api/dashboard')) return jsonResponse(emptyDashboardResponse())
    if (url.includes('/api/library/health')) return jsonResponse(libraryHealthResponse())
    if (url.includes('/api/library/roots')) return jsonResponse(libraryRootsResponse())
    if (url.includes('/api/health')) return jsonResponse(healthResponse())
    if (url.includes('/api/watch/files')) return jsonResponse(watchFilesResponse())
    if (url.includes('/api/sync/queue')) return jsonResponse({ items: [] })
    if (url.includes('/api/sync/jobs')) return jsonResponse({ items: [] })
    if (url.includes('/api/settings')) return jsonResponse({ settings: {} })
    if (url.includes('/api/auth/tokens')) return jsonResponse({ tokens: [] })
    if (url.includes('/api/logs')) return jsonResponse({ entries: [] })
    if (url.includes('/api/languages')) return jsonResponse({ languages: [] })
    if (url.endsWith('/api/vault/import/status')) {
      return jsonResponse({ ready: true, vault_root: '/vault', reasons: [] })
    }
    return jsonResponse({ error: 'not found' }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('auth page hooks', () => {
  it('wraps Login with app-ground, auth-brand and auth-card, keeping logo attributes and sign-in', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url.includes('/api/auth/status')) {
        return jsonResponse({ initialized: true, authenticated: false, keyring_available: true })
      }
      if (url.includes('/api/auth/login') && isMethod(init, 'POST')) {
        return jsonResponse({ id: 1, username: 'admin', is_admin: true })
      }
      return jsonResponse({ error: 'unexpected' }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)

    const { container } = renderWithProviders(
      <Routes>
        <Route path="/login" element={<LoginPage />} />
        <Route path="/dashboard" element={<div>dashboard-landing</div>} />
      </Routes>,
      { route: '/login' },
    )

    const root = container.firstElementChild as HTMLElement
    expect(root).toHaveClass('app-ground')
    expect(root).not.toHaveClass('bg-ink-950')

    const brand = container.querySelector('.auth-brand')
    expect(brand).not.toBeNull()
    const marks = brand?.querySelectorAll('svg[data-brand-mark]')
    expect(marks).toHaveLength(1)
    const logo = marks?.[0]
    expect(logo).toHaveAttribute('viewBox', '0 0 1024 1024')
    expect(logo).toHaveAttribute('aria-hidden', 'true')
    expect(logo).toHaveAttribute('focusable', 'false')
    expect(logo).not.toHaveAttribute('role')
    expect(logo?.querySelector('title')).toBeNull()
    expect(logo).toHaveClass('h-12', 'w-12', 'shrink-0')
    expect(brand?.querySelector('img')).toBeNull()
    expect(container.querySelector('img[src="/icon-512.png"]')).toBeNull()

    expect(container.querySelector('.auth-stage')).not.toBeNull()
    const form = container.querySelector('form')
    expect(form).not.toBeNull()
    expect(form).toHaveClass('auth-card')

    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Username'), 'admin')
    await user.type(screen.getByLabelText('Password'), 'longenough')
    await user.click(screen.getByRole('button', { name: 'Login' }))

    expect(await screen.findByText('dashboard-landing')).toBeInTheDocument()
    const loginCall = fetchMock.mock.calls.find(
      ([input, init]) =>
        String(input).includes('/api/auth/login') && isMethod(init, 'POST'),
    )
    expect(loginCall).toBeDefined()
  })

  it('wraps Setup with app-ground, auth-brand and auth-card without changing the wizard', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input)
        if (url.includes('/api/auth/status')) {
          return jsonResponse({ initialized: false, authenticated: false, keyring_available: true })
        }
        return jsonResponse({ error: 'unexpected' }, 404)
      }),
    )

    const { container } = renderWithProviders(<SetupPage />, { route: '/setup' })

    expect(
      await screen.findByRole('heading', { name: /Dubarr first-run setup/i }),
    ).toBeInTheDocument()
    const root = container.firstElementChild as HTMLElement
    expect(root).toHaveClass('app-ground')
    expect(root).not.toHaveClass('bg-ink-950')

    const brand = container.querySelector('header.auth-brand')
    expect(brand).not.toBeNull()
    const marks = brand?.querySelectorAll('svg[data-brand-mark]')
    expect(marks).toHaveLength(1)
    const logo = marks?.[0]
    expect(logo).toHaveAttribute('viewBox', '0 0 1024 1024')
    expect(logo).toHaveAttribute('aria-hidden', 'true')
    expect(logo).toHaveAttribute('focusable', 'false')
    expect(logo).not.toHaveAttribute('role')
    expect(logo?.querySelector('title')).toBeNull()
    expect(logo).toHaveClass('h-12', 'w-12', 'shrink-0')
    expect(brand?.querySelector('img')).toBeNull()
    expect(container.querySelector('img[src="/icon-512.png"]')).toBeNull()
    expect(container.querySelector('.auth-card')).not.toBeNull()

    expect(screen.getByRole('heading', { name: 'Administrator account' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /create administrator/i })).toBeInTheDocument()
    expect(screen.queryByRole('radio')).toBeNull()
  })

  it('gives AuthGate loading a transparent app-ground wrapper', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => {})),
    )

    renderWithProviders(<App />, { route: '/dashboard' })

    const loading = await screen.findByText('Loading Dubarr…')
    const wrapper = loading.closest('.app-ground')
    expect(wrapper).not.toBeNull()
    expect(wrapper).not.toHaveClass('bg-ink-950')
  })

  it('gives AuthGate errors app-ground and an auth-card block', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        if (String(input).includes('/api/auth/status')) {
          return jsonResponse({ error: 'offline' }, 500)
        }
        return jsonResponse({ error: 'unexpected' }, 404)
      }),
    )

    renderWithProviders(<App />, { route: '/dashboard' })

    const alert = await screen.findByText(/Could not reach Dubarr: offline/i)
    const wrapper = alert.closest('.app-ground')
    expect(wrapper).not.toBeNull()
    expect(wrapper).not.toHaveClass('bg-ink-950')
    expect(wrapper?.querySelector('.auth-card')).not.toBeNull()
  })
})

const authenticatedPages = [
  { name: 'Dashboard', route: '/dashboard', element: <DashboardPage /> },
  { name: 'Sync', route: '/sync', element: <SyncPage /> },
  { name: 'Library Import', route: '/library-import', element: <LibraryImportPage /> },
  { name: 'Mux Queue', route: '/mux', element: <MuxQueuePage /> },
  { name: 'Vault', route: '/vault', element: <VaultPage /> },
  { name: 'Vault Import', route: '/vault/import', element: <VaultImportPage /> },
  { name: 'System', route: '/system', element: <SystemPage /> },
  { name: 'History', route: '/history', element: <HistoryPage /> },
  { name: 'Logs', route: '/logs', element: <LogsPage /> },
  { name: 'Tokens', route: '/tokens', element: <TokensPage /> },
  { name: 'Radarr', route: '/library/radarr', element: <RadarrPage /> },
  { name: 'Sonarr', route: '/library/sonarr', element: <SonarrPage /> },
  {
    name: 'Radarr detail',
    route: '/library/radarr/1',
    element: (
      <Routes>
        <Route path="/library/radarr/:id" element={<RadarrDetailPage />} />
      </Routes>
    ),
  },
  {
    name: 'Sonarr detail',
    route: '/library/sonarr/1',
    element: (
      <Routes>
        <Route path="/library/sonarr/:id" element={<SonarrDetailPage />} />
      </Routes>
    ),
  },
]

describe('authenticated page hooks', () => {
  it.each(authenticatedPages)('$name root carries theme-page', ({ element, route }) => {
    mockPageApi()
    const { container } = renderWithProviders(element, { route })

    expect(container.firstElementChild).toHaveClass('theme-page')
  })
})

describe('library page branch hooks', () => {
  const libraryLists = [
    {
      name: 'Radarr',
      element: <RadarrPage />,
      route: '/library/radarr',
      detailPath: '/api/library/movies/1',
      detail: branchMovie,
      detailHeading: 'Arrival',
      errorText: 'Could not read the Radarr root folders: offline',
      detailErrorText: 'Could not load this movie: offline',
    },
    {
      name: 'Sonarr',
      element: <SonarrPage />,
      route: '/library/sonarr',
      detailPath: '/api/library/series/1',
      detail: branchSeries,
      detailHeading: 'The Office',
      errorText: 'Could not read the Sonarr root folders: offline',
      detailErrorText: 'Could not load this series: offline',
    },
  ]

  it.each(libraryLists)(
    '$name success branch keeps theme-page',
    async ({ element, route }) => {
      vi.stubGlobal(
        'fetch',
        vi.fn(async (input: RequestInfo | URL) => {
          const url = String(input)
          if (url.includes('/api/library/roots')) {
            return jsonResponse(libraryRootsResponse({ radarr: {}, sonarr: {} }))
          }
          if (url.includes('/api/library/health')) return jsonResponse(libraryHealthResponse())
          if (url.includes('/api/library/movies')) return jsonResponse({ items: [] })
          if (url.includes('/api/library/series')) return jsonResponse({ items: [] })
          if (url.includes('/api/watch/files')) return jsonResponse(watchFilesResponse())
          return jsonResponse({ error: 'not found' }, 404)
        }),
      )

      const { container } = renderWithProviders(element, { route })

      expect(await screen.findByRole('tablist', { name: 'Root folders' })).toBeInTheDocument()
      expect(container.firstElementChild).toHaveClass('theme-page')
    },
  )

  it.each(libraryLists)(
    '$name error branch keeps theme-page',
    async ({ element, route, errorText }) => {
      vi.stubGlobal(
        'fetch',
        vi.fn(async (input: RequestInfo | URL) => {
          const url = String(input)
          if (url.includes('/api/library/roots')) return jsonResponse({ error: 'offline' }, 500)
          if (url.includes('/api/library/health')) return jsonResponse(libraryHealthResponse())
          if (url.includes('/api/watch/files')) return jsonResponse(watchFilesResponse())
          return jsonResponse({ error: 'not found' }, 404)
        }),
      )

      const { container } = renderWithProviders(element, { route })

      expect(await screen.findByText(errorText)).toBeInTheDocument()
      expect(container.firstElementChild).toHaveClass('theme-page')
    },
  )

  it.each(libraryLists)(
    '$name detail success branch keeps theme-page',
    async ({ route, detailPath, detail, detailHeading }) => {
      vi.stubGlobal(
        'fetch',
        vi.fn(async (input: RequestInfo | URL) => {
          const url = String(input)
          if (url.includes(detailPath)) return jsonResponse(detail)
          if (url.includes('/api/history/')) return jsonResponse({ items: [] })
          return jsonResponse({ error: 'not found' }, 404)
        }),
      )

      const detailElement =
        route === '/library/radarr' ? (
          <Routes>
            <Route path="/library/radarr/:id" element={<RadarrDetailPage />} />
          </Routes>
        ) : (
          <Routes>
            <Route path="/library/sonarr/:id" element={<SonarrDetailPage />} />
          </Routes>
        )
      const { container } = renderWithProviders(detailElement, {
        route: `${route}/1`,
      })

      expect(await screen.findByRole('heading', { name: detailHeading })).toBeInTheDocument()
      expect(container.firstElementChild).toHaveClass('theme-page')
    },
  )

  it.each(libraryLists)(
    '$name detail error branch keeps theme-page',
    async ({ route, detailPath, detailErrorText }) => {
      vi.stubGlobal(
        'fetch',
        vi.fn(async (input: RequestInfo | URL) => {
          const url = String(input)
          if (url.includes(detailPath)) return jsonResponse({ error: 'offline' }, 500)
          return jsonResponse({ error: 'not found' }, 404)
        }),
      )

      const detailElement =
        route === '/library/radarr' ? (
          <Routes>
            <Route path="/library/radarr/:id" element={<RadarrDetailPage />} />
          </Routes>
        ) : (
          <Routes>
            <Route path="/library/sonarr/:id" element={<SonarrDetailPage />} />
          </Routes>
        )
      const { container } = renderWithProviders(detailElement, {
        route: `${route}/1`,
      })

      expect(await screen.findByText(detailErrorText)).toBeInTheDocument()
      expect(container.firstElementChild).toHaveClass('theme-page')
    },
  )
})
