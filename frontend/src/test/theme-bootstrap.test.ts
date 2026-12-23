import { beforeEach, describe, expect, it, vi } from 'vitest'
import indexHtml from '../../index.html?raw'

const bootstrapScript = extractInlineScripts(indexHtml)[0]

function extractInlineScripts(html: string): string[] {
  const scripts: string[] = []
  const pattern = /<script\b([^>]*)>([\s\S]*?)<\/script>/gi
  let match: RegExpExecArray | null
  while ((match = pattern.exec(html)) !== null) {
    if (!/\bsrc\s*=/.test(match[1])) scripts.push(match[2])
  }
  return scripts
}

type Listener = (event: { matches: boolean }) => void

type FakeMediaQuery = {
  matches: boolean
  media: string
  dispatchEvent: () => boolean
  addEventListener?: (type: string, listener: Listener) => void
  removeEventListener?: (type: string, listener: Listener) => void
  addListener?: (listener: Listener) => void
  removeListener?: (listener: Listener) => void
}

function stubMatchMedia(initialDark: boolean, options?: { legacy?: boolean }) {
  const listeners = new Set<Listener>()
  const query: FakeMediaQuery = {
    matches: initialDark,
    media: '(prefers-color-scheme: dark)',
    dispatchEvent: () => false,
  }
  if (options?.legacy) {
    query.addListener = (listener: Listener) => {
      listeners.add(listener)
    }
    query.removeListener = (listener: Listener) => {
      listeners.delete(listener)
    }
  } else {
    query.addEventListener = (_: string, listener: Listener) => {
      listeners.add(listener)
    }
    query.removeEventListener = (_: string, listener: Listener) => {
      listeners.delete(listener)
    }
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

function runBootstrap() {
  new Function(bootstrapScript)()
}

function htmlTheme() {
  return document.documentElement.dataset.theme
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

function htmlColorScheme() {
  return document.documentElement.style.colorScheme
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
  vi.stubGlobal('matchMedia', undefined)
})

describe('pre-paint appearance bootstrap', () => {
  it('ships exactly one inline script with no external or dynamic code', () => {
    const scripts = extractInlineScripts(indexHtml)
    expect(scripts).toHaveLength(1)
    expect(scripts[0]).not.toMatch(/\beval\s*\(/)
    expect(scripts[0]).not.toMatch(/\bFunction\s*\(/)
    expect(indexHtml).toContain('<meta name="theme-color" content="#DED5BF" />')
    expect(indexHtml).toContain('<script type="module" src="/src/main.tsx"></script>')
  })

  it('applies the default light Hi-Fi full appearance with empty storage', () => {
    runBootstrap()

    expect(htmlTheme()).toBe('light')
    expect(htmlFamily()).toBe('hifi')
    expect(htmlBackdrop()).toBe('full')
    expect(htmlMotion()).toBe('full')
    expect(htmlColorScheme()).toBe('light')
    expect(metaThemeColor()).toBe('#DED5BF')
  })

  it('applies stored values and variant theme-color before first paint', () => {
    localStorage.setItem('dubarr.theme', 'dark')
    localStorage.setItem('dubarr.theme.family', 'nocturne')
    localStorage.setItem('dubarr.ui.backdrop', 'subtle')
    localStorage.setItem('dubarr.ui.motion', 'reduced')

    runBootstrap()

    expect(htmlTheme()).toBe('dark')
    expect(htmlFamily()).toBe('nocturne')
    expect(htmlBackdrop()).toBe('subtle')
    expect(htmlMotion()).toBe('reduced')
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#100A15')
  })

  it('falls back to defaults for invalid stored values', () => {
    localStorage.setItem('dubarr.theme', 'sepia')
    localStorage.setItem('dubarr.theme.family', 'brutalist')
    localStorage.setItem('dubarr.ui.backdrop', 'lots')
    localStorage.setItem('dubarr.ui.motion', 'warp')

    runBootstrap()

    expect(htmlTheme()).toBe('light')
    expect(htmlFamily()).toBe('hifi')
    expect(htmlBackdrop()).toBe('full')
    expect(htmlMotion()).toBe('full')
    expect(htmlColorScheme()).toBe('light')
    expect(metaThemeColor()).toBe('#DED5BF')
  })

  it('resolves system mode against the OS and follows live changes', () => {
    localStorage.setItem('dubarr.theme', 'system')
    const media = stubMatchMedia(true)

    runBootstrap()
    expect(htmlTheme()).toBe('dark')
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')
    expect(media.listenerCount()).toBe(1)

    media.setDark(false)
    expect(htmlTheme()).toBe('light')
    expect(htmlColorScheme()).toBe('light')
    expect(metaThemeColor()).toBe('#DED5BF')

    media.setDark(true)
    expect(htmlTheme()).toBe('dark')
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')
  })

  it('falls back to addListener when addEventListener is absent', () => {
    localStorage.setItem('dubarr.theme', 'system')
    const media = stubMatchMedia(false, { legacy: true })

    runBootstrap()
    expect(htmlTheme()).toBe('light')
    expect(media.listenerCount()).toBe(1)

    media.setDark(true)
    expect(htmlTheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')
  })

  it('resolves system to dark when matchMedia is missing', () => {
    localStorage.setItem('dubarr.theme', 'system')

    runBootstrap()

    expect(htmlTheme()).toBe('dark')
    expect(htmlColorScheme()).toBe('dark')
    expect(metaThemeColor()).toBe('#221913')
  })

  it('does not subscribe to OS changes unless mode is system', () => {
    const media = stubMatchMedia(true)
    localStorage.setItem('dubarr.theme', 'light')

    runBootstrap()

    expect(media.listenerCount()).toBe(0)
    expect(htmlTheme()).toBe('light')
  })

  it('still applies defaults when storage access throws', () => {
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('storage blocked')
    })
    // Dirty the document to prove the bootstrap rewrites the defaults.
    document.documentElement.setAttribute('data-theme', 'dark')
    document.documentElement.setAttribute('data-theme-family', 'ledger')

    runBootstrap()

    expect(htmlTheme()).toBe('light')
    expect(htmlFamily()).toBe('hifi')
    expect(htmlBackdrop()).toBe('full')
    expect(htmlMotion()).toBe('full')
    expect(htmlColorScheme()).toBe('light')
    expect(metaThemeColor()).toBe('#DED5BF')
  })
})
