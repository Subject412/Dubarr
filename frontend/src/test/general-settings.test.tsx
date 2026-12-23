import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { GeneralSettings } from '../components/GeneralSettings'
import { BACKDROP_STORAGE_KEY, MOTION_STORAGE_KEY, THEME_FAMILY_STORAGE_KEY, THEME_STORAGE_KEY } from '../lib/theme'
import { SETTINGS_HIGHLIGHT_CLASS } from '../lib/settings-search'
import { SettingsPage } from '../pages/Settings'
import { isMethod, jsonResponse, renderWithProviders } from './helpers'

function stubMatchMedia(initialDark = false) {
  const listeners = new Set<(event: { matches: boolean }) => void>()
  const query = {
    matches: initialDark,
    media: '(prefers-color-scheme: dark)',
    onchange: null,
    addEventListener: vi.fn((_: string, listener: (event: { matches: boolean }) => void) => {
      listeners.add(listener)
    }),
    removeEventListener: vi.fn((_: string, listener: (event: { matches: boolean }) => void) => {
      listeners.delete(listener)
    }),
    addListener: vi.fn(),
    removeListener: vi.fn(),
    dispatchEvent: vi.fn(() => false),
  }
  vi.stubGlobal('matchMedia', vi.fn(() => query))
  return {
    query,
    setDark(dark: boolean) {
      query.matches = dark
      listeners.forEach((listener) => listener({ matches: dark }))
    },
  }
}

function htmlFamily() {
  return document.documentElement.dataset.themeFamily
}
function htmlTheme() {
  return document.documentElement.dataset.theme
}
function htmlBackdrop() {
  return document.documentElement.dataset.backdrop
}
function htmlMotion() {
  return document.documentElement.dataset.motion
}

function copyPreview(preview: HTMLElement): HTMLElement[] {
  return Array.from(preview.querySelectorAll('*')) as HTMLElement[]
}

const PREVIEW_LABEL: Record<string, string> = {
  hifi: 'Hi-Fi',
  nocturne: 'Nocturne',
  ledger: 'The Ledger',
}

function group(name: string) {
  return screen.getByRole('group', { name })
}

function renderGeneral() {
  return render(<GeneralSettings />)
}

beforeEach(() => {
  localStorage.clear()
  for (const attribute of ['data-theme', 'data-theme-family', 'data-backdrop', 'data-motion']) {
    document.documentElement.removeAttribute(attribute)
  }
  document.documentElement.style.colorScheme = ''
  document.querySelector('meta[name="theme-color"]')?.remove()
  stubMatchMedia(false)
})

afterEach(() => {
  vi.unstubAllGlobals()
  localStorage.clear()
})

