/// <reference types="node" />
import { existsSync, readFileSync, readdirSync, statSync } from 'node:fs'
import { dirname, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

const here = dirname(fileURLToPath(import.meta.url))
const THEME_CSS_PATH = resolve(here, '../themes.css')
const FONTS_DIR = resolve(here, '../../public/fonts')
const themeCss = readFileSync(THEME_CSS_PATH, 'utf8')
const themeCssNoComments = themeCss.replace(/\/\*[\s\S]*?\*\//g, '')

type CssBlock = { selector: string; body: string; props: Record<string, string> }

function parseBlocks(css: string): CssBlock[] {
  const blocks: CssBlock[] = []
  let cursor = 0
  while (cursor < css.length) {
    const open = css.indexOf('{', cursor)
    if (open < 0) break
    const selector = css.slice(cursor, open).trim()
    let depth = 1
    let i = open + 1
    while (depth > 0 && i < css.length) {
      if (css[i] === '{') depth += 1
      else if (css[i] === '}') depth -= 1
      i += 1
    }
    const body = css.slice(open + 1, i - 1)
    if (!selector.startsWith('@')) {
      const props: Record<string, string> = {}
      for (const match of body.matchAll(/(--[\w-]+)\s*:\s*([^;]+);/g)) {
        props[match[1]] = match[2].trim()
      }
      blocks.push({ selector, body, props })
    }
    cursor = i
  }
  return blocks
}

const blocks = parseBlocks(themeCssNoComments)
const selectorList = (block: CssBlock) => block.selector.split(',').map((s) => s.trim())
const tokenBlock = (selector: string): Record<string, string> => {
  const block = blocks.find(
    (candidate) =>
      selectorList(candidate).includes(selector) && candidate.props['--color-surface'] !== undefined,
  )
  if (!block) throw new Error(`Missing token block for selector: ${selector}`)
  return block.props
}

const VARIANTS = [
  {
    name: 'Hi-Fi Light',
    selector: "[data-theme-family='hifi'][data-theme='light']",
    expected: {
      'text/bg': 10.84,
      'text/panel': 13.91,
      'secondary/bg': 8.43,
      'muted/bg': 6.78,
      'muted/panel': 8.70,
      'muted/raised': 5.37,
      'accent-text/panel': 8.48,
      'on-accent/accent': 5.54,
      'on-danger/danger': 7.59,
      'success/tint': 8.06,
      'warning/tint': 6.02,
      'danger/tint': 6.98,
      'violet/tint': 6.71,
      'on-glass/glass': 15.62,
      'axis/bg': 9.65,
      'line/bg': 9.93,
      'boundary/bg': 3.65,
    },
  },
  {
    name: 'Hi-Fi Dark',
    selector: "[data-theme-family='hifi'][data-theme='dark']",
    expected: {
      'text/bg': 15.17,
      'text/panel': 13.58,
      'secondary/bg': 12.41,
      'muted/bg': 9.03,
      'muted/panel': 8.08,
      'muted/raised': 6.88,
      'accent-text/panel': 9.55,
      'on-accent/accent': 6.05,
      'on-danger/danger': 5.02,
      'success/tint': 8.30,
      'warning/tint': 7.71,
      'danger/tint': 7.56,
      'violet/tint': 7.77,
      'on-glass/glass': 16.57,
      'axis/bg': 9.86,
      'line/bg': 10.54,
      'boundary/bg': 5.94,
    },
  },
  {
    name: 'Nocturne Dark',
    selector: "[data-theme-family='nocturne'][data-theme='dark']",
    expected: {
      'text/bg': 15.80,
      'text/panel': 14.97,
      'secondary/bg': 12.81,
      'muted/bg': 8.47,
      'muted/panel': 8.02,
      'muted/raised': 7.64,
      'accent-text/panel': 13.34,
      'on-accent/accent': 9.91,
      'on-danger/danger': 8.18,
      'success/tint': 11.79,
      'warning/tint': 6.58,
      'danger/tint': 6.62,
      'violet/tint': 8.89,
      'on-glass/glass': 15.41,
      'axis/bg': 8.26,
      'line/bg': 9.66,
      'boundary/bg': 8.24,
    },
  },
  {
    name: 'Nocturne Light',
    selector: "[data-theme-family='nocturne'][data-theme='light']",
    expected: {
      'text/bg': 14.41,
      'text/panel': 15.41,
      'secondary/bg': 10.00,
      'muted/bg': 5.69,
      'muted/panel': 6.08,
      'muted/raised': 5.14,
      'accent-text/panel': 7.20,
      'on-accent/accent': 8.04,
      'on-danger/danger': 8.04,
      'success/tint': 6.86,
      'warning/tint': 5.26,
      'danger/tint': 7.26,
      'violet/tint': 6.01,
      'on-glass/glass': 15.41,
      'axis/bg': 6.08,
      'line/bg': 8.09,
      'boundary/bg': 5.75,
    },
  },
  {
    name: 'Ledger Light',
    selector: "[data-theme-family='ledger'][data-theme='light']",
    expected: {
      'text/bg': 15.43,
      'text/panel': 13.97,
      'secondary/bg': 8.32,
      'muted/bg': 5.17,
      'muted/panel': 4.68,
      'muted/raised': 4.68,
      'accent-text/panel': 6.50,
      'on-accent/accent': 15.43,
      'on-danger/danger': 5.15,
      'success/tint': 6.89,
      'warning/tint': 14.63,
      'danger/tint': 4.84,
      'violet/tint': 6.14,
      'on-glass/glass': 15.43,
      'axis/bg': 5.17,
      'line/bg': 7.17,
      'boundary/bg': 3.90,
    },
  },
  {
    name: 'Ledger Dark',
    selector: "[data-theme-family='ledger'][data-theme='dark']",
    expected: {
      'text/bg': 14.96,
      'text/panel': 13.75,
      'secondary/bg': 11.63,
      'muted/bg': 8.05,
      'muted/panel': 7.40,
      'muted/raised': 6.71,
      'accent-text/panel': 7.92,
      'on-accent/accent': 13.16,
      'on-danger/danger': 6.19,
      'success/tint': 6.87,
      'warning/tint': 6.31,
      'danger/tint': 6.79,
      'violet/tint': 7.95,
      'on-glass/glass': 15.35,
      'axis/bg': 8.26,
      'line/bg': 8.84,
      'boundary/bg': 6.35,
    },
  },
] as const

type PairKey = keyof (typeof VARIANTS)[number]['expected']

const PAIRS: Record<PairKey, { fg: string; bg: string; min: number }> = {
  'text/bg': { fg: '--color-text', bg: '--color-surface', min: 4.5 },
  'text/panel': { fg: '--color-text', bg: '--color-surface-muted', min: 4.5 },
  'secondary/bg': { fg: '--color-text-secondary', bg: '--color-surface', min: 4.5 },
  'muted/bg': { fg: '--color-text-muted', bg: '--color-surface', min: 4.5 },
  'muted/panel': { fg: '--color-text-muted', bg: '--color-surface-muted', min: 4.5 },
  'muted/raised': { fg: '--color-text-muted', bg: '--color-surface-raised', min: 4.5 },
  'accent-text/panel': { fg: '--color-accent-400', bg: '--color-surface-muted', min: 4.5 },
  'on-accent/accent': { fg: '--color-on-accent', bg: '--color-accent', min: 4.5 },
  'on-danger/danger': { fg: '--color-on-danger', bg: '--color-danger', min: 4.5 },
  'success/tint': { fg: '--status-success-text', bg: '--status-success-bg', min: 4.5 },
  'warning/tint': { fg: '--status-warning-text', bg: '--status-warning-bg', min: 4.5 },
  'danger/tint': { fg: '--status-danger-text', bg: '--status-danger-bg', min: 4.5 },
  'violet/tint': { fg: '--status-violet-text', bg: '--status-violet-bg', min: 4.5 },
  'on-glass/glass': { fg: '--color-on-glass', bg: '--color-glass', min: 4.5 },
  'axis/bg': { fg: '--chart-axis', bg: '--chart-bg', min: 4.5 },
  'line/bg': { fg: '--chart-line', bg: '--chart-bg', min: 3 },
  'boundary/bg': { fg: '--chart-boundary', bg: '--chart-bg', min: 3 },
}

const REQUIRED_TOKENS = [
  '--color-surface',
  '--color-surface-muted',
  '--color-surface-raised',
  '--color-border',
  '--color-border-strong',
  '--color-text',
  '--color-text-secondary',
  '--color-text-muted',
  '--color-text-subtle',
  '--color-accent',
  '--color-on-accent',
  '--color-accent-400',
  '--color-danger',
  '--color-on-danger',
  '--color-glass',
  '--color-on-glass',
  '--color-scrim',
  '--chart-bg',
  '--chart-grid',
  '--chart-axis',
  '--chart-text',
  '--chart-line',
  '--chart-point',
  '--chart-point-stroke',
  '--chart-fit',
  '--chart-boundary',
  '--chart-quality-good',
  '--chart-quality-low',
  '--status-success-text',
  '--status-success-bg',
  '--status-success-border',
  '--status-warning-text',
  '--status-warning-bg',
  '--status-warning-border',
  '--status-danger-text',
  '--status-danger-bg',
  '--status-danger-border',
  '--status-violet-text',
  '--status-violet-bg',
  '--status-violet-border',
  '--radius-sm',
  '--radius-md',
  '--radius-lg',
  '--radius-xl',
  '--radius-2xl',
]

const RAW_SCALE_REMAPS: Record<string, string> = {
  '--color-ink-950': 'var(--color-surface)',
  '--color-ink-900': 'var(--color-surface-muted)',
  '--color-ink-800': 'var(--color-surface-raised)',
  '--color-ink-700': 'var(--color-border)',
  '--color-ink-600': 'var(--color-border-strong)',
  '--color-ink-500': 'var(--color-text-muted)',
  '--color-accent-500': 'var(--color-accent)',
  '--color-accent-300': 'var(--color-accent-400)',
  '--color-zinc-100': 'var(--color-text)',
  '--color-zinc-200': 'var(--color-text)',
  '--color-zinc-300': 'var(--color-text-secondary)',
  '--color-zinc-400': 'var(--color-text-muted)',
  '--color-zinc-500': 'var(--color-text-muted)',
  '--color-zinc-600': 'var(--color-text-subtle)',
  '--color-emerald-200': 'var(--status-success-text)',
  '--color-emerald-300': 'var(--status-success-text)',
  '--color-emerald-700': 'var(--status-success-border)',
  '--color-emerald-800': 'var(--status-success-border)',
  '--color-emerald-900': 'var(--status-success-bg)',
  '--color-emerald-950': 'var(--status-success-bg)',
  '--color-amber-300': 'var(--status-warning-text)',
  '--color-amber-500': 'var(--status-warning-border)',
  '--color-amber-700': 'var(--status-warning-border)',
  '--color-amber-800': 'var(--status-warning-border)',
  '--color-amber-900': 'var(--status-warning-bg)',
  '--color-amber-950': 'var(--status-warning-bg)',
  '--color-red-300': 'var(--status-danger-text)',
  '--color-red-400': 'var(--status-danger-text)',
  '--color-red-600': 'var(--color-danger)',
  '--color-red-700': 'var(--status-danger-border)',
  '--color-red-800': 'var(--status-danger-border)',
  '--color-red-900': 'var(--status-danger-bg)',
  '--color-red-950': 'var(--status-danger-bg)',
  '--color-violet-300': 'var(--status-violet-text)',
  '--color-violet-700': 'var(--status-violet-border)',
  '--color-violet-800': 'var(--status-violet-border)',
  '--color-violet-900': 'var(--status-violet-bg)',
  '--color-violet-950': 'var(--status-violet-bg)',
}

function luminance(hex: string): number {
  const value = hex.replace('#', '')
  const channels = [0, 2, 4].map((offset) => parseInt(value.slice(offset, offset + 2), 16) / 255)
  const linear = channels.map((c) => (c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
  return 0.2126 * linear[0] + 0.7152 * linear[1] + 0.0722 * linear[2]
}

function contrast(fg: string, bg: string): number {
  const a = luminance(fg)
  const b = luminance(bg)
  return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05)
}

const EXPECTED_FONT_FILES = [
  'BricolageGrotesque-normal-latin.woff2',
  'BricolageGrotesque-normal-latin-ext.woff2',
  'DMMono-normal-400-latin.woff2',
  'DMMono-normal-400-latin-ext.woff2',
  'DMMono-normal-500-latin.woff2',
  'DMMono-normal-500-latin-ext.woff2',
  'CormorantGaramond-normal-latin.woff2',
  'CormorantGaramond-normal-latin-ext.woff2',
  'CormorantGaramond-italic-latin.woff2',
  'CormorantGaramond-italic-latin-ext.woff2',
  'Manrope-normal-latin.woff2',
  'Manrope-normal-latin-ext.woff2',
  'Newsreader-normal-latin.woff2',
  'Newsreader-normal-latin-ext.woff2',
  'Newsreader-italic-latin.woff2',
  'Newsreader-italic-latin-ext.woff2',
  'InstrumentSans-normal-latin.woff2',
  'InstrumentSans-normal-latin-ext.woff2',
]

const REQUIRED_HOOKS = [
  'theme-shell',
  'theme-topbar',
  'theme-brand',
  'theme-brand-plate',
  'theme-account-trigger',
  'theme-account-menu',
  'theme-sidebar',
  'theme-settings-chips',
  'theme-nav',
  'theme-nav-group-label',
  'theme-nav-item',
  'theme-nav-icon',
  'theme-nav-icon-ring',
  'theme-nav-chevron',
  'theme-submenu',
  'theme-subnav-item',
  'theme-button',
  'theme-card',
  'theme-input',
  'theme-badge',
  'theme-alert',
  'theme-toggle',
  'theme-page-header',
  'theme-empty',
  'theme-tip',
  'theme-disclosure',
  'theme-menu-panel',
  'theme-popover',
  'theme-drawer',
  'theme-drawer-backdrop',
  'theme-modal',
  'theme-modal-backdrop',
  'theme-dialog-panel',
  'theme-settings-card-grid',
  'theme-settings-card',
  'theme-chart',
  'app-ground',
  'auth-brand',
  'auth-card',
  'auth-stage',
  'theme-page',
]

describe('theme token blocks', () => {
  it('declares Hi-Fi Light on :root and Hi-Fi Dark on [data-theme] as fallbacks', () => {
    const root = tokenBlock(':root')
    const dark = tokenBlock("[data-theme='dark']")
    for (const token of REQUIRED_TOKENS) {
      expect(root[token], `:root ${token}`).toBeTruthy()
      expect(dark[token], `[data-theme='dark'] ${token}`).toBeTruthy()
    }
    expect(root['--color-surface']).toBe('#DED5BF')
    expect(dark['--color-surface']).toBe('#221913')
  })

  it('defines every required token and raw-scale remap in all six variant blocks', () => {
    for (const variant of VARIANTS) {
      const tokens = tokenBlock(variant.selector)
      for (const token of REQUIRED_TOKENS) {
        expect(tokens[token], `${variant.name} ${token}`).toBeTruthy()
      }
      for (const [key, value] of Object.entries(RAW_SCALE_REMAPS)) {
        expect(tokens[key], `${variant.name} ${key}`).toBe(value)
      }
      expect(tokens['--color-scrim']).toMatch(/^rgb\(/)
    }
  })

  it('sets per-family radii on every variant block', () => {
    const expectedRadii: Record<string, string[]> = {
      hifi: ['4px', '6px', '8px', '10px', '16px'],
      nocturne: ['10px', '14px', '18px', '26px', '32px'],
      ledger: ['2px', '2px', '2px', '2px', '2px'],
    }
    for (const variant of VARIANTS) {
      const family = variant.selector.match(/family='(\w+)'/)?.[1] ?? ''
      const tokens = tokenBlock(variant.selector)
      for (const [index, key] of ['--radius-sm', '--radius-md', '--radius-lg', '--radius-xl', '--radius-2xl'].entries()) {
        expect(tokens[key], `${variant.name} ${key}`).toBe(expectedRadii[family][index])
      }
    }
  })
})

describe('theme contrast', () => {
  it('recomputes every documented pair from the CSS hexes and meets AA', () => {
    for (const variant of VARIANTS) {
      const tokens = tokenBlock(variant.selector)
      for (const [pairKey, pair] of Object.entries(PAIRS) as [PairKey, (typeof PAIRS)[PairKey]][]) {
        const fg = tokens[pair.fg]
        const bg = tokens[pair.bg]
        expect(fg, `${variant.name} ${pair.fg}`).toMatch(/^#[0-9A-Fa-f]{6}$/)
        expect(bg, `${variant.name} ${pair.bg}`).toMatch(/^#[0-9A-Fa-f]{6}$/)
        const ratio = contrast(fg, bg)
        expect(Number(ratio.toFixed(2)), `${variant.name} ${pairKey}`).toBe(variant.expected[pairKey])
        expect(ratio, `${variant.name} ${pairKey}`).toBeGreaterThanOrEqual(pair.min)
      }
    }
  })

  it('keeps secondary, subtle, border-strong and chart marks readable across surfaces', () => {
    for (const variant of VARIANTS) {
      const tokens = tokenBlock(variant.selector)
      const ratio = (fg: string, bg: string) => contrast(tokens[fg], tokens[bg])
      // text-secondary ≥ 7.5 on both content surfaces.
      expect(ratio('--color-text-secondary', '--color-surface')).toBeGreaterThanOrEqual(7.5)
      expect(ratio('--color-text-secondary', '--color-surface-muted')).toBeGreaterThanOrEqual(7.5)
      // text-subtle and text on raised surfaces ≥ 4.5.
      for (const surface of ['--color-surface', '--color-surface-muted', '--color-surface-raised']) {
        expect(ratio('--color-text-subtle', surface)).toBeGreaterThanOrEqual(4.5)
        expect(ratio('--color-text', surface)).toBeGreaterThanOrEqual(4.5)
      }
      // border-strong is a graphical boundary: ≥ 3:1 on content surfaces.
      expect(ratio('--color-border-strong', '--color-surface')).toBeGreaterThanOrEqual(3)
      expect(ratio('--color-border-strong', '--color-surface-muted')).toBeGreaterThanOrEqual(3)
      // Chart fit line, point and text.
      expect(ratio('--chart-fit', '--chart-bg')).toBeGreaterThanOrEqual(3)
      expect(ratio('--chart-point', '--chart-bg')).toBeGreaterThanOrEqual(3)
      expect(ratio('--chart-text', '--chart-bg')).toBeGreaterThanOrEqual(4.5)
      // Accent-400 is the second gradient stop behind on-accent primary/nav text.
      expect(ratio('--color-on-accent', '--color-accent-400')).toBeGreaterThanOrEqual(4.5)
    }
  })
})

describe('authored states and backdrop tuning', () => {
  it('keeps accent/danger gradients free of white-mixed stops and defines explicit button hover states', () => {
    expect(themeCssNoComments).not.toMatch(
      /linear-gradient\([^;]*color-mix\(in srgb, var\(--color-accent\) \d+%, #FFFFFF/,
    )
    expect(themeCssNoComments).not.toMatch(
      /linear-gradient\([^;]*color-mix\(in srgb, var\(--color-danger\) \d+%, #FFFFFF/,
    )
    for (const variant of ['primary', 'secondary', 'ghost', 'danger']) {
      expect(themeCssNoComments).toContain(
        `.theme-button[data-variant='${variant}']:hover:not(:disabled)`,
      )
    }
    expect(themeCssNoComments).toContain('.theme-button:focus-visible')
    const hifiGhost = blocks.find(
      (block) =>
        block.selector.includes("html[data-theme-family='hifi'] .theme-button[data-variant='ghost']") &&
        block.selector.includes("html:not([data-theme-family]) .theme-button[data-variant='ghost']"),
    )
    expect(hifiGhost).toBeTruthy()
    expect(hifiGhost?.body).toMatch(/border-color:\s*transparent;/)
    expect(hifiGhost?.body).toMatch(/box-shadow:\s*none;/)
  })

  it('stops subtle glow animations so their 0.3 opacity holds, and caps subtle art at 0.35', () => {
    const subtleGlows = blocks.find(
      (block) =>
        block.selector.includes("html[data-backdrop='subtle'] .theme-backdrop .td-hifi-lamp") &&
        block.selector.includes("html[data-backdrop='subtle'] .theme-backdrop .td-noct-glow"),
    )
    expect(subtleGlows).toBeTruthy()
    expect(subtleGlows?.body).toMatch(/opacity:\s*0\.3;/)
    expect(subtleGlows?.body).toMatch(/animation:\s*none;/)
    expect(themeCssNoComments).not.toMatch(/opacity:\s*0\.36\b/)
    const subtleArt = blocks.find((block) =>
      block.selector.includes("html[data-backdrop='subtle'] .theme-backdrop .td-noct-art"),
    )
    expect(subtleArt?.body).toMatch(/opacity:\s*0\.35;/)
  })

  it('does not shrink Ledger badges and keeps the palette solely in themes.css', () => {
    const ledgerBadge = blocks.find((block) =>
      block.selector.includes("html[data-theme-family='ledger'] .theme-badge"),
    )
    expect(ledgerBadge).toBeTruthy()
    expect(ledgerBadge?.body).not.toMatch(/font-size:/)
    const indexCss = readFileSync(resolve(here, '../index.css'), 'utf8')
    expect(indexCss).not.toContain("[data-theme='light']")
    expect(indexCss).not.toContain("[data-theme='dark'] {")
    expect(indexCss).not.toContain('color-scheme:')
  })
})

describe('self-hosted fonts', () => {
  it('copies all 18 WOFF2 files and the provenance note', () => {
    expect(existsSync(FONTS_DIR)).toBe(true)
    const woff2 = readdirSync(FONTS_DIR).filter((name: string) => name.endsWith('.woff2')).sort()
    expect(woff2).toEqual([...EXPECTED_FONT_FILES].sort())
    for (const file of EXPECTED_FONT_FILES) {
      const path = resolve(FONTS_DIR, file)
      expect(existsSync(path), file).toBe(true)
      expect(statSync(path).size, file).toBeGreaterThan(1000)
    }
    const sources = readFileSync(resolve(FONTS_DIR, 'SOURCES.md'), 'utf8')
    expect(sources).toContain('SIL Open Font License 1.1')
    for (const family of [
      'Bricolage Grotesque',
      'DM Mono',
      'Cormorant Garamond',
      'Manrope',
      'Newsreader',
      'Instrument Sans',
    ]) {
      expect(sources).toContain(family)
    }
  })

  it('declares local @font-face rules only, with the source weights and unicode ranges', () => {
    expect(themeCss).not.toMatch(/https?:\/\//)
    expect(themeCss).not.toMatch(/@import/)
    expect(themeCss).not.toMatch(/url\(\s*["']?data:/)

    const fontFaces = [...themeCssNoComments.matchAll(/@font-face\s*\{([^}]*)\}/g)].map((m) => m[1])
    expect(fontFaces.length).toBeGreaterThanOrEqual(18)

    const files = new Set<string>()
    const weightsByFamily = new Map<string, Set<string>>()
    const stylesByFamily = new Map<string, Set<string>>()
    const rangesByFamily = new Map<string, Set<string>>()

    for (const face of fontFaces) {
      const family = face.match(/font-family:\s*'([^']+)'/)?.[1]
      const weight = face.match(/font-weight:\s*([^;]+);/)?.[1].trim()
      const style = face.match(/font-style:\s*([^;]+);/)?.[1].trim()
      const src = face.match(/src:\s*url\("(\/fonts\/[^"]+\.woff2)"\)\s*format\("woff2"\);/)
      expect(family, face).toBeTruthy()
      expect(weight, face).toBeTruthy()
      expect(style, face).toBeTruthy()
      expect(src, face).toBeTruthy()
      expect(face).toMatch(/font-display:\s*swap;/)
      expect(face).toMatch(/unicode-range:\s*U\+0100-02BA|unicode-range:\s*U\+0000-00FF/)
      if (src?.[1]) files.add(src[1].replace('/fonts/', ''))
      const f = family as string
      if (!weightsByFamily.has(f)) weightsByFamily.set(f, new Set())
      if (!stylesByFamily.has(f)) stylesByFamily.set(f, new Set())
      if (!rangesByFamily.has(f)) rangesByFamily.set(f, new Set())
      weightsByFamily.get(f)?.add(weight as string)
      stylesByFamily.get(f)?.add(style as string)
      const range = face.match(/unicode-range:\s*([^;]+);/)?.[1].trim()
      if (range) rangesByFamily.get(f)?.add(range)
    }

    expect([...files].sort()).toEqual([...EXPECTED_FONT_FILES].sort())
    expect([...weightsByFamily.get('Bricolage Grotesque') ?? []]).toEqual(['200 800'])
    expect([...weightsByFamily.get('DM Mono') ?? []].sort()).toEqual(['400', '500'])
    expect([...weightsByFamily.get('Cormorant Garamond') ?? []].sort()).toEqual(['500', '600'])
    expect([...weightsByFamily.get('Manrope') ?? []]).toEqual(['200 800'])
    expect([...weightsByFamily.get('Newsreader') ?? []]).toEqual(['200 800'])
    expect([...weightsByFamily.get('Instrument Sans') ?? []]).toEqual(['400 700'])
    expect([...stylesByFamily.get('Cormorant Garamond') ?? []].sort()).toEqual(['italic', 'normal'])
    expect([...stylesByFamily.get('Newsreader') ?? []].sort()).toEqual(['italic', 'normal'])
    for (const family of weightsByFamily.keys()) {
      expect(rangesByFamily.get(family)?.size, family).toBe(2)
    }
  })

  it('sets the per-family font stacks and wires them into the app stylesheet', () => {
    for (const family of ['hifi', 'nocturne', 'ledger']) {
      const block = blocks.find((candidate) =>
        selectorList(candidate).includes(`[data-theme-family='${family}']`),
      )
      expect(block, family).toBeTruthy()
      expect(block?.props['--font-sans']).toBeTruthy()
      expect(block?.props['--font-display']).toBeTruthy()
      expect(block?.props['--font-mono']).toBeTruthy()
    }
    const indexCss = readFileSync(resolve(here, '../index.css'), 'utf8')
    for (const token of [
      '--color-on-accent',
      '--color-danger',
      '--color-on-danger',
      '--color-glass',
      '--color-on-glass',
      '--color-scrim',
      '--color-border-strong',
      '--font-sans',
      '--font-display',
      '--font-mono',
    ]) {
      expect(indexCss).toContain(token)
    }
    expect(indexCss).toContain('font-family: var(--font-sans)')
    expect(indexCss).toContain('font-family: var(--font-display)')
    expect(indexCss).not.toContain('"Inter"')
    const mainTsx = readFileSync(resolve(here, '../main.tsx'), 'utf8')
    const indexImport = mainTsx.indexOf("import './index.css'")
    const themesImport = mainTsx.indexOf("import './themes.css'")
    expect(indexImport).toBeGreaterThanOrEqual(0)
    expect(themesImport).toBeGreaterThan(indexImport)
  })
})

describe('theme CSS hooks and behaviours', () => {
  it('styles every shell, navigation, primitive, overlay, settings, chart and auth hook', () => {
    for (const hook of REQUIRED_HOOKS) {
      expect(themeCss, `.${hook}`).toContain(`.${hook}`)
    }
    expect(themeCss).toContain(".theme-button[data-variant='primary']")
    expect(themeCss).toContain(".theme-button[data-variant='danger']")
    expect(themeCss).toContain(".theme-badge[data-tone='success']")
    expect(themeCss).toContain(".theme-alert[data-tone='danger']")
    expect(themeCss).toContain("[aria-current='page']")
    // Ledger numbered editorial rail via CSS counter.
    expect(themeCss).toMatch(/counter-reset:\s*ledger-nav/)
    expect(themeCss).toContain('counter-increment: ledger-nav')
    expect(themeCss).toContain('counter(ledger-nav, decimal-leading-zero)')
    // Nocturne arch corners, Hi-Fi glass/VFD and Ledger double rules.
    expect(themeCss).toContain('120px 120px var(--radius-xl) var(--radius-xl)')
    expect(themeCss).toContain('var(--color-glass)')
    expect(themeCss).toContain('3px double var(--color-border-strong)')
  })

  it('scopes General Settings theme previews to their own family tokens', () => {
    for (const family of ['hifi', 'nocturne', 'ledger']) {
      const block = blocks.find((candidate) =>
        selectorList(candidate).includes(`[data-preview-family='${family}']`),
      )
      expect(block, family).toBeTruthy()
      for (const token of [
        '--pv-bg',
        '--pv-edge',
        '--pv-light-surface',
        '--pv-light-ink',
        '--pv-light-accent',
        '--pv-dark-surface',
        '--pv-dark-ink',
        '--pv-dark-accent',
      ]) {
        expect(block?.props[token], `${family} ${token}`).toBeTruthy()
      }
      expect(block?.props['--pv-light-surface']).not.toBe(block?.props['--pv-dark-surface'])
      expect(block?.body).not.toMatch(/--color-/)
    }
    const previewRules = blocks.filter((block) =>
      /\[data-preview-family|\.pv-/.test(block.selector),
    )
    expect(previewRules.length).toBeGreaterThan(10)
    for (const rule of previewRules) {
      expect(rule.selector).toContain('data-preview-family')
    }
  })

  it('creates the #root stacking context and backdrop visibility modes', () => {
    expect(themeCssNoComments).toMatch(/#root\s*\{[^}]*position:\s*relative;[^}]*z-index:\s*1;/)
    expect(themeCssNoComments).toMatch(
      /\.theme-backdrop\s*\{[^}]*position:\s*fixed;[^}]*inset:\s*0;[^}]*z-index:\s*-1;[^}]*pointer-events:\s*none;/,
    )
    expect(themeCssNoComments).toMatch(
      /html\[data-backdrop='off'\]\s+\.theme-backdrop\s*\{\s*display:\s*none;\s*\}/,
    )
    expect(themeCss).toMatch(/html\[data-backdrop='subtle'\]/)
    for (const family of ['hifi', 'nocturne', 'ledger']) {
      expect(themeCss).toContain(`html[data-theme-family='${family}'] .theme-backdrop`)
    }
    expect(themeCss).toMatch(/html\[data-motion='reduced'\][\s\S]*animation:\s*none\s*!important/)
    expect(themeCss).toMatch(/@media \(prefers-reduced-motion: reduce\)[\s\S]*animation:\s*none\s*!important/)
  })

  it('keeps every backdrop animation at 9 seconds or slower', () => {
    const animations = [...themeCssNoComments.matchAll(/animation\s*:\s*([^;]+);/g)]
      .map((m) => m[1])
      .filter((value) => !/^\s*none\b/.test(value))
    expect(animations.length).toBeGreaterThanOrEqual(4)
    for (const value of animations) {
      const seconds = [...value.matchAll(/(\d+(?:\.\d+)?)s/g)].map((m) => Number(m[1]))
      expect(seconds.length, value).toBeGreaterThan(0)
      for (const duration of seconds) {
        expect(duration, value).toBeGreaterThanOrEqual(9)
      }
    }
  })
})
