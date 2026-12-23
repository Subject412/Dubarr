import { act, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useLocation } from 'react-router-dom'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import App from '../App'
import { NAV_COLLAPSED_STORAGE_KEY } from '../lib/nav-preference'
import { DESKTOP_NAV_QUERY } from '../lib/use-media-query'
import { jsonResponse, libraryRootsResponse, renderWithProviders } from '../test/helpers'

/** #465: the column preference is per-session and the drawer locks body scroll. */
beforeEach(() => {
  sessionStorage.clear()
  document.body.style.overflow = ''
})

/** Controllable media query so a test can cross the `md` boundary mid-flight. */
function stubMedia(initialDesktop: boolean) {
  let listeners: Array<{ query: string; listener: (event: { matches: boolean }) => void }> = []
  let desktop = initialDesktop
  const matchesFor = (query: string) => (query === DESKTOP_NAV_QUERY ? desktop : false)
  vi.stubGlobal(
    'matchMedia',
    vi.fn((query: string) => ({
      get matches() {
        return matchesFor(query)
      },
      media: query,
      onchange: null,
      dispatchEvent: () => false,
      addEventListener: (_: string, listener: (event: { matches: boolean }) => void) => {
        listeners.push({ query, listener })
      },
      removeEventListener: (_: string, listener: (event: { matches: boolean }) => void) => {
        listeners = listeners.filter((candidate) => candidate.listener !== listener)
      },
      addListener: () => {},
      removeListener: () => {},
    })),
  )
  return {
    setDesktop(next: boolean) {
      desktop = next
      listeners.forEach(({ query, listener }) => listener({ matches: matchesFor(query) }))
    },
  }
}

/** Proves a nav link actually routed, without asserting page content. */
function LocationProbe() {
  const location = useLocation()
  return <div data-testid="location">{location.pathname}</div>
}

function mockAuthenticatedAdmin(): void {
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/api/auth/status')) {
        return jsonResponse({ initialized: true, authenticated: true, keyring_available: true })
      }
      if (url.includes('/api/auth/me')) {
        return jsonResponse({ id: 1, username: 'admin', is_admin: true })
      }
      if (url.includes('/api/library/roots')) {
        return jsonResponse(libraryRootsResponse({ radarr: {} }))
      }
      return jsonResponse({ error: 'not found' }, 404)
    }),
  )
}

