/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { act, fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { BrandMark } from '../components/BrandMark'
import { ThemeProvider } from '../lib/ThemeProvider'
import {
  THEME_FAMILY_STORAGE_KEY,
  THEME_STORAGE_KEY,
  useTheme,
  type ResolvedTheme,
  type ThemeFamily,
} from '../lib/theme'

const here = dirname(fileURLToPath(import.meta.url))
const themeCss = readFileSync(resolve(here, '../themes.css'), 'utf8')

const VARIANTS: Array<{ family: ThemeFamily; resolved: ResolvedTheme }> = [
  { family: 'hifi', resolved: 'light' },
  { family: 'hifi', resolved: 'dark' },
  { family: 'nocturne', resolved: 'light' },
  { family: 'nocturne', resolved: 'dark' },
  { family: 'ledger', resolved: 'light' },
  { family: 'ledger', resolved: 'dark' },
]

function storeVariant(family: ThemeFamily, resolved: ResolvedTheme): void {
  localStorage.setItem(THEME_FAMILY_STORAGE_KEY, family)
  localStorage.setItem(THEME_STORAGE_KEY, resolved)
}

function renderVariant(family: ThemeFamily, resolved: ResolvedTheme) {
  storeVariant(family, resolved)
  return render(
    <ThemeProvider>
      <BrandMark className="probe-mark" />
    </ThemeProvider>,
  )
}

function normalizeIds(markup: string): string {
  return markup.replace(/bm-[a-zA-Z0-9_-]+/g, 'bm-X')
}

function markColorChroma(hex: string): number {
  const value = hex.replace('#', '')
  const channels = [0, 2, 4].map((index) => parseInt(value.slice(index, index + 2), 16))
  return Math.max(...channels) - Math.min(...channels)
}

function relativeLuminance(hex: string): number {
  const value = hex.replace('#', '')
  const channels = [0, 2, 4].map((index) => parseInt(value.slice(index, index + 2), 16) / 255)
  const linear = channels.map((channel) =>
    channel <= 0.03928 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4,
  )
  return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]
}

function contrastRatio(a: string, b: string): number {
  const first = relativeLuminance(a)
  const second = relativeLuminance(b)
  const lighter = Math.max(first, second)
  const darker = Math.min(first, second)
  return (lighter + 0.05) / (darker + 0.05)
}

