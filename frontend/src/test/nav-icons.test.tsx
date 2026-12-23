import { screen, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { NavIcon, type NavIconName } from '../components/NavIcon'
import { jsonResponse, renderWithProviders } from './helpers'
import App from '../App'
import { THEME_FAMILY_STORAGE_KEY, type ThemeFamily } from '../lib/theme'

const NAMES: NavIconName[] = [
  'dashboard',
  'library',
  'library-import',
  'radarr',
  'sonarr',
  'sync',
  'mux',
  'history',
  'settings',
  'system',
  'logs',
  'tokens',
  'menu',
  'chevron',
  'close',
]

const FAMILIES: ThemeFamily[] = ['hifi', 'nocturne', 'ledger']

beforeEach(() => {
  localStorage.clear()
})

function renderIcon(name: NavIconName, family: ThemeFamily, className?: string) {
  const view = renderWithProviders(<NavIcon name={name} family={family} className={className} />)
  const svg = view.container.querySelector('svg')
  if (!svg) throw new Error(`no svg for ${name}/${family}`)
  return svg
}

describe('NavIcon', () => {
  it('renders every name in all three families with the shared accessible contract', () => {
    for (const name of NAMES) {
      for (const family of FAMILIES) {
        const view = renderWithProviders(<NavIcon name={name} family={family} />)
        const svg = view.container.querySelector('svg')
        expect(svg, `${name}/${family}`).not.toBeNull()
        expect(svg).toHaveAttribute('viewBox', '0 0 24 24')
        expect(svg).toHaveAttribute('aria-hidden', 'true')
        expect(svg).toHaveAttribute('focusable', 'false')
        expect(svg).toHaveAttribute('fill', 'none')
        expect(svg).toHaveAttribute('stroke', 'currentColor')
        expect(svg).toHaveAttribute('data-nav-icon', name)
        expect(svg).toHaveAttribute('data-nav-icon-family', family)
        expect(svg?.textContent ?? '').toBe('')
        // No text/emoji/glyph characters inside an icon.
        expect(svg?.querySelector('text')).toBeNull()
        expect(svg?.querySelectorAll('path, circle, rect, line, polyline').length).toBeGreaterThan(0)
        view.unmount()
      }
    }
  })

  it('draws three distinct family styles for every name', () => {
    for (const name of NAMES) {
      const markup = FAMILIES.map((family) => renderIcon(name, family).outerHTML)
      expect(new Set(markup).size, name).toBe(3)
    }
  })

  it('uses the family stroke weight and forwards a className', () => {
    expect(renderIcon('dashboard', 'hifi', 'custom-icon')).toHaveAttribute('stroke-width', '2.5')
    expect(renderIcon('dashboard', 'nocturne', 'custom-icon')).toHaveAttribute('stroke-width', '1.25')
    expect(renderIcon('dashboard', 'ledger', 'custom-icon')).toHaveAttribute('stroke-width', '1.4')
    expect(renderIcon('dashboard', 'hifi', 'custom-icon')).toHaveClass('custom-icon')
  })
})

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
      return jsonResponse({ error: 'not found' }, 404)
    }),
  )
}

describe('shell navigation icons', () => {
  it('renders SVG icons on all twelve admin nav links and no Unicode glyph icons', async () => {
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    const aside = screen.getByRole('complementary')
    const links = within(aside).getAllByRole('link')
    expect(links).toHaveLength(12)

    const expected: Array<[string, NavIconName]> = [
      ['Dashboard', 'dashboard'],
      ['Library', 'library'],
      ['Library Import', 'library-import'],
      ['Radarr', 'radarr'],
      ['Sonarr', 'sonarr'],
      ['Sync Studio', 'sync'],
      ['Mux Queue', 'mux'],
      ['History', 'history'],
      ['Settings', 'settings'],
      ['System', 'system'],
      ['Logs', 'logs'],
      ['API Tokens', 'tokens'],
    ]
    for (const [label, iconName] of expected) {
      const link = within(aside).getByRole('link', { name: new RegExp(`^${label}$`) })
      const icon = link.querySelector('svg[data-nav-icon]')
      expect(icon, label).not.toBeNull()
      expect(icon).toHaveAttribute('data-nav-icon', iconName)
      expect(icon).toHaveAttribute('aria-hidden', 'true')
      expect(icon).toHaveAttribute('focusable', 'false')
      expect(icon?.closest('.theme-nav-icon-ring')).not.toBeNull()
      expect(link).toHaveTextContent(label)
    }

    // The old Unicode pictograms are gone from the navigation.
    expect(aside.textContent ?? '').not.toMatch(/[⌂♫✓▤▥◉⇄◷⚙♥≡⚿]/)
  })

  it('uses the active family for icons and keeps shell glyph controls decorative', async () => {
    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'ledger')
    mockAuthenticatedAdmin()
    renderWithProviders(<App />, { route: '/library' })

    await screen.findByText('Administrator')
    const aside = screen.getByRole('complementary')
    const icons = Array.from(aside.querySelectorAll('a svg[data-nav-icon]'))
    expect(icons).toHaveLength(12)
    for (const icon of icons) {
      expect(icon).toHaveAttribute('data-nav-icon-family', 'ledger')
      expect(icon).toHaveAttribute('stroke-width', '1.4')
    }

    const header = document.querySelector<HTMLElement>('header')
    expect(header).not.toBeNull()
    expect(header?.textContent ?? '').not.toMatch(/[☰▾×]/)
    expect(header?.querySelector('svg[data-nav-icon="menu"]')).toHaveAttribute('aria-hidden', 'true')
    expect(header?.querySelector('svg[data-nav-icon="chevron"]')).toHaveAttribute('aria-hidden', 'true')
  })
})