describe('AppShell navigation', () => {
  it('shows the admin-only Logs tab', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    // Wait for /api/auth/me: admin-only items appear only once it resolves.
    await screen.findByText('Administrator')
    const links = await screen.findAllByRole('link', { name: /Logs/ })
    expect(links.some((link) => link.getAttribute('href') === '/logs')).toBe(true)
  })

  it('orders the grouped primary routes with MEDIA and ACTIVITY labels', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    const aside = screen.getByRole('complementary')
    const hrefs = within(aside)
      .getAllByRole('link')
      .map((link) => link.getAttribute('href'))
    expect(hrefs).toEqual([
      '/dashboard',
      '/vault',
      '/library-import',
      '/library/radarr',
      '/library/sonarr',
      '/sync',
      '/mux',
      '/history',
      '/settings',
      '/system',
      '/logs',
      '/tokens',
    ])
    // Group labels are muted paragraphs, never links or headings.
    for (const label of ['MEDIA', 'ACTIVITY']) {
      const node = within(aside).getByText(label)
      expect(node.tagName).toBe('P')
      expect(node.closest('a')).toBeNull()
      expect(within(aside).queryByRole('heading', { name: label })).toBeNull()
    }
    expect(within(aside).queryByRole('link', { name: 'MEDIA' })).toBeNull()
    expect(within(aside).queryByRole('link', { name: 'ACTIVITY' })).toBeNull()
    // History is the terminal ledger, directly after the live Mux Queue.
    expect(within(aside).getByRole('link', { name: /History/ })).toHaveAttribute(
      'href',
      '/history',
    )
    // The audio archive is the nav's "Library"; the arr mirror is two pages
    // named after the product each reads (#193).
    expect(within(aside).getByRole('link', { name: 'Library' })).toHaveAttribute('href', '/vault')
    expect(within(aside).queryByRole('link', { name: /Audio Vault/ })).not.toBeInTheDocument()
  })

  it('keeps Radarr active on a movie detail route, without an `end` match', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library/radarr/1' })

    await screen.findByText('Administrator')
    const aside = screen.getByRole('complementary')
    const radarr = within(aside).getByRole('link', { name: /Radarr/ })
    expect(radarr).toHaveAttribute('aria-current', 'page')
    expect(radarr).toHaveClass('border-l-2')
    expect(radarr).toHaveClass('border-accent-500')
    expect(radarr).toHaveClass('bg-accent-500/10')
    expect(radarr).toHaveClass('text-accent-400')
    const library = within(aside).getByRole('link', { name: 'Library' })
    expect(library).not.toHaveAttribute('aria-current')
    expect(library).toHaveClass('border-l-2')
    expect(library).toHaveClass('border-transparent')
  })

  it('lands /library on Radarr', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    expect(await screen.findByRole('heading', { name: 'Radarr' })).toBeInTheDocument()
  })

  it('points Library Import at /library-import, not the retired /donors', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    const aside = screen.getByRole('complementary')
    const source = within(aside).getByRole('link', { name: /Library Import/ })
    expect(source).toHaveAttribute('href', '/library-import')
    expect(within(aside).queryByRole('link', { name: /Approval Queue/ })).not.toBeInTheDocument()
  })
})

describe('AppShell sidebar', () => {
  // #330: the Settings scroll-spy watches `main`, so `main` must be the real
  // scroll container. A viewport-height host plus `min-h-0` on the column and
  // the main region stops the document from scrolling instead.
  it('makes main the scrolling region under a viewport-height shell', async () => {
    mockAuthenticatedAdmin()
    const { container } = renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')

    const main = document.querySelector('main')
    if (main === null) throw new Error('the shell renders no main region')
    expect(main.className).toContain('min-h-0')
    expect(main.className).toContain('overflow-y-auto')
    expect(main.querySelector('.max-w-7xl')).not.toBeNull()

    const column = main.parentElement
    expect(column).not.toBeNull()
    expect(column?.className).toContain('flex')
    expect(column?.className).toContain('min-h-0')
    expect(column?.className).toContain('min-w-0')
    expect(column?.className).toContain('flex-1')
    expect(column?.className).toContain('flex-col')
    // #464: the portalled menu clamps to this column, not the viewport.
    expect(column).toHaveAttribute('data-menu-boundary')

    const row = column?.parentElement
    expect(row).not.toBeNull()
    expect(row?.className).toContain('flex')
    expect(row?.className).toContain('min-h-0')
    expect(row?.className).toContain('flex-1')

    const aside = screen.getByRole('complementary')
    expect(aside.parentElement).toBe(row)

    const host = row?.parentElement
    expect(host).not.toBeNull()
    expect(host?.className).toContain('flex')
    expect(host?.className).toContain('h-dvh')
    expect(host?.className).toContain('flex-col')

    // The full-width top bar is the shell's first <header>.
    const topBar = container.querySelector<HTMLElement>('header')
    expect(topBar).not.toBeNull()
    expect(topBar?.parentElement).toBe(host)
    expect(host?.firstElementChild).toBe(topBar)
  })

  it('pins the aside below the top bar with an internally scrolling nav', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    // Wait for /api/auth/me so the full nav (incl. admin entries) has settled.
    await screen.findByText('Administrator')

    const aside = screen.getByRole('complementary')
    for (const cls of [
      'z-30',
      'hidden',
      'w-56',
      'min-h-0',
      'shrink-0',
      'flex-col',
      'border-r',
      'border-ink-800',
      'bg-ink-900',
      'md:flex',
    ]) {
      expect(aside.className).toContain(cls)
    }
    expect(aside.className).not.toContain('md:sticky')
    expect(aside.querySelector('img')).toBeNull()
    expect(within(aside).queryByText('self-hosted')).toBeNull()

    // The nav must be able to shrink below its content and scroll on short viewports.
    const nav = within(aside).getByRole('navigation')
    expect(nav.className).toContain('min-h-0')
    expect(nav.className).toContain('flex-1')
    expect(nav.className).toContain('overflow-y-auto')
  })
})

