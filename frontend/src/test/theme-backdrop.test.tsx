/// <reference types="node" />
import { readFileSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { StrictMode } from 'react'
import { render } from '@testing-library/react'
import { fileURLToPath } from 'node:url'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeBackdrop } from '../components/ThemeBackdrop'
import { ThemeProvider } from '../lib/ThemeProvider'

const here = dirname(fileURLToPath(import.meta.url))
const themeCss = readFileSync(resolve(here, '../themes.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')

const FAMILY_GROUPS = ['.td-hifi', '.td-noct', '.td-ledger'] as const
const ART_LAYERS = [
  '.td-hifi-wood',
  '.td-hifi-cabinet',
  '.td-hifi-metal',
  '.td-hifi-metal-noise',
  '.td-hifi-glass',
  '.td-hifi-lamp',
  '.td-hifi-vignette',
  '.td-noct-art',
  '.td-noct-garden',
  '.td-noct-arch',
  '.td-noct-curtain',
  '.td-noct-chandelier',
  '.td-noct-moons',
  '.td-noct-glow-gold',
  '.td-noct-glow-violet',
  '.td-noct-grain',
  '.td-noct-vignette',
  '.td-ledger-sunburst',
  '.td-ledger-rings',
  '.td-ledger-rays',
  '.td-ledger-soundwave',
  '.td-ledger-bleed-a',
  '.td-ledger-bleed-b',
  '.td-ledger-grain',
  '.td-ledger-vignette',
] as const

beforeEach(() => {
  localStorage.clear()
  document.documentElement.removeAttribute('data-theme')
  document.documentElement.removeAttribute('data-theme-family')
  document.documentElement.removeAttribute('data-backdrop')
  document.documentElement.removeAttribute('data-motion')
  document.documentElement.style.colorScheme = ''
})

describe('ThemeBackdrop', () => {
  it('renders the full decorative layer set, hidden from assistive tech and without remote art', () => {
    const { container } = render(<ThemeBackdrop />)
    const backdrop = container.querySelector('.theme-backdrop')
    expect(backdrop).not.toBeNull()
    expect(backdrop?.getAttribute('aria-hidden')).toBe('true')

    for (const selector of [...FAMILY_GROUPS, ...ART_LAYERS]) {
      expect(container.querySelector(selector), selector).not.toBeNull()
    }

    const svgs = [...container.querySelectorAll('svg')]
    expect(svgs.length).toBeGreaterThanOrEqual(5)
    for (const svg of svgs) {
      expect(svg.getAttribute('aria-hidden')).toBe('true')
      expect(svg.getAttribute('focusable')).toBe('false')
    }
    expect(container.querySelectorAll('style')).toHaveLength(0)
    expect(container.querySelectorAll('img')).toHaveLength(0)
    const markup = container.innerHTML
    expect(markup).not.toMatch(/https?:\/\//)
    expect(markup).not.toContain('xmlns')
    // All three families carry their signature art: woodgrain/filter, curfew garden, sunburst.
    expect(container.querySelectorAll('feTurbulence').length).toBeGreaterThanOrEqual(3)
    expect(container.querySelectorAll('.td-noct-moons > g')).toHaveLength(7)
  })

  it('is mounted once by ThemeProvider after children, even under StrictMode', () => {
    const { container } = render(
      <StrictMode>
        <ThemeProvider>
          <main data-testid="app-child">content</main>
        </ThemeProvider>
      </StrictMode>,
    )
    expect(container.querySelectorAll('.theme-backdrop')).toHaveLength(1)
    expect(container.querySelectorAll('[data-testid="app-child"]')).toHaveLength(1)
    expect(container.lastElementChild?.classList.contains('theme-backdrop')).toBe(true)
    expect(container.lastElementChild?.getAttribute('aria-hidden')).toBe('true')
  })

  it('stays a single backdrop when the family and variant attributes switch', () => {
    const { container } = render(
      <ThemeProvider>
        <div>page</div>
      </ThemeProvider>,
    )
    for (const [family, theme] of [
      ['hifi', 'light'],
      ['hifi', 'dark'],
      ['nocturne', 'light'],
      ['nocturne', 'dark'],
      ['ledger', 'light'],
      ['ledger', 'dark'],
    ] as const) {
      document.documentElement.setAttribute('data-theme-family', family)
      document.documentElement.setAttribute('data-theme', theme)
      expect(container.querySelectorAll('.theme-backdrop')).toHaveLength(1)
      expect(document.documentElement.getAttribute('data-theme-family')).toBe(family)
      expect(document.documentElement.getAttribute('data-theme')).toBe(theme)
    }
  })

  it('gates the visible family art through CSS selectors on html attributes', () => {
    expect(themeCss).toMatch(/\.theme-backdrop\s*>\s*div\s*\{[^}]*display:\s*none;/)
    expect(themeCss).toContain("html[data-theme-family='hifi'] .theme-backdrop .td-hifi")
    expect(themeCss).toContain("html:not([data-theme-family]) .theme-backdrop .td-hifi")
    expect(themeCss).toContain("html[data-theme-family='nocturne'] .theme-backdrop .td-noct")
    expect(themeCss).toContain("html[data-theme-family='ledger'] .theme-backdrop .td-ledger")
    // Light/dark variants carry distinct art variables for each family.
    expect(themeCss).toMatch(/html\[data-theme='dark'\] \.theme-backdrop \.td-hifi/)
    expect(themeCss).toMatch(/html\[data-theme='light'\] \.theme-backdrop \.td-noct/)
    expect(themeCss).toMatch(/html\[data-theme='dark'\] \.theme-backdrop \.td-ledger/)
    // Off hides the art; subtle thins it; reduced motion stops it.
    expect(themeCss).toMatch(/html\[data-backdrop='off'\] \.theme-backdrop\s*\{\s*display:\s*none;/)
    expect(themeCss).toMatch(/html\[data-backdrop='subtle'\] \.theme-backdrop/)
    expect(themeCss).toMatch(/html\[data-motion='reduced'\] \.theme-backdrop/)
    expect(themeCss).toMatch(/@media \(prefers-reduced-motion: reduce\)[\s\S]*\.theme-backdrop/)
    // Fixed behind content inside the #root stacking context, never intercepting clicks.
    expect(themeCss).toMatch(/#root\s*\{[^}]*position:\s*relative;[^}]*z-index:\s*1;/)
    expect(themeCss).toMatch(
      /\.theme-backdrop\s*\{[^}]*position:\s*fixed;[^}]*inset:\s*0;[^}]*z-index:\s*-1;[^}]*overflow:\s*hidden;[^}]*pointer-events:\s*none;/,
    )
  })

  it('keeps Hi-Fi Light content on the light metal faceplate with wood confined to the cabinet frame', () => {
    // Base (light / no attributes) backdrop ground is the champagne-metal faceplate, not dark wood.
    const lightBlock = themeCss.match(/^\.theme-backdrop\s+\.td-hifi\s*\{([^}]*)\}/m)
    expect(lightBlock?.[1]).toMatch(/--td-hifi-ground:\s*#DED5BF\b/i)
    const darkBlock = themeCss.match(/^html\[data-theme='dark'\]\s+\.theme-backdrop\s+\.td-hifi\s*\{([^}]*)\}/m)
    expect(darkBlock?.[1]).toMatch(/--td-hifi-ground:\s*#1B130E\b/i)
    // Full-viewport woodgrain is hidden in light (only cabinet frame border keeps walnut),
    // and restored for Hi-Fi Dark.
    expect(themeCss).toMatch(
      /\.theme-backdrop\s+\.td-hifi-wood\s*\{[^}]*display:\s*none;/,
    )
    expect(themeCss).toMatch(
      /html\[data-theme='dark'\]\s+\.theme-backdrop\s+\.td-hifi-wood\s*\{[^}]*display:\s*block;[^}]*opacity:\s*0\.96;/,
    )
    // The outer cabinet frame still uses walnut variables for its border.
    const cabinet = themeCss.match(/\.theme-backdrop\s+\.td-hifi-cabinet\s*\{([^}]*)\}/)
    expect(cabinet?.[1]).toMatch(/border:\s*22px solid color-mix\(in srgb, var\(--td-hifi-wood\)/)
    // Ink #26221A on #DED5BF is ~10.84:1 (AA/AAA), not the 1.07-1.51:1 of dark wood.
    const lum = (hex: string) => {
      const [r, g, b] = [1, 3, 5].map((i) => {
        const c = parseInt(hex.slice(i, i + 2), 16) / 255
        return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
      })
      return 0.2126 * r + 0.7152 * g + 0.0722 * b
    }
    const ratio = (lum('#DED5BF') + 0.05) / (lum('#26221A') + 0.05)
    expect(ratio).toBeGreaterThanOrEqual(4.5)
  })

  it('renders without console errors or warnings', () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    const warnSpy = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const { unmount } = render(
      <ThemeProvider>
        <div>page</div>
      </ThemeProvider>,
    )
    unmount()
    expect(errorSpy).not.toHaveBeenCalled()
    expect(warnSpy).not.toHaveBeenCalled()
  })
})
