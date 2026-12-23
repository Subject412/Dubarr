import { createContext, useCallback, useContext, useEffect, useState } from 'react'

/**
 * Appearance is a per-browser presentation setting, not appliance config: it
 * must apply to /login and /setup before any authenticated settings fetch
 * (ADR-0003 keeps app config on the server, this is deliberately client-only).
 * This module is the single appearance store: theme mode, family, backdrop and
 * motion.
 */
export type ThemePreference = 'light' | 'dark' | 'system'
export type ResolvedTheme = 'light' | 'dark'
export type ThemeFamily = 'hifi' | 'nocturne' | 'ledger'
export type BackdropLevel = 'full' | 'subtle' | 'off'
export type MotionPreference = 'full' | 'reduced'

export const THEME_STORAGE_KEY = 'dubarr.theme'
export const THEME_FAMILY_STORAGE_KEY = 'dubarr.theme.family'
export const BACKDROP_STORAGE_KEY = 'dubarr.ui.backdrop'
export const MOTION_STORAGE_KEY = 'dubarr.ui.motion'

export const DEFAULT_THEME: ThemePreference = 'light'
export const DEFAULT_THEME_FAMILY: ThemeFamily = 'hifi'
export const DEFAULT_BACKDROP: BackdropLevel = 'full'
export const DEFAULT_MOTION: MotionPreference = 'full'

export const THEME_PREFERENCES: readonly ThemePreference[] = ['light', 'dark', 'system']
export const THEME_FAMILIES: readonly ThemeFamily[] = ['hifi', 'nocturne', 'ledger']
export const BACKDROP_LEVELS: readonly BackdropLevel[] = ['full', 'subtle', 'off']
export const MOTION_PREFERENCES: readonly MotionPreference[] = ['full', 'reduced']

export type ThemeState = {
  preference: ThemePreference
  resolved: ResolvedTheme
  family: ThemeFamily
  backdrop: BackdropLevel
  motion: MotionPreference
  setPreference: (next: ThemePreference) => void
  setFamily: (next: ThemeFamily) => void
  setBackdrop: (next: BackdropLevel) => void
  setMotion: (next: MotionPreference) => void
  resetAppearance: () => void
}

export type AppearanceSnapshot = {
  preference: ThemePreference
  resolved: ResolvedTheme
  family: ThemeFamily
  backdrop: BackdropLevel
  motion: MotionPreference
}

type StoredAppearance = {
  preference: ThemePreference
  family: ThemeFamily
  backdrop: BackdropLevel
  motion: MotionPreference
}

const APPEARANCE_KEYS: readonly string[] = [
  THEME_STORAGE_KEY,
  THEME_FAMILY_STORAGE_KEY,
  BACKDROP_STORAGE_KEY,
  MOTION_STORAGE_KEY,
]

const THEME_COLORS: Record<ThemeFamily, Record<ResolvedTheme, string>> = {
  hifi: { light: '#DED5BF', dark: '#221913' },
  nocturne: { light: '#F5ECE3', dark: '#100A15' },
  ledger: { light: '#F3EEE2', dark: '#171513' },
}

function isThemePreference(value: unknown): value is ThemePreference {
  return value === 'light' || value === 'dark' || value === 'system'
}

function isResolvedTheme(value: unknown): value is ResolvedTheme {
  return value === 'light' || value === 'dark'
}

function isThemeFamily(value: unknown): value is ThemeFamily {
  return value === 'hifi' || value === 'nocturne' || value === 'ledger'
}

function isBackdropLevel(value: unknown): value is BackdropLevel {
  return value === 'full' || value === 'subtle' || value === 'off'
}

function isMotionPreference(value: unknown): value is MotionPreference {
  return value === 'full' || value === 'reduced'
}

/** localStorage can throw (privacy mode, disabled storage) — never break boot. */
function storage(): Storage | null {
  try {
    return typeof window === 'undefined' ? null : window.localStorage
  } catch {
    return null
  }
}

function readStoredValue(key: string): string | null {
  try {
    return storage()?.getItem(key) ?? null
  } catch {
    return null
  }
}

function writeStoredValue(key: string, value: string): void {
  try {
    storage()?.setItem(key, value)
  } catch {
    // A blocked storage must not stop the selection from applying this session.
  }
}

export function readStoredAppearance(): {
  preference: ThemePreference
  family: ThemeFamily
  backdrop: BackdropLevel
  motion: MotionPreference
} {
  const preference = readStoredValue(THEME_STORAGE_KEY)
  const family = readStoredValue(THEME_FAMILY_STORAGE_KEY)
  const backdrop = readStoredValue(BACKDROP_STORAGE_KEY)
  const motion = readStoredValue(MOTION_STORAGE_KEY)
  return {
    preference: isThemePreference(preference) ? preference : DEFAULT_THEME,
    family: isThemeFamily(family) ? family : DEFAULT_THEME_FAMILY,
    backdrop: isBackdropLevel(backdrop) ? backdrop : DEFAULT_BACKDROP,
    motion: isMotionPreference(motion) ? motion : DEFAULT_MOTION,
  }
}

/** Dark when the OS prefers dark or when matchMedia is unavailable (the default). */
export function prefersDark(): boolean {
  try {
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return true
    return window.matchMedia('(prefers-color-scheme: dark)').matches
  } catch {
    return true
  }
}

export function resolveTheme(
  preference: ThemePreference,
  systemDark = prefersDark(),
): ResolvedTheme {
  if (preference === 'system') return systemDark ? 'dark' : 'light'
  return preference === 'dark' ? 'dark' : 'light'
}