describe('AppShell top bar', () => {
  it('renders a compact full-width top bar with brand left, account controls right and no search box', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    const header = document.querySelector<HTMLElement>('header')
    if (header === null) throw new Error('the shell renders no top bar')
    for (const cls of ['h-12', 'shrink-0', 'border-b', 'border-ink-800', 'bg-ink-900', 'px-4']) {
      expect(header.className).toContain(cls)
    }
    expect(within(header).getByRole('heading', { level: 1, name: 'Dubarr' })).toBeInTheDocument()
    expect(within(header).getByRole('button', { name: 'admin' })).toBeInTheDocument()
    expect(within(header).queryByRole('searchbox')).toBeNull()
    expect(within(header).queryByRole('combobox')).toBeNull()
    const badge = within(header).getByText('Administrator')
    expect(badge.parentElement).toHaveClass('hidden')
    expect(badge.parentElement).toHaveClass('sm:inline-flex')
  })

  it('labels the admin role by name instead of repeating the username', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    expect(await screen.findByRole('heading', { name: 'Radarr' })).toBeInTheDocument()
    expect(
      screen.getByText(
        'Movies from Radarr, one tab per root folder. Dubarr mirrors this library read-only.',
      ),
    ).toBeInTheDocument()
    expect(await screen.findByText('Administrator')).toBeInTheDocument()
    // The username badge stays, but the bare role badge no longer duplicates it.
    expect(screen.getAllByText('admin')).toHaveLength(1)
  })
})