function cssSurfaceMuted(selector: string): string {
  const css = themeCss.replace(/\/\*[\s\S]*?\*\//g, '')
  let cursor = 0
  while (cursor < css.length) {
    const open = css.indexOf('{', cursor)
    if (open < 0) break
    const selectorText = css.slice(cursor, open).trim()
    let depth = 1
    let index = open + 1
    while (depth > 0 && index < css.length) {
      if (css[index] === '{') depth += 1
      else if (css[index] === '}') depth -= 1
      index += 1
    }
    const selectors = selectorText.split(',').map((part) => part.trim())
    if (selectors.includes(selector)) {
      const body = css.slice(open + 1, index - 1)
      const match = body.match(/--color-surface-muted\s*:\s*(#[0-9a-fA-F]{6})\s*;/)
      if (match) return match[1]
    }
    cursor = index
  }
  throw new Error(`No --color-surface-muted block for ${selector}`)
}

beforeEach(() => {
  localStorage.clear()
  document.documentElement.removeAttribute('data-theme')
  document.documentElement.removeAttribute('data-theme-family')
})

describe('BrandMark variants', () => {
  it.each(VARIANTS)('renders the $family-$resolved mark with decorative attributes', ({ family, resolved }) => {
    const { container } = renderVariant(family, resolved)
    const svg = container.querySelector(`svg[data-brand-mark="${family}-${resolved}"]`)
    expect(svg).not.toBeNull()
    expect(svg).toHaveAttribute('viewBox', '0 0 1024 1024')
    expect(svg).toHaveAttribute('aria-hidden', 'true')
    expect(svg).toHaveAttribute('focusable', 'false')
    expect(svg).toHaveAttribute('class', 'probe-mark')
    expect(svg).not.toHaveAttribute('role')
    expect(svg).not.toHaveAttribute('width')
    expect(svg).not.toHaveAttribute('height')
    expect(svg).not.toHaveAttribute('xmlns')
    expect(svg?.querySelector('title')).toBeNull()
  })

  it('renders six distinct designs', () => {
    const markups = VARIANTS.map(({ family, resolved }) => {
      const { container, unmount } = renderVariant(family, resolved)
      const html = normalizeIds(container.querySelector('svg')?.outerHTML ?? '')
      unmount()
      return html
    })
    expect(new Set(markups).size).toBe(6)
  })

  it.each([
    ['hifi', "'Bricolage Grotesque', system-ui, sans-serif", '800'],
    ['nocturne', "'Cormorant Garamond', Georgia, serif", '700'],
    ['ledger', "'Newsreader', Georgia, serif", '700'],
  ] as const)('sets the %s typography attributes on the arr text', (family, fontFamily, weight) => {
    for (const resolved of ['light', 'dark'] as const) {
      const { container, unmount } = renderVariant(family, resolved)
      const text = Array.from(container.querySelectorAll('text')).find(
        (node) => node.textContent === 'arr',
      )
      expect(text).toBeDefined()
      expect(text).toHaveAttribute('font-family', fontFamily)
      expect(text).toHaveAttribute('font-weight', weight)
      if (family === 'nocturne') expect(text).toHaveAttribute('font-style', 'italic')
      else expect(text).not.toHaveAttribute('font-style')
      unmount()
    }
  })

  it('contains each variant key design colours and markers', () => {
    const expected: Record<string, string[]> = {
      'hifi-light': ['#F2E8CF', '#241C15', '#7A4826', '#FFEAB4', '#F2B84B'],
      'hifi-dark': ['#8A6F55', '#CBB99F', '#A56A3D', '#FFF0C4', '#F2B84B'],
      'nocturne-light': ['#FDF8F0', '#7D2E4F', '#6E2A4C', '#F0D28E', '#331326'],
      'nocturne-dark': ['#3B1A31', '#D8B46C', '#22102B', '#EFD9A8', '#FFF4D4'],
      'ledger-light': ['#FDFAF2', '#F4EDDF', '#E5DBC8', '#4A4336', '#201B15', '#F1E9DA'],
      'ledger-dark': [
        '#3A2B21',
        '#251B14',
        '#110C09',
        '#8F7458',
        '#FFE9B0',
        '#FFA33D',
        '#FF6B1F',
        '#FF9B2E',
        '#EAD5B4',
      ],
    }
    for (const { family, resolved } of VARIANTS) {
      const { container, unmount } = renderVariant(family, resolved)
      const markup = container.querySelector('svg')?.outerHTML ?? ''
      for (const colour of expected[`${family}-${resolved}`]) {
        expect(markup.toUpperCase()).toContain(colour)
      }
      if (family === 'hifi') expect(markup).toContain('pattern')
      if (family === 'nocturne') expect(markup).toContain('A 42 42 0 1 0')
      unmount()
    }
  })

  it('keeps Ledger light paper and ink only, with no colour accent hues', () => {
    const { container } = renderVariant('ledger', 'light')
    const svg = container.querySelector('svg')!
    const markup = svg.outerHTML
    const colors = Array.from(new Set(markup.match(/#[0-9a-fA-F]{6}/g) ?? []))
    expect(colors.length).toBeGreaterThan(5)
    for (const colour of colors) {
      expect(markColorChroma(colour)).toBeLessThanOrEqual(40)
    }
    expect(svg.querySelector('pattern')).not.toBeNull()
    expect(markup).toContain('stroke="#201B15"')
    expect(markup).toContain('fill="url(#')
  })

  it('makes Ledger dark the same geometry, composition and typography burnt', () => {
    const light = renderVariant('ledger', 'light')
    const lightSvg = light.container.querySelector('svg')!
    const lightById = new Map(
      Array.from(lightSvg.querySelectorAll('[id]')).map((node) => [node.id, node]),
    )
    const lightGeometry = ['dOuter', 'dHole', 'tab', 'pulse'].map((suffix) =>
      lightById.get(
        Array.from(lightById.keys()).find((id) => id.endsWith(`-${suffix}`)) ?? '',
      )?.getAttribute('d'),
    )
    const lightText = lightSvg.querySelector('text')!
    const lightTextGeometry = ['x', 'y', 'font-size', 'letter-spacing', 'font-family', 'font-weight'].map(
      (attribute) => lightText.getAttribute(attribute),
    )
    light.unmount()

    const dark = renderVariant('ledger', 'dark')
    const darkSvg = dark.container.querySelector('svg')!
    const darkById = new Map(
      Array.from(darkSvg.querySelectorAll('[id]')).map((node) => [node.id, node]),
    )
    const darkGeometry = ['dOuter', 'dHole', 'tab', 'pulse'].map((suffix) =>
      darkById.get(
        Array.from(darkById.keys()).find((id) => id.endsWith(`-${suffix}`)) ?? '',
      )?.getAttribute('d'),
    )
    expect(darkGeometry).toEqual(lightGeometry)
    expect(lightGeometry.every((value) => typeof value === 'string' && value.length > 20)).toBe(
      true,
    )

    const darkText = darkSvg.querySelector('text')!
    const darkTextGeometry = ['x', 'y', 'font-size', 'letter-spacing', 'font-family', 'font-weight'].map(
      (attribute) => darkText.getAttribute(attribute),
    )
    expect(darkTextGeometry).toEqual(lightTextGeometry)
    expect(darkText).toHaveAttribute('font-family', "'Newsreader', Georgia, serif")
    expect(darkText).toHaveAttribute('font-weight', '700')

    expect(darkSvg.querySelector('mask')).not.toBeNull()
    const filters = Array.from(darkSvg.querySelectorAll('filter'))
    expect(filters.some((filter) => filter.querySelector('feTurbulence'))).toBe(true)
    expect(filters.some((filter) => filter.querySelector('feDisplacementMap'))).toBe(true)
    expect(filters.some((filter) => filter.querySelector('feGaussianBlur'))).toBe(true)
    expect(darkSvg.querySelectorAll('pattern').length).toBeGreaterThanOrEqual(4)
    const markup = darkSvg.outerHTML
    // Ember pulse/end knots, drifting sparks and the glow bed behind torn edges.
    expect(markup).toContain('FF9B3A')
    expect(markup).toContain('FFE7B0')
    expect(markup).toContain('FF6B1F')
    expect(darkSvg.querySelectorAll('ellipse').length).toBeGreaterThan(10)
  })

  it.each(VARIANTS)('contains no style element, style attribute, external reference or image ($family-$resolved)', ({ family, resolved }) => {
    const { container } = renderVariant(family, resolved)
    const svg = container.querySelector('svg')!
    expect(svg.querySelector('style')).toBeNull()
    expect(svg.hasAttribute('style')).toBe(false)
    for (const node of Array.from(svg.querySelectorAll('*'))) {
      expect(node.hasAttribute('style')).toBe(false)
    }
    expect(svg.querySelector('image')).toBeNull()
    const markup = svg.outerHTML
    expect(markup).not.toMatch(/https?:\/\//)
    expect(markup).not.toContain('xlink:href')
    expect(markup).not.toContain('dangerouslySetInnerHTML')
  })

  it('keeps ids and references unique and self-contained for two marks of the same variant', () => {
    storeVariant('ledger', 'dark')
    const { container } = render(
      <ThemeProvider>
        <BrandMark />
        <BrandMark />
      </ThemeProvider>,
    )
    const svgs = Array.from(container.querySelectorAll('svg[data-brand-mark="ledger-dark"]'))
    expect(svgs).toHaveLength(2)

    const allIds = svgs.flatMap((svg) =>
      Array.from(svg.querySelectorAll('[id]')).map((node) => node.id),
    )
    expect(allIds.length).toBeGreaterThan(10)
    expect(new Set(allIds).size).toBe(allIds.length)
    for (const id of allIds) expect(id.startsWith('bm-')).toBe(true)

    for (const svg of svgs) {
      const ids = new Set(Array.from(svg.querySelectorAll('[id]')).map((node) => node.id))
      for (const node of Array.from(svg.querySelectorAll('[href]'))) {
        const href = node.getAttribute('href') ?? ''
        if (href.startsWith('#')) expect(ids.has(href.slice(1))).toBe(true)
      }
      const markup = svg.outerHTML
      for (const match of markup.matchAll(/url\(#([^)]+)\)/g)) {
        expect(ids.has(match[1])).toBe(true)
      }
    }
  })
})

function ThemeProbe() {
  const theme = useTheme()
  return (
    <div>
      <BrandMark />
      <button type="button" onClick={() => theme.setFamily('nocturne')}>
        nocturne
      </button>
      <button type="button" onClick={() => theme.setFamily('ledger')}>
        ledger
      </button>
      <button type="button" onClick={() => theme.setFamily('hifi')}>
        hifi
      </button>
      <button type="button" onClick={() => theme.setPreference('dark')}>
        dark
      </button>
      <button type="button" onClick={() => theme.setPreference('light')}>
        light
      </button>
    </div>
  )
}

describe('BrandMark theme awareness', () => {
  it('switches the mark live as family and colour mode change', () => {
    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'hifi')
    localStorage.setItem(THEME_STORAGE_KEY, 'light')
    const { container } = render(
      <ThemeProvider>
        <ThemeProbe />
      </ThemeProvider>,
    )
    const current = () => container.querySelector('svg[data-brand-mark]')
    expect(current()).toHaveAttribute('data-brand-mark', 'hifi-light')
    const firstMarkup = current()!.outerHTML

    fireEvent.click(screen.getByRole('button', { name: 'nocturne' }))
    expect(current()).toHaveAttribute('data-brand-mark', 'nocturne-light')
    expect(current()!.outerHTML).not.toBe(firstMarkup)

    fireEvent.click(screen.getByRole('button', { name: 'dark' }))
    expect(current()).toHaveAttribute('data-brand-mark', 'nocturne-dark')

    fireEvent.click(screen.getByRole('button', { name: 'light' }))
    fireEvent.click(screen.getByRole('button', { name: 'ledger' }))
    expect(current()).toHaveAttribute('data-brand-mark', 'ledger-light')

    fireEvent.click(screen.getByRole('button', { name: 'dark' }))
    expect(current()).toHaveAttribute('data-brand-mark', 'ledger-dark')

    fireEvent.click(screen.getByRole('button', { name: 'hifi' }))
    expect(current()).toHaveAttribute('data-brand-mark', 'hifi-dark')
  })

  it('follows system mode through the resolved theme', () => {
    const query = {
      matches: true,
      media: '(prefers-color-scheme: dark)',
      onchange: null,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      addListener: vi.fn(),
      removeListener: vi.fn(),
      dispatchEvent: vi.fn(() => false),
    }
    vi.stubGlobal('matchMedia', vi.fn(() => query))
    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'ledger')
    localStorage.setItem(THEME_STORAGE_KEY, 'system')
    const { container } = render(
      <ThemeProvider>
        <BrandMark />
      </ThemeProvider>,
    )
    expect(container.querySelector('svg[data-brand-mark]')).toHaveAttribute(
      'data-brand-mark',
      'ledger-dark',
    )
  })

  it('renders hifi-light standalone without a provider, and on invalid or cleared storage', () => {
    const standalone = render(<BrandMark />)
    expect(standalone.container.querySelector('svg[data-brand-mark]')).toHaveAttribute(
      'data-brand-mark',
      'hifi-light',
    )
    standalone.unmount()

    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'brutalist')
    localStorage.setItem(THEME_STORAGE_KEY, 'sepia')
    const invalid = render(
      <ThemeProvider>
        <BrandMark />
      </ThemeProvider>,
    )
    expect(invalid.container.querySelector('svg[data-brand-mark]')).toHaveAttribute(
      'data-brand-mark',
      'hifi-light',
    )
    invalid.unmount()

    localStorage.clear()
    const cleared = render(
      <ThemeProvider>
        <BrandMark />
      </ThemeProvider>,
    )
    expect(cleared.container.querySelector('svg[data-brand-mark]')).toHaveAttribute(
      'data-brand-mark',
      'hifi-light',
    )
  })

  it('updates when the OS colour scheme changes in system mode', () => {
    const listeners = new Set<(event: { matches: boolean }) => void>()
    const query = {
      matches: false,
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
    localStorage.setItem(THEME_FAMILY_STORAGE_KEY, 'nocturne')
    localStorage.setItem(THEME_STORAGE_KEY, 'system')
    const { container } = render(
      <ThemeProvider>
        <BrandMark />
      </ThemeProvider>,
    )
    expect(container.querySelector('svg[data-brand-mark]')).toHaveAttribute(
      'data-brand-mark',
      'nocturne-light',
    )
    act(() => {
      query.matches = true
      listeners.forEach((listener) => listener({ matches: true }))
    })
    expect(container.querySelector('svg[data-brand-mark]')).toHaveAttribute(
      'data-brand-mark',
      'nocturne-dark',
    )
  })
})

describe('BrandMark contrast against the brand plate', () => {
  const cases: Array<{
    family: ThemeFamily
    resolved: ResolvedTheme
    selector: string
    boundary: string
  }> = [
    {
      family: 'hifi',
      resolved: 'light',
      selector: "[data-theme-family='hifi'][data-theme='light']",
      boundary: '#241C15',
    },
    {
      family: 'hifi',
      resolved: 'dark',
      selector: "[data-theme-family='hifi'][data-theme='dark']",
      boundary: '#CBB99F',
    },
    {
      family: 'nocturne',
      resolved: 'light',
      selector: "[data-theme-family='nocturne'][data-theme='light']",
      boundary: '#7D2E4F',
    },
    {
      family: 'nocturne',
      resolved: 'dark',
      selector: "[data-theme-family='nocturne'][data-theme='dark']",
      boundary: '#D8B46C',
    },
    {
      family: 'ledger',
      resolved: 'light',
      selector: "[data-theme-family='ledger'][data-theme='light']",
      boundary: '#201B15',
    },
    {
      family: 'ledger',
      resolved: 'dark',
      selector: "[data-theme-family='ledger'][data-theme='dark']",
      boundary: '#8F7458',
    },
  ]

  it.each(cases)(
    'clears 3:1 for $family-$resolved against --color-surface-muted',
    ({ family, resolved, selector, boundary }) => {
      const plate = cssSurfaceMuted(selector)
      expect(contrastRatio(plate, boundary)).toBeGreaterThanOrEqual(3)
      const { container } = renderVariant(family, resolved)
      const markup = (container.querySelector('svg')?.outerHTML ?? '').toUpperCase()
      expect(markup).toContain(boundary)
    },
  )
})
