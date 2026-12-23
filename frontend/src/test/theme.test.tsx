import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { StrictMode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import App from '../App'
import { ThemeSelector } from '../components/ThemeSelector'
import { ThemeProvider } from '../lib/ThemeProvider'
import {
  BACKDROP_LEVELS,
  BACKDROP_STORAGE_KEY,
  DEFAULT_BACKDROP,
  DEFAULT_MOTION,
  DEFAULT_THEME,
  DEFAULT_THEME_FAMILY,
  MOTION_PREFERENCES,
  MOTION_STORAGE_KEY,
  THEME_FAMILIES,
  THEME_FAMILY_STORAGE_KEY,
  THEME_PREFERENCES,
  THEME_STORAGE_KEY,
  applyAppearance,
  readStoredAppearance,
  resolveTheme,
  useTheme,
  type BackdropLevel,
  type MotionPreference,
  type ThemeFamily,
  type ThemePreference,
} from '../lib/theme'
import { jsonResponse, renderWithProviders } from '../test/helpers'

const HELPER_TEXT = 'System will use your OS Theme to set Light or Dark mode.'

/** Minimal matchMedia stand-in with a controllable "OS is dark" switch. */
function stubMatchMedia(initialDark: boolean) {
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
    listenerCount() {
      return listeners.size
    },
  }
}

function renderSelector() {
  return renderWithProviders(
    <ThemeProvider>
      <ThemeSelector />
    </ThemeProvider>,
  )
}

function Probe() {
  const theme = useTheme()
  return (
    <div>
      <output data-testid="appearance">
        {`${theme.preference}|${theme.resolved}|${theme.family}|${theme.backdrop}|${theme.motion}`}
      </output>
      <button type="button" onClick={() => theme.setPreference('dark')}>
        Prefer dark
      </button>
      <button type="button" onClick={() => theme.setPreference('light')}>
        Prefer light
      </button>
      <button type="button" onClick={() => theme.setPreference('system')}>
        Prefer system
      </button>
      <button type="button" onClick={() => theme.setFamily('nocturne')}>
        Use nocturne
      </button>
      <button type="button" onClick={() => theme.setFamily('ledger')}>
        Use ledger
      </button>
      <button type="button" onClick={() => theme.setBackdrop('subtle')}>
        Backdrop subtle
      </button>
      <button type="button" onClick={() => theme.setBackdrop('full')}>
        Backdrop full
      </button>
      <button type="button" onClick={() => theme.setMotion('reduced')}>
        Reduce motion
      </button>
      <button
        type="button"
        onClick={() => {
          theme.setPreference('sepia' as ThemePreference)
          theme.setFamily('brutalist' as ThemeFamily)
          theme.setBackdrop('lots' as BackdropLevel)
          theme.setMotion('warp' as MotionPreference)
        }}
      >
        Invalid values
      </button>
      <button type="button" onClick={theme.resetAppearance}>
        Reset appearance
      </button>
    </div>
  )
}

function htmlTheme() {
  return document.documentElement.dataset.theme
}

function htmlColorScheme() {
  return document.documentElement.style.colorScheme
}

function htmlFamily() {
  return document.documentElement.dataset.themeFamily
}

function htmlBackdrop() {
  return document.documentElement.dataset.backdrop
}

function htmlMotion() {
  return document.documentElement.dataset.motion
}

function metaThemeColor() {
  return document.querySelector('meta[name="theme-color"]')?.getAttribute('content')
}

beforeEach(() => {
  localStorage.clear()
  for (const attribute of ['data-theme', 'data-theme-family', 'data-backdrop', 'data-motion']) {
    document.documentElement.removeAttribute(attribute)
  }
  document.documentElement.style.colorScheme = ''
  document.querySelector('meta[name="theme-color"]')?.remove()
  // jsdom has no matchMedia; tests opt into the OS being light by default.
  stubMatchMedia(false)
})

