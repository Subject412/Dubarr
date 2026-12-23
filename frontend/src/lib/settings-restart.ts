import type { SettingsEnvelope } from './api'
import { SETTINGS_LABELS, settingsFieldLabel } from './settings-diff'
import type { SettingsSectionKey } from './settings-sections'

/**
 * Labels for a pending-restart list. The backend owns the key vocabulary;
 * known keys use the registered field label so the notice reads like the form,
 * and anything unknown falls back to a humanised key.
 */
export function restartRequiredLabels(keys: string[]): string[] {
  return keys.map((key) => {
    const dot = key.lastIndexOf('.')
    if (dot <= 0 || dot === key.length - 1) return humanizeKey(key)
    const section = key.slice(0, dot)
    const path = key.slice(dot + 1)
    if (!(section in SETTINGS_LABELS)) return humanizeKey(key)
    return settingsFieldLabel(section as SettingsSectionKey, path)
  })
}

function humanizeKey(key: string): string {
  const words = key.split(/[._]+/).filter(Boolean)
  if (words.length === 0) return key
  const [first, ...rest] = words
  return [first.charAt(0).toUpperCase() + first.slice(1), ...rest].join(' ')
}

function fieldValue(settings: Record<string, unknown> | undefined, key: string): unknown {
  if (!settings) return undefined
  const dot = key.lastIndexOf('.')
  if (dot <= 0 || dot === key.length - 1) return undefined
  const section = settings[key.slice(0, dot)]
  if (!section || typeof section !== 'object' || Array.isArray(section)) return undefined
  return (section as Record<string, unknown>)[key.slice(dot + 1)]
}

function valuesEqual(left: unknown, right: unknown): boolean {
  if (Object.is(left, right)) return true
  if (
    typeof left === 'object' &&
    left !== null &&
    typeof right === 'object' &&
    right !== null
  ) {
    try {
      return JSON.stringify(left) === JSON.stringify(right)
    } catch {
      return false
    }
  }
  return false
}

/**
 * The keys that should open the restart popout after a save. A pending key is
 * newly interesting when it was not pending before, or when its saved value
 * changed since the previous envelope. An unrelated live save while a restart
 * is already pending changes neither and stays quiet.
 */
export function newlyPendingRestart(
  previous: SettingsEnvelope | undefined,
  next: SettingsEnvelope,
): string[] {
  const previousKeys = new Set(previous?.restart_required ?? [])
  return (next.restart_required ?? []).filter((key) => {
    if (!previousKeys.has(key)) return true
    return !valuesEqual(
      fieldValue(previous?.settings, key),
      fieldValue(next.settings, key),
    )
  })
}
