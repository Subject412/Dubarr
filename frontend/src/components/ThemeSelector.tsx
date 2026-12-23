import { useId } from 'react'
import { Link } from 'react-router-dom'
import {
  THEME_FAMILIES,
  THEME_PREFERENCES,
  useTheme,
  type ThemeFamily,
  type ThemePreference,
} from '../lib/theme'
import { Field, Select } from './ui'

const familyLabels: Record<ThemeFamily, string> = {
  hifi: 'Hi-Fi',
  nocturne: 'Nocturne',
  ledger: 'The Ledger',
}

const preferenceLabels: Record<ThemePreference, string> = {
  light: 'Light',
  dark: 'Dark',
  system: 'System',
}

/**
 * Theme family and color mode for this browser, rendered in the account menu.
 * Client-side only: the preferences live in localStorage so they also cover
 * /login and /setup. Each select is the current value, applied live.
 */
export function ThemeSelector({ onNavigate }: { onNavigate?: () => void } = {}) {
  const familyId = useId()
  const modeId = useId()
  const { preference, setPreference, family, setFamily } = useTheme()

  return (
    <div className="space-y-3">
      <Field
        label="Theme"
        htmlFor={familyId}
        hint="Each theme has light and dark variants."
      >
        <Select
          id={familyId}
          value={family}
          onChange={(event) => setFamily(event.target.value as ThemeFamily)}
        >
          {THEME_FAMILIES.map((option) => (
            <option key={option} value={option}>
              {familyLabels[option]}
            </option>
          ))}
        </Select>
      </Field>
      <Field
        label="Color mode"
        htmlFor={modeId}
        hint="System will use your OS Theme to set Light or Dark mode."
      >
        <Select
          id={modeId}
          value={preference}
          onChange={(event) => setPreference(event.target.value as ThemePreference)}
        >
          {THEME_PREFERENCES.map((option) => (
            <option key={option} value={option}>
              {preferenceLabels[option]}
            </option>
          ))}
        </Select>
      </Field>
      <Link
        to="/settings?section=general"
        onClick={onNavigate}
        className="inline-flex text-xs font-medium text-accent-400 hover:underline"
      >
        Appearance settings
      </Link>
    </div>
  )
}