describe('theme preference', () => {
  it('renders Theme and Color mode selects defaulting to Hi-Fi and light, with their hints', () => {
    renderSelector()

    const theme = screen.getByLabelText('Theme')
    expect(theme).toHaveValue('hifi')
    expect(screen.getByRole('option', { name: 'Hi-Fi' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Nocturne' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'The Ledger' })).toBeInTheDocument()
    expect(screen.getByText('Each theme has light and dark variants.')).toBeInTheDocument()

    const mode = screen.getByLabelText('Color mode')
    expect(mode).toHaveValue('light')
    expect(screen.getByRole('option', { name: 'Light' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'Dark' })).toBeInTheDocument()
    expect(screen.getByRole('option', { name: 'System' })).toBeInTheDocument()
    expect(screen.getByText(HELPER_TEXT)).toBeInTheDocument()
    // The select is the current value; no separate current-theme line.
    expect(screen.queryByText(/current theme/i)).not.toBeInTheDocument()

    expect(htmlTheme()).toBe('light')
    expect(htmlColorScheme()).toBe('light')
    expect(htmlFamily()).toBe('hifi')
    expect(htmlBackdrop()).toBe('full')
    expect(htmlMotion()).toBe('full')
    expect(metaThemeColor()).toBe('#DED5BF')
  })

  it('persists the selection in localStorage and restores it on the next load', async () => {
    const user = userEvent.setup()
    const first = renderSelector()

    await user.selectOptions(screen.getByLabelText('Color mode'), 'dark')

    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
    expect(htmlTheme()).toBe('dark')
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')

    first.unmount()
    renderSelector()

    expect(screen.getByLabelText('Color mode')).toHaveValue('dark')
    expect(htmlTheme()).toBe('dark')
    expect(htmlColorScheme()).toBe('dark')
  })

  it('follows prefers-color-scheme live while System is selected', async () => {
    const user = userEvent.setup()
    const media = stubMatchMedia(false)
    renderSelector()

    await user.selectOptions(screen.getByLabelText('Color mode'), 'system')
    expect(htmlTheme()).toBe('light')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('system')

    act(() => media.setDark(true))
    expect(htmlTheme()).toBe('dark')
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')

    act(() => media.setDark(false))
    expect(htmlTheme()).toBe('light')
    expect(metaThemeColor()).toBe('#DED5BF')
  })

  it('applies the stored theme before authentication (login screen)', async () => {
    localStorage.setItem(THEME_STORAGE_KEY, 'dark')
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/api/auth/status')) {
        return jsonResponse({ initialized: true, authenticated: false, keyring_available: true })
      }
      return jsonResponse({ error: 'not found' }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)

    renderWithProviders(<App />, { route: '/login' })

    expect(await screen.findByRole('heading', { name: 'Sign in' })).toBeInTheDocument()
    await waitFor(() => expect(htmlTheme()).toBe('dark'))
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')
    // The account menu (and its Theme select) is not rendered pre-auth.
    expect(screen.queryByLabelText('Theme')).not.toBeInTheDocument()

    // The logo beside the wordmark is decorative: it adds no accessible name,
    // so "Dubarr" is still exposed exactly once.
    const mark = document.querySelector('svg[data-brand-mark="hifi-dark"]')
    expect(mark?.getAttribute('aria-hidden')).toBe('true')
    expect(mark?.getAttribute('focusable')).toBe('false')
    expect(document.querySelector('img[src="/icon-512.png"]')).toBeNull()
    expect(screen.getAllByRole('heading', { name: 'Dubarr' })).toHaveLength(1)
  })

  it('applies the stored theme on the first-run setup screen', async () => {
    localStorage.setItem(THEME_STORAGE_KEY, 'dark')
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input)
      if (url.includes('/api/auth/status')) {
        return jsonResponse({ initialized: false, authenticated: false, keyring_available: true })
      }
      if (url.includes('/api/settings')) return jsonResponse({ settings: {} })
      return jsonResponse({ error: 'not found' }, 404)
    })
    vi.stubGlobal('fetch', fetchMock)

    renderWithProviders(<App />, { route: '/setup' })

    expect(
      await screen.findByRole('heading', { name: 'Dubarr first-run setup' }),
    ).toBeInTheDocument()
    await waitFor(() => expect(htmlTheme()).toBe('dark'))
    expect(htmlColorScheme()).toBe('dark')
    expect(screen.queryByLabelText('Theme')).not.toBeInTheDocument()
  })
})