describe('navigation toggle (#465)', () => {
  const labelledPages = [
    'Dashboard',
    'Library',
    'Library Import',
    'Mux Queue',
    'History',
    'Radarr',
    'Sonarr',
    'Sync Studio',
    'Settings',
  ]

  it('shows the sticky column by default and labels the button with its state', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    const button = screen.getByRole('button', { name: 'Close navigation' })
    expect(button).toHaveAttribute('aria-expanded', 'true')
    expect(button).toHaveAttribute('aria-controls', 'app-sidebar-nav')

    const aside = screen.getByRole('complementary')
    expect(within(aside).getByRole('navigation')).toHaveAttribute('id', 'app-sidebar-nav')
  })

  it('hides the column without a gutter and remembers it for the session', async () => {
    const user = userEvent.setup()
    mockAuthenticatedAdmin()
    const first = renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    await user.click(screen.getByRole('button', { name: 'Close navigation' }))

    expect(screen.queryByRole('complementary')).toBeNull()
    const hidden = screen.getByRole('button', { name: 'Open navigation' })
    expect(hidden).toHaveAttribute('aria-expanded', 'false')
    expect(sessionStorage.getItem(NAV_COLLAPSED_STORAGE_KEY)).toBe('1')

    // A remount in the same browser session stays collapsed.
    first.unmount()
    renderWithProviders(<App />, { route: '/library' })
    await screen.findByText('Administrator')
    expect(screen.queryByRole('complementary')).toBeNull()

    await user.click(screen.getByRole('button', { name: 'Open navigation' }))
    expect(screen.getByRole('complementary')).toBeInTheDocument()
    expect(sessionStorage.getItem(NAV_COLLAPSED_STORAGE_KEY)).toBe('0')
  })

  it('opens an overlay drawer with every page grouped below md', async () => {
    stubMedia(false)
    const user = userEvent.setup()
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    expect(screen.queryByRole('complementary')).toBeNull()
    // No horizontal primary nav strip below md: the drawer is the only primary
    // navigation (the page breadcrumb is a separate landmark).
    expect(document.getElementById('app-sidebar-nav')).toBeNull()
    expect(document.getElementById('app-nav-drawer')).toBeNull()
    expect(screen.queryByRole('navigation', { name: 'Settings categories' })).toBeNull()

    const button = screen.getByRole('button', { name: 'Open navigation' })
    expect(button).toHaveAttribute('aria-expanded', 'false')
    expect(button).toHaveAttribute('aria-controls', 'app-nav-drawer')
    expect(screen.queryByRole('dialog')).toBeNull()

    await user.click(button)
    const dialog = await screen.findByRole('dialog', { name: 'Navigation' })
    expect(dialog.contains(document.activeElement)).toBe(true)
    expect(document.body.style.overflow).toBe('hidden')
    for (const name of labelledPages) {
      expect(within(dialog).getByRole('link', { name })).toBeInTheDocument()
    }
    for (const label of ['MEDIA', 'ACTIVITY']) {
      const node = within(dialog).getByText(label)
      expect(node.tagName).toBe('P')
      expect(node.closest('a')).toBeNull()
    }
    expect(
      within(dialog)
        .getAllByRole('link')
        .map((link) => link.getAttribute('href')),
    ).toEqual([
      '/dashboard',
      '/vault',
      '/library-import',
      '/library/radarr',
      '/library/sonarr',
      '/sync',
      '/mux',
      '/history',
      '/settings',
      '/system',
      '/logs',
      '/tokens',
    ])
  })

  it('closes on Escape, the backdrop and a nav link, returning focus', async () => {
    stubMedia(false)
    const user = userEvent.setup()
    mockAuthenticatedAdmin()
    renderWithProviders(
      <>
        <App />
        <LocationProbe />
      </>,
      { route: '/library' },
    )

    await screen.findByText('Administrator')
    const button = screen.getByRole('button', { name: 'Open navigation' })

    await user.click(button)
    await screen.findByRole('dialog', { name: 'Navigation' })
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(document.body.style.overflow).toBe('')
    expect(document.activeElement).toBe(button)

    await user.click(button)
    await screen.findByRole('dialog', { name: 'Navigation' })
    await user.click(screen.getByTestId('nav-backdrop'))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(document.body.style.overflow).toBe('')
    expect(document.activeElement).toBe(button)

    await user.click(button)
    const reopened = await screen.findByRole('dialog', { name: 'Navigation' })
    await user.click(within(reopened).getByRole('link', { name: 'History' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByTestId('location')).toHaveTextContent('/history')
  })

  it('traps focus inside the drawer', async () => {
    stubMedia(false)
    const user = userEvent.setup()
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    await user.click(screen.getByRole('button', { name: 'Open navigation' }))
    const dialog = await screen.findByRole('dialog', { name: 'Navigation' })

    const links = within(dialog).getAllByRole('link')
    const last = links[links.length - 1]
    last.focus()
    await user.tab()
    expect(within(dialog).getByRole('button', { name: 'Close' })).toHaveFocus()
  })

  it('closes the drawer when crossing md and does not reopen it', async () => {
    const media = stubMedia(false)
    const user = userEvent.setup()
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    await user.click(screen.getByRole('button', { name: 'Open navigation' }))
    await screen.findByRole('dialog', { name: 'Navigation' })

    act(() => media.setDesktop(true))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('complementary')).toBeInTheDocument()

    act(() => media.setDesktop(false))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.queryByRole('complementary')).toBeNull()
  })
})