describe('General Settings appearance card', () => {
  it('renders three theme tiles with Hi-Fi marked Default, plus all appearance controls', () => {
    const { container } = renderGeneral()

    const themeGroup = group('Theme')
    const radios = within(themeGroup).getAllByRole('radio')
    expect(radios).toHaveLength(3)
    expect(radios.map((radio) => radio.getAttribute('value'))).toEqual([
      'hifi',
      'nocturne',
      'ledger',
    ])
    expect(radios.every((radio) => radio.getAttribute('type') === 'radio')).toBe(true)
    expect(radios.every((radio) => radio.getAttribute('name') === 'appearance-family')).toBe(true)

    const hifi = within(themeGroup).getByRole('radio', { name: 'Hi-Fi' })
    const nocturne = within(themeGroup).getByRole('radio', { name: 'Nocturne' })
    const ledger = within(themeGroup).getByRole('radio', { name: 'The Ledger' })
    expect(hifi).toBeChecked()
    expect(nocturne).not.toBeChecked()
    expect(ledger).not.toBeChecked()

    const hifiTile = hifi.closest('label') as HTMLElement
    expect(hifiTile).toHaveTextContent('Hi-Fi')
    expect(within(hifiTile).getByText('Default')).toBeInTheDocument()
    expect(nocturne.closest('label')).not.toHaveTextContent('Default')
    expect(ledger.closest('label')).not.toHaveTextContent('Default')
    expect(within(hifiTile).getByText(/brushed metal/i)).toBeInTheDocument()
    // Preview art is decorative and click-through; the native radio stacks above it.
    const tiles: Array<[HTMLElement, string]> = [
      [hifiTile, 'hifi'],
      [nocturne.closest('label') as HTMLElement, 'nocturne'],
      [ledger.closest('label') as HTMLElement, 'ledger'],
    ]
    const activeThemeColorClass =
      /\b(?:bg|border|text|stroke|fill)-(?:surface|ink|accent|zinc|glass|on-glass|danger|emerald|amber|red|violet)(?:[-/]\S+)?/
    for (const [tile, family] of tiles) {
      const preview = tile.querySelector('[aria-hidden="true"]') as HTMLElement | null
      expect(preview).not.toBeNull()
      expect(preview).toHaveClass('pointer-events-none', 'pv-preview', `pv-${family}`)
      expect(preview).toHaveAttribute('data-preview-family', family)
      const radio = tile.querySelector('input[type="radio"]')
      expect(radio).toHaveClass('absolute', 'z-10')

      // Each preview paints from its own family-scoped --pv-* tokens, never the
      // active theme's --color-* utility classes.
      for (const node of [preview as HTMLElement, ...copyPreview(preview as HTMLElement)]) {
        const classes = node.getAttribute('class') ?? ''
        expect(classes, `${family}: ${classes}`).not.toMatch(activeThemeColorClass)
      }
      expect(preview?.querySelector('.pv-swatch-group [class*="pv-swatch-"]')).not.toBeNull()

      // Both the light and dark palette of this family are previewed, in
      // decorative title/sr-only labelled chip groups.
      const swatches = preview?.querySelector(`[data-preview-swatches="${family}"]`)
      expect(swatches).not.toBeNull()
      expect(swatches).toHaveAttribute('title', `${PREVIEW_LABEL[family]} light and dark palettes`)
      for (const mode of ['light', 'dark']) {
        const group = swatches?.querySelector(`[data-palette="${mode}"]`)
        expect(group).toHaveAttribute('title', `${PREVIEW_LABEL[family]} ${mode} palette`)
        expect(group?.querySelectorAll(`.pv-swatch-${mode}-surface, .pv-swatch-${mode}-ink, .pv-swatch-${mode}-accent`)).toHaveLength(3)
      }
    }

    expect(within(group('Color mode')).getAllByRole('radio')).toHaveLength(3)
    for (const label of ['Light', 'Dark', 'System']) {
      expect(within(group('Color mode')).getByRole('radio', { name: label })).toBeInTheDocument()
    }
    expect(
      screen.getByText('System follows your OS light/dark preference.'),
    ).toBeInTheDocument()

    expect(within(group('Backdrop art')).getAllByRole('radio')).toHaveLength(3)
    for (const label of ['Full', 'Subtle', 'Off']) {
      expect(within(group('Backdrop art')).getByRole('radio', { name: label })).toBeInTheDocument()
    }
    expect(
      screen.getByText('Decorative art behind the interface. Off uses flat theme surfaces.'),
    ).toBeInTheDocument()

    expect(within(group('Motion')).getAllByRole('radio')).toHaveLength(2)
    for (const label of ['Full', 'Reduced']) {
      expect(within(group('Motion')).getByRole('radio', { name: label })).toBeInTheDocument()
    }
    expect(
      screen.getByText(
        'Reduced stops decorative animation. Your OS reduced-motion setting is always honored.',
      ),
    ).toBeInTheDocument()

    const reset = screen.getByRole('button', { name: 'Reset appearance' })
    expect(reset).toBeInTheDocument()
    expect(
      screen.getByText('Restores Hi-Fi, Light, Full backdrop and Full motion.'),
    ).toBeInTheDocument()

    // Wrapper ids for search targets/anchors.
    for (const id of [
      'setting-general-theme',
      'setting-general-color-mode',
      'setting-general-backdrop',
      'setting-general-motion',
      'setting-general-reset',
    ]) {
      expect(document.getElementById(id)).not.toBeNull()
    }
    // A client-only card: no form submit, no save control.
    expect(container.querySelector('form')).toBeNull()
    expect(screen.queryByRole('button', { name: /save/i })).toBeNull()
  })

  it('applies each control live to storage and <html> attributes without any fetch', async () => {
    const user = userEvent.setup()
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    const view = renderGeneral()

    await user.click(within(group('Theme')).getByRole('radio', { name: 'Nocturne' }))
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('nocturne')
    expect(htmlFamily()).toBe('nocturne')
    expect(within(group('Theme')).getByRole('radio', { name: 'Nocturne' })).toBeChecked()

    await user.click(within(group('Theme')).getByRole('radio', { name: 'The Ledger' }))
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('ledger')
    expect(htmlFamily()).toBe('ledger')

    await user.click(within(group('Color mode')).getByRole('radio', { name: 'Dark' }))
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
    expect(htmlTheme()).toBe('dark')

    await user.click(within(group('Color mode')).getByRole('radio', { name: 'System' }))
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('system')
    expect(htmlTheme()).toBe('light')

    await user.click(within(group('Color mode')).getByRole('radio', { name: 'Light' }))
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(htmlTheme()).toBe('light')

    await user.click(within(group('Backdrop art')).getByRole('radio', { name: 'Subtle' }))
    expect(localStorage.getItem(BACKDROP_STORAGE_KEY)).toBe('subtle')
    expect(htmlBackdrop()).toBe('subtle')

    await user.click(within(group('Backdrop art')).getByRole('radio', { name: 'Off' }))
    expect(localStorage.getItem(BACKDROP_STORAGE_KEY)).toBe('off')
    expect(htmlBackdrop()).toBe('off')

    await user.click(within(group('Backdrop art')).getByRole('radio', { name: 'Full' }))
    expect(localStorage.getItem(BACKDROP_STORAGE_KEY)).toBe('full')
    expect(htmlBackdrop()).toBe('full')

    await user.click(within(group('Motion')).getByRole('radio', { name: 'Reduced' }))
    expect(localStorage.getItem(MOTION_STORAGE_KEY)).toBe('reduced')
    expect(htmlMotion()).toBe('reduced')

    await user.click(within(group('Motion')).getByRole('radio', { name: 'Full' }))
    expect(localStorage.getItem(MOTION_STORAGE_KEY)).toBe('full')
    expect(htmlMotion()).toBe('full')

    expect(fetchMock).not.toHaveBeenCalled()
    expect(screen.queryByRole('button', { name: /save/i })).toBeNull()
    expect(screen.queryByText(/unsaved/i)).toBeNull()
    view.unmount()
  })

  it('follows the OS scheme live while System is selected', async () => {
    const user = userEvent.setup()
    const media = stubMatchMedia(false)
    renderGeneral()

    await user.click(within(group('Color mode')).getByRole('radio', { name: 'System' }))
    expect(htmlTheme()).toBe('light')

    media.setDark(true)
    await waitFor(() => expect(htmlTheme()).toBe('dark'))
    media.setDark(false)
    await waitFor(() => expect(htmlTheme()).toBe('light'))
  })

  it('resets every appearance choice back to Hi-Fi, Light, Full backdrop and Full motion', async () => {
    const user = userEvent.setup()
    renderGeneral()
    await user.click(within(group('Theme')).getByRole('radio', { name: 'Nocturne' }))
    await user.click(within(group('Color mode')).getByRole('radio', { name: 'Dark' }))
    await user.click(within(group('Backdrop art')).getByRole('radio', { name: 'Subtle' }))
    await user.click(within(group('Motion')).getByRole('radio', { name: 'Reduced' }))
    expect(htmlFamily()).toBe('nocturne')
    expect(htmlTheme()).toBe('dark')
    expect(htmlBackdrop()).toBe('subtle')
    expect(htmlMotion()).toBe('reduced')

    await user.click(screen.getByRole('button', { name: 'Reset appearance' }))

    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('hifi')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(localStorage.getItem(BACKDROP_STORAGE_KEY)).toBe('full')
    expect(localStorage.getItem(MOTION_STORAGE_KEY)).toBe('full')
    expect(htmlFamily()).toBe('hifi')
    expect(htmlTheme()).toBe('light')
    expect(htmlBackdrop()).toBe('full')
    expect(htmlMotion()).toBe('full')
    expect(within(group('Theme')).getByRole('radio', { name: 'Hi-Fi' })).toBeChecked()
    expect(within(group('Color mode')).getByRole('radio', { name: 'Light' })).toBeChecked()
    expect(within(group('Backdrop art')).getByRole('radio', { name: 'Full' })).toBeChecked()
    expect(within(group('Motion')).getByRole('radio', { name: 'Full' })).toBeChecked()
  })

  it('persists choices across a remount and reflects the stored store state', async () => {
    const user = userEvent.setup()
    const first = renderGeneral()

    await user.click(within(group('Theme')).getByRole('radio', { name: 'The Ledger' }))
    await user.click(within(group('Color mode')).getByRole('radio', { name: 'Dark' }))
    await user.click(within(group('Backdrop art')).getByRole('radio', { name: 'Subtle' }))
    await user.click(within(group('Motion')).getByRole('radio', { name: 'Reduced' }))

    first.unmount()
    renderGeneral()

    expect(within(group('Theme')).getByRole('radio', { name: 'The Ledger' })).toBeChecked()
    expect(within(group('Color mode')).getByRole('radio', { name: 'Dark' })).toBeChecked()
    expect(within(group('Backdrop art')).getByRole('radio', { name: 'Subtle' })).toBeChecked()
    expect(within(group('Motion')).getByRole('radio', { name: 'Reduced' })).toBeChecked()
    expect(htmlFamily()).toBe('ledger')
    expect(htmlTheme()).toBe('dark')
    expect(htmlBackdrop()).toBe('subtle')
    expect(htmlMotion()).toBe('reduced')
  })

  it('supports keyboard radio navigation and focusable native controls', async () => {
    const user = userEvent.setup()
    renderGeneral()

    const hifi = within(group('Theme')).getByRole('radio', { name: 'Hi-Fi' })
    hifi.focus()
    expect(hifi).toHaveFocus()
    await user.keyboard('{ArrowRight}')
    expect(within(group('Theme')).getByRole('radio', { name: 'Nocturne' })).toBeChecked()
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('nocturne')

    await user.keyboard('{ArrowRight}')
    expect(within(group('Theme')).getByRole('radio', { name: 'The Ledger' })).toBeChecked()
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('ledger')

    const reduced = within(group('Motion')).getByRole('radio', { name: 'Reduced' })
    reduced.focus()
    expect(reduced).toHaveFocus()
    await user.keyboard(' ')
    expect(within(group('Motion')).getByRole('radio', { name: 'Reduced' })).toBeChecked()
    expect(localStorage.getItem(MOTION_STORAGE_KEY)).toBe('reduced')

    const reset = screen.getByRole('button', { name: 'Reset appearance' })
    reset.focus()
    expect(reset).toHaveFocus()
    await user.keyboard('{Enter}')
    expect(within(group('Theme')).getByRole('radio', { name: 'Hi-Fi' })).toBeChecked()
  })

  it('renders in the Settings page as the first card and honours General deep links', async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input)
      if (url.includes('/api/auth/me')) {
        return jsonResponse({ id: 1, username: 'admin', is_admin: true })
      }
      if (url.endsWith('/api/settings/arr') && isMethod(init, 'GET')) {
        return jsonResponse({ instances: [] })
      }
      if (url.includes('/api/settings') && !url.includes('/api/settings/arr') && isMethod(init, 'GET')) {
        return jsonResponse({ settings: {}, restart_required: [] })
      }
      return jsonResponse({ error: 'unexpected' }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)
    Element.prototype.scrollIntoView = vi.fn()

    const { container } = renderWithProviders(<SettingsPage />, {
      route: '/settings?section=general&setting=general.motion',
    })

    expect(container.firstChild).toHaveClass('theme-page')
    expect(await screen.findByRole('heading', { name: 'Storage paths' })).toBeInTheDocument()
    const card = document.getElementById('settings-general')
    expect(card).not.toBeNull()
    expect(card).toHaveClass('theme-settings-card')
    expect(screen.getByTestId('settings-card-general')).toHaveAttribute(
      'href',
      '/settings?section=general',
    )
    expect(screen.getByRole('group', { name: 'Theme' })).toBeInTheDocument()

    const target = document.getElementById('setting-general-motion')
    expect(target).not.toBeNull()
    await waitFor(() => {
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    })
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({
      block: 'center',
      behavior: 'smooth',
    })

    // Clicking a General control after load still makes no API writes.
    const user = userEvent.setup()
    const callsBefore = fetchMock.mock.calls.length
    await user.click(within(group('Backdrop art')).getByRole('radio', { name: 'Off' }))
    expect(fetchMock.mock.calls.length).toBe(callsBefore)
    expect(htmlBackdrop()).toBe('off')
  })
})