describe('appearance store', () => {
  it('exports the locked defaults, option lists and fallbacks', () => {
    const defaults = { preference: 'light', family: 'hifi', backdrop: 'full', motion: 'full' }
    expect(DEFAULT_THEME).toBe('light')
    expect(DEFAULT_THEME_FAMILY).toBe('hifi')
    expect(DEFAULT_BACKDROP).toBe('full')
    expect(DEFAULT_MOTION).toBe('full')
    expect(THEME_PREFERENCES).toEqual(['light', 'dark', 'system'])
    expect(THEME_FAMILIES).toEqual(['hifi', 'nocturne', 'ledger'])
    expect(BACKDROP_LEVELS).toEqual(['full', 'subtle', 'off'])
    expect(MOTION_PREFERENCES).toEqual(['full', 'reduced'])

    expect(readStoredAppearance()).toEqual(defaults)

    localStorage.setItem(THEME_STORAGE_KEY, 'dark')
    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'nocturne')
    localStorage.setItem(BACKDROP_STORAGE_KEY, 'subtle')
    localStorage.setItem(MOTION_STORAGE_KEY, 'reduced')
    expect(readStoredAppearance()).toEqual({
      preference: 'dark',
      family: 'nocturne',
      backdrop: 'subtle',
      motion: 'reduced',
    })

    localStorage.setItem(THEME_STORAGE_KEY, 'sepia')
    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'brutalist')
    localStorage.setItem(BACKDROP_STORAGE_KEY, 'lots')
    localStorage.setItem(MOTION_STORAGE_KEY, 'warp')
    expect(readStoredAppearance()).toEqual(defaults)

    localStorage.clear()
    expect(readStoredAppearance()).toEqual(defaults)
  })

  it('resolves system from the OS flag and other preferences directly', () => {
    expect(resolveTheme('system', true)).toBe('dark')
    expect(resolveTheme('system', false)).toBe('light')
    expect(resolveTheme('dark', false)).toBe('dark')
    expect(resolveTheme('light', true)).toBe('light')
  })

  it('survives localStorage exceptions when reading', () => {
    const getItem = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('storage blocked')
    })
    expect(readStoredAppearance()).toEqual({
      preference: 'light',
      family: 'hifi',
      backdrop: 'full',
      motion: 'full',
    })
    getItem.mockRestore()
  })

  it('applyAppearance writes all attributes, colorScheme and theme-color for every variant', () => {
    const variants = [
      ['hifi', 'light', '#DED5BF'],
      ['hifi', 'dark', '#221913'],
      ['nocturne', 'light', '#F5ECE3'],
      ['nocturne', 'dark', '#100A15'],
      ['ledger', 'light', '#F3EEE2'],
      ['ledger', 'dark', '#171513'],
    ] as const
    for (const [family, resolved, color] of variants) {
      applyAppearance({ resolved, family, backdrop: 'subtle', motion: 'reduced' })
      expect(htmlTheme()).toBe(resolved)
      expect(htmlFamily()).toBe(family)
      expect(htmlBackdrop()).toBe('subtle')
      expect(htmlMotion()).toBe('reduced')
      expect(htmlColorScheme()).toBe(resolved)
      expect(metaThemeColor()).toBe(color)
      expect(document.querySelector('meta[name="theme-color"]')).toBeInTheDocument()
    }
  })

  it('updates storage, attributes and meta through useTheme setters and reset', async () => {
    const user = userEvent.setup()
    render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    )
    expect(screen.getByTestId('appearance')).toHaveTextContent('light|light|hifi|full|full')

    await user.click(screen.getByRole('button', { name: 'Prefer dark' }))
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
    expect(screen.getByTestId('appearance')).toHaveTextContent('dark|dark|hifi|full|full')
    expect(htmlTheme()).toBe('dark')
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')

    await user.click(screen.getByRole('button', { name: 'Use nocturne' }))
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('nocturne')
    expect(htmlFamily()).toBe('nocturne')
    expect(metaThemeColor()).toBe('#100A15')

    await user.click(screen.getByRole('button', { name: 'Backdrop subtle' }))
    expect(localStorage.getItem(BACKDROP_STORAGE_KEY)).toBe('subtle')
    expect(htmlBackdrop()).toBe('subtle')

    await user.click(screen.getByRole('button', { name: 'Reduce motion' }))
    expect(localStorage.getItem(MOTION_STORAGE_KEY)).toBe('reduced')
    expect(htmlMotion()).toBe('reduced')

    await user.click(screen.getByRole('button', { name: 'Prefer light' }))
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(htmlTheme()).toBe('light')
    expect(htmlColorScheme()).toBe('light')
    expect(metaThemeColor()).toBe('#F5ECE3')

    await user.click(screen.getByRole('button', { name: 'Use ledger' }))
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('ledger')
    expect(htmlFamily()).toBe('ledger')
    expect(metaThemeColor()).toBe('#F3EEE2')

    await user.click(screen.getByRole('button', { name: 'Invalid values' }))
    expect(screen.getByTestId('appearance')).toHaveTextContent('light|light|ledger|subtle|reduced')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('ledger')

    await user.click(screen.getByRole('button', { name: 'Reset appearance' }))
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('light')
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('hifi')
    expect(localStorage.getItem(BACKDROP_STORAGE_KEY)).toBe('full')
    expect(localStorage.getItem(MOTION_STORAGE_KEY)).toBe('full')
    expect(screen.getByTestId('appearance')).toHaveTextContent('light|light|hifi|full|full')
    expect(htmlTheme()).toBe('light')
    expect(htmlFamily()).toBe('hifi')
    expect(htmlBackdrop()).toBe('full')
    expect(htmlMotion()).toBe('full')
    expect(metaThemeColor()).toBe('#DED5BF')
  })

  it('still applies setters for the session when localStorage writes throw', async () => {
    const user = userEvent.setup()
    render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    )
    const setItem = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('quota exceeded')
    })
    await user.click(screen.getByRole('button', { name: 'Prefer dark' }))
    expect(screen.getByTestId('appearance')).toHaveTextContent('dark|dark|hifi|full|full')
    expect(htmlTheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')
    setItem.mockRestore()
  })

  it('restores stored family, backdrop and motion with system mode on mount', () => {
    localStorage.setItem(THEME_STORAGE_KEY, 'system')
    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'nocturne')
    localStorage.setItem(BACKDROP_STORAGE_KEY, 'subtle')
    localStorage.setItem(MOTION_STORAGE_KEY, 'reduced')
    stubMatchMedia(true)
    render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    )
    expect(screen.getByTestId('appearance')).toHaveTextContent(
      'system|dark|nocturne|subtle|reduced',
    )
    expect(htmlTheme()).toBe('dark')
    expect(htmlFamily()).toBe('nocturne')
    expect(htmlBackdrop()).toBe('subtle')
    expect(htmlMotion()).toBe('reduced')
    expect(metaThemeColor()).toBe('#100A15')
  })

  it('follows cross-tab storage events, ignores unrelated keys and resets on clear', async () => {
    render(
      <ThemeProvider>
        <Probe />
      </ThemeProvider>,
    )
    expect(htmlTheme()).toBe('light')

    localStorage.setItem(THEME_STORAGE_KEY, 'dark')
    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'ledger')
    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: THEME_STORAGE_KEY, newValue: 'dark' }))
    })
    await waitFor(() => expect(htmlTheme()).toBe('dark'))
    expect(htmlFamily()).toBe('ledger')
    expect(screen.getByTestId('appearance')).toHaveTextContent('dark|dark|ledger|full|full')
    expect(metaThemeColor()).toBe('#171513')

    // An unrelated storage event must not re-read our keys.
    localStorage.setItem(THEME_STORAGE_KEY, 'light')
    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: 'unrelated', newValue: 'x' }))
    })
    expect(htmlTheme()).toBe('dark')
    expect(screen.getByTestId('appearance')).toHaveTextContent('dark|dark|ledger|full|full')

    localStorage.clear()
    act(() => {
      window.dispatchEvent(new StorageEvent('storage', { key: null }))
    })
    await waitFor(() => expect(htmlTheme()).toBe('light'))
    expect(htmlFamily()).toBe('hifi')
    expect(screen.getByTestId('appearance')).toHaveTextContent('light|light|hifi|full|full')
    expect(metaThemeColor()).toBe('#DED5BF')
  })

  it('resolves system to dark when matchMedia is unavailable', () => {
    vi.stubGlobal('matchMedia', undefined)
    localStorage.setItem(THEME_STORAGE_KEY, 'system')
    renderSelector()

    expect(screen.getByLabelText('Color mode')).toHaveValue('system')
    expect(htmlTheme()).toBe('dark')
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')
  })

  it('keeps one system listener under StrictMode and removes it on unmount', () => {
    const media = stubMatchMedia(false)
    localStorage.setItem(THEME_STORAGE_KEY, 'system')
    const view = render(
      <StrictMode>
        <ThemeProvider>
          <Probe />
        </ThemeProvider>
      </StrictMode>,
    )
    expect(htmlTheme()).toBe('light')
    expect(media.listenerCount()).toBe(1)

    act(() => media.setDark(true))
    expect(htmlTheme()).toBe('dark')

    view.unmount()
    expect(media.listenerCount()).toBe(0)
  })

  it('falls back to standalone state without a provider', () => {
    render(<Probe />)
    expect(screen.getByTestId('appearance')).toHaveTextContent('light|light|hifi|full|full')
    expect(htmlTheme()).toBe('light')
    expect(htmlFamily()).toBe('hifi')
    expect(htmlBackdrop()).toBe('full')
    expect(htmlMotion()).toBe('full')
  })
})