/** The single place that writes the appearance to the document. */
export function applyAppearance(
  snapshot: Pick<AppearanceSnapshot, 'resolved' | 'family' | 'backdrop' | 'motion'>,
): void {
  if (typeof document === 'undefined') return
  const resolved = isResolvedTheme(snapshot.resolved) ? snapshot.resolved : 'light'
  const family = isThemeFamily(snapshot.family) ? snapshot.family : DEFAULT_THEME_FAMILY
  const backdrop = isBackdropLevel(snapshot.backdrop) ? snapshot.backdrop : DEFAULT_BACKDROP
  const motion = isMotionPreference(snapshot.motion) ? snapshot.motion : DEFAULT_MOTION
  const root = document.documentElement
  root.setAttribute('data-theme', resolved)
  root.setAttribute('data-theme-family', family)
  root.setAttribute('data-backdrop', backdrop)
  root.setAttribute('data-motion', motion)
  // Mirror data-theme so native controls and scrollbars match the palette.
  root.style.colorScheme = resolved
  let meta = document.querySelector('meta[name="theme-color"]')
  if (!meta) {
    meta = document.createElement('meta')
    meta.setAttribute('name', 'theme-color')
    const head = document.head ?? document.documentElement
    head.appendChild(meta)
  }
  meta.setAttribute('content', THEME_COLORS[family][resolved])
}

export const ThemeContext = createContext<ThemeState | null>(null)

/**
 * Appearance state shared by ThemeProvider and detached consumers. `track`
 * gates the document write and listeners so a fallback hook mounted next to a
 * provider cannot fight it for <html>.
 */
export function useThemeState(track: boolean): ThemeState {
  const [appearance, setAppearance] = useState<StoredAppearance>(readStoredAppearance)
  const [systemDark, setSystemDark] = useState<boolean>(prefersDark)
  const { preference, family, backdrop, motion } = appearance
  const resolved = resolveTheme(preference, systemDark)

  // oxlint-disable react/set-state-in-effect
  useEffect(() => {
    if (track) applyAppearance({ resolved, family, backdrop, motion })
  }, [track, resolved, family, backdrop, motion])
  // oxlint-enable react/set-state-in-effect

  useEffect(() => {
    if (!track || preference !== 'system') return
    if (typeof window === 'undefined' || typeof window.matchMedia !== 'function') return
    const query = window.matchMedia('(prefers-color-scheme: dark)')
    const onChange = (event: MediaQueryListEvent) => setSystemDark(event.matches)
    query.addEventListener('change', onChange)
    return () => query.removeEventListener('change', onChange)
  }, [track, preference])

  useEffect(() => {
    if (!track || typeof window === 'undefined') return
    const onStorage = (event: StorageEvent) => {
      if (event.key !== null && !APPEARANCE_KEYS.includes(event.key)) return
      const next = readStoredAppearance()
      setAppearance(next)
      if (next.preference === 'system') setSystemDark(prefersDark())
    }
    window.addEventListener('storage', onStorage)
    return () => window.removeEventListener('storage', onStorage)
  }, [track])

  const setPreference = useCallback((next: ThemePreference) => {
    if (!isThemePreference(next)) return
    writeStoredValue(THEME_STORAGE_KEY, next)
    if (next === 'system') setSystemDark(prefersDark())
    setAppearance((prev) => ({ ...prev, preference: next }))
  }, [])

  const setFamily = useCallback((next: ThemeFamily) => {
    if (!isThemeFamily(next)) return
    writeStoredValue(THEME_FAMILY_STORAGE_KEY, next)
    setAppearance((prev) => ({ ...prev, family: next }))
  }, [])

  const setBackdrop = useCallback((next: BackdropLevel) => {
    if (!isBackdropLevel(next)) return
    writeStoredValue(BACKDROP_STORAGE_KEY, next)
    setAppearance((prev) => ({ ...prev, backdrop: next }))
  }, [])

  const setMotion = useCallback((next: MotionPreference) => {
    if (!isMotionPreference(next)) return
    writeStoredValue(MOTION_STORAGE_KEY, next)
    setAppearance((prev) => ({ ...prev, motion: next }))
  }, [])

  const resetAppearance = useCallback(() => {
    writeStoredValue(THEME_STORAGE_KEY, DEFAULT_THEME)
    writeStoredValue(THEME_FAMILY_STORAGE_KEY, DEFAULT_THEME_FAMILY)
    writeStoredValue(BACKDROP_STORAGE_KEY, DEFAULT_BACKDROP)
    writeStoredValue(MOTION_STORAGE_KEY, DEFAULT_MOTION)
    setSystemDark(prefersDark())
    setAppearance({
      preference: DEFAULT_THEME,
      family: DEFAULT_THEME_FAMILY,
      backdrop: DEFAULT_BACKDROP,
      motion: DEFAULT_MOTION,
    })
  }, [])

  return {
    preference,
    resolved,
    family,
    backdrop,
    motion,
    setPreference,
    setFamily,
    setBackdrop,
    setMotion,
    resetAppearance,
  }
}

/**
 * Leaf components rendered without the shell (e.g. a page mounted directly in
 * a test) still get a working appearance hook instead of throwing.
 */
export function useTheme(): ThemeState {
  const context = useContext(ThemeContext)
  const standalone = useThemeState(context === null)
  return context ?? standalone
}