describe('AppShell brand mark', () => {
  it('shows the decorative logo once in the top bar instead of the old "D" chip', async () => {
    mockAuthenticatedAdmin()
    const { container } = renderWithProviders(<App />, { route: '/library' })

    // Wait for /api/auth/me so the whole shell has settled.
    await screen.findByText('Administrator')

    // The purple "D" chip is gone: no element in the chrome renders a bare "D".
    const aside = screen.getByRole('complementary')
    // The shell's top bar is the first <header> in the document; the page
    // headers rendered inside <main> come after it.
    const header = container.querySelector<HTMLElement>('header')
    if (header === null) throw new Error('the shell renders no top bar')
    expect(within(aside).queryByText('D')).toBeNull()
    expect(within(header).queryByText('D')).toBeNull()

    // One brand mark, in the top bar: decorative inline SVG sized by the
    // caller, inside the clear-space plate.
    const headerMarks = header.querySelectorAll('svg[data-brand-mark]')
    expect(headerMarks).toHaveLength(1)
    const headerMark = headerMarks[0]
    expect(headerMark).toHaveAttribute('viewBox', '0 0 1024 1024')
    expect(headerMark).toHaveAttribute('aria-hidden', 'true')
    expect(headerMark).toHaveAttribute('focusable', 'false')
    expect(headerMark).not.toHaveAttribute('role')
    expect(headerMark.querySelector('title')).toBeNull()
    expect(headerMark.getAttribute('class')).toContain('h-7 w-7 shrink-0')
    expect(headerMark.closest('.theme-brand-plate')).not.toBeNull()
    expect(header.querySelector('img')).toBeNull()
    expect(aside.querySelector('img')).toBeNull()
    expect(screen.getAllByRole('heading', { name: 'Dubarr' })).toHaveLength(1)

    // The brand mark is a real link to the Dashboard with a spoken name.
    const brand = within(header).getByRole('link', { name: 'Dubarr — dashboard' })
    expect(brand).toHaveAttribute('href', '/dashboard')
    expect(brand.querySelector('svg[data-brand-mark]')).toBe(headerMark)
    expect(brand.querySelector('img')).toBeNull()
    expect(brand.querySelector('h1')).toHaveTextContent('Dubarr')

    // Exactly one brand mark; the page body adds none and the raster logo is gone.
    expect(container.querySelectorAll('svg[data-brand-mark]')).toHaveLength(1)
    expect(
      Array.from(container.querySelectorAll('img')).filter((img) =>
        (img.getAttribute('src') ?? '').endsWith('icon-512.png'),
      ),
    ).toHaveLength(0)
  })
})

describe('AppShell theme hooks', () => {
  it('exposes the shell hooks and a clear-space brand plate around the inline brand mark', async () => {
    mockAuthenticatedAdmin()
    const { container } = renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    const shell = container.firstElementChild
    expect(shell).toHaveClass('theme-shell')
    const header = container.querySelector<HTMLElement>('header')
    expect(header).toHaveClass('theme-topbar')

    const brand = within(header!).getByRole('link', { name: 'Dubarr — dashboard' })
    expect(brand).toHaveClass('theme-brand')
    const plate = brand.querySelector('.theme-brand-plate')
    expect(plate).not.toBeNull()
    const mark = plate?.querySelector('svg[data-brand-mark]')
    expect(mark).not.toBeNull()
    expect(mark).toHaveAttribute('aria-hidden', 'true')
    expect(mark).toHaveAttribute('focusable', 'false')
    expect(mark).toHaveClass('h-7 w-7 shrink-0')
    expect(plate?.querySelector('img')).toBeNull()

    const aside = screen.getByRole('complementary')
    expect(aside).toHaveClass('theme-sidebar')
    expect(within(aside).getByRole('navigation')).toHaveClass('theme-nav')
    expect(within(header!).getByRole('button', { name: 'admin' })).toHaveClass(
      'theme-account-trigger',
    )
    expect(header!.querySelector('svg[data-nav-icon="menu"]')).not.toBeNull()
  })

  it('ships the mobile settings chips hook without changing its group labels', async () => {
    stubMedia(false)
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/settings' })

    const chips = await screen.findByRole('navigation', { name: 'Settings categories' })
    expect(chips).toHaveClass('theme-settings-chips')
  })
})
