import { useId } from 'react'
import { cn } from '../lib/cn'
import { helpIdFor } from '../lib/help-id'
import { settingsFieldTargetId } from '../lib/settings-search'
import { settingsHelp } from '../lib/settings-help'
import {
  BACKDROP_LEVELS,
  MOTION_PREFERENCES,
  THEME_PREFERENCES,
  useTheme,
  type BackdropLevel,
  type MotionPreference,
  type ThemeFamily,
  type ThemePreference,
} from '../lib/theme'
import { Button, InfoTip } from './ui'

const FAMILY_OPTIONS: ReadonlyArray<{
  value: ThemeFamily
  title: string
  description: string
  isDefault?: boolean
}> = [
  {
    value: 'hifi',
    title: 'Hi-Fi',
    description: 'Brushed metal and walnut receiver with a warm VFD readout.',
    isDefault: true,
  },
  {
    value: 'nocturne',
    title: 'Nocturne',
    description: 'Velvet salon arches, moons and gold trim.',
  },
  {
    value: 'ledger',
    title: 'The Ledger',
    description: 'Warm newsprint with editorial rules and a vermilion mark.',
  },
]

const COLOR_MODE_LABELS: Record<ThemePreference, string> = {
  light: 'Light',
  dark: 'Dark',
  system: 'System',
}

const BACKDROP_LABELS: Record<BackdropLevel, string> = {
  full: 'Full',
  subtle: 'Subtle',
  off: 'Off',
}

const MOTION_LABELS: Record<MotionPreference, string> = {
  full: 'Full',
  reduced: 'Reduced',
}

const PREVIEW_FAMILY_LABELS: Record<ThemeFamily, string> = {
  hifi: 'Hi-Fi',
  nocturne: 'Nocturne',
  ledger: 'The Ledger',
}

/**
 * Decorative light/dark palette chips for one family. The enclosing preview
 * carries data-preview-family, which supplies the --pv-* tokens in themes.css;
 * nothing here reads the active theme's --color-* palette.
 */
function PaletteSwatches({ family }: { family: ThemeFamily }) {
  const label = PREVIEW_FAMILY_LABELS[family]
  return (
    <span
      className="pv-swatches flex items-center gap-1"
      data-preview-swatches={family}
      title={`${label} light and dark palettes`}
    >
      <span className="sr-only">{label} light and dark palette swatches</span>
      <span className="pv-swatch-group" data-palette="light" title={`${label} light palette`}>
        <span className="pv-swatch pv-swatch-light-surface" />
        <span className="pv-swatch pv-swatch-light-ink" />
        <span className="pv-swatch pv-swatch-light-accent" />
      </span>
      <span className="pv-swatch-group" data-palette="dark" title={`${label} dark palette`}>
        <span className="pv-swatch pv-swatch-dark-surface" />
        <span className="pv-swatch pv-swatch-dark-ink" />
        <span className="pv-swatch pv-swatch-dark-accent" />
      </span>
    </span>
  )
}

function HifiPreview() {
  return (
    <div
      aria-hidden="true"
      data-preview-family="hifi"
      className="pv-preview pv-hifi pointer-events-none relative flex h-24 flex-col justify-between overflow-hidden rounded-lg p-2"
    >
      {/* Walnut cabinet behind a brushed champagne-metal faceplate, glass VFD well and LEDs. */}
      <div className="pv-hifi-faceplate relative flex h-14 items-center gap-2 rounded-md px-2">
        <span className="flex shrink-0 flex-col gap-0.5">
          <span className="pv-hifi-led pv-hifi-led-green h-1.5 w-1.5 rounded-full" />
          <span className="pv-hifi-led pv-hifi-led-amber h-1.5 w-1.5 rounded-full" />
          <span className="pv-hifi-led pv-hifi-led-red h-1.5 w-1.5 rounded-full" />
        </span>
        <span className="pv-hifi-glass flex h-7 flex-1 items-center justify-center gap-1 rounded-sm px-1.5">
          <span className="pv-hifi-vfd h-2 w-1 rounded-sm" />
          <span className="pv-hifi-vfd h-3.5 w-1 rounded-sm" />
          <span className="pv-hifi-vfd h-1.5 w-1 rounded-sm" />
          <span className="pv-hifi-vfd h-4 w-1 rounded-sm" />
          <span className="pv-hifi-vfd h-2.5 w-1 rounded-sm" />
        </span>
        <span className="pv-hifi-knob h-5 w-5 shrink-0 rounded-full border-2" />
      </div>
      <div className="relative flex items-center justify-between gap-2">
        <PaletteSwatches family="hifi" />
        <span className="pv-hifi-drawer h-1 w-12 shrink-0 rounded-full" />
      </div>
    </div>
  )
}

function NocturnePreview() {
  return (
    <div
      aria-hidden="true"
      data-preview-family="nocturne"
      className="pv-preview pv-nocturne pointer-events-none relative flex h-24 items-center justify-center overflow-hidden rounded-lg"
    >
      {/* Velvet curtains, moon-gate arches, gold crescent ring and a small star. */}
      <span className="pv-noct-velvet pv-noct-velvet-left" />
      <span className="pv-noct-velvet pv-noct-velvet-right" />
      <div className="pv-noct-arch-outer absolute bottom-0 left-1/2 h-16 w-28 -translate-x-1/2 rounded-t-full border" />
      <div className="pv-noct-arch-inner absolute bottom-0 left-1/2 h-10 w-16 -translate-x-1/2 rounded-t-full border" />
      <div className="pv-noct-ring relative z-10 -mt-2 flex h-10 w-10 items-center justify-center rounded-full border-2">
        <span className="pv-noct-moon h-4 w-4 rounded-full" />
        <span className="pv-noct-moon-cut absolute right-1.5 top-1.5 h-4 w-4 rounded-full" />
      </div>
      <span className="pv-noct-star absolute right-4 top-3 h-2 w-2 rounded-full border" />
      <span className="absolute bottom-1.5 left-2 z-10">
        <PaletteSwatches family="nocturne" />
      </span>
    </div>
  )
}

function LedgerPreview() {
  return (
    <div
      aria-hidden="true"
      data-preview-family="ledger"
      className="pv-preview pv-ledger pointer-events-none relative h-24 overflow-hidden rounded-sm p-2.5"
    >
      {/* Cobalt sunburst and vermilion medallion behind double ink rules and a stamp. */}
      <svg
        viewBox="0 0 140 80"
        className="absolute inset-0 h-full w-full"
        focusable="false"
        aria-hidden="true"
      >
        <g className="pv-ledger-rays" stroke="currentColor" strokeWidth="1" opacity="0.34">
          <line x1="102" y1="46" x2="140" y2="18" />
          <line x1="102" y1="46" x2="140" y2="38" />
          <line x1="102" y1="46" x2="140" y2="58" />
          <line x1="102" y1="46" x2="132" y2="78" />
          <line x1="102" y1="46" x2="102" y2="80" />
          <line x1="102" y1="46" x2="72" y2="78" />
          <line x1="102" y1="46" x2="66" y2="46" />
          <line x1="102" y1="46" x2="72" y2="16" />
          <line x1="102" y1="46" x2="102" y2="8" />
          <line x1="102" y1="46" x2="132" y2="12" />
        </g>
        <circle
          className="pv-ledger-medallion"
          cx="102"
          cy="46"
          r="24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1"
          opacity="0.55"
        />
        <circle
          className="pv-ledger-medallion"
          cx="102"
          cy="46"
          r="15"
          fill="none"
          stroke="currentColor"
          strokeWidth="1"
          opacity="0.55"
        />
      </svg>
      <div className="relative space-y-1.5">
        <div className="pv-ledger-rule border-y-2 py-0.5">
          <span className="pv-ledger-ink block h-1 w-16" />
        </div>
        <div className="pv-ledger-ink h-1 w-24 opacity-60" />
        <div className="pv-ledger-ink h-1 w-14 opacity-40" />
        <div className="flex items-center gap-2 pt-1">
          <span className="pv-ledger-vermilion h-3.5 w-3.5 shrink-0 rounded-full" />
          <PaletteSwatches family="ledger" />
        </div>
      </div>
    </div>
  )
}

function FamilyPreview({ family }: { family: ThemeFamily }) {
  if (family === 'hifi') return <HifiPreview />
  if (family === 'nocturne') return <NocturnePreview />
  return <LedgerPreview />
}

type OptionChoiceProps<T extends string> = {
  name: string
  value: T
  label: string
  checked: boolean
  onChange: (value: T) => void
}

function OptionChoice<T extends string>({
  name,
  value,
  label,
  checked,
  onChange,
}: OptionChoiceProps<T>) {
  return (
    <label
      className={cn(
        'flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-sm transition-colors',
        checked
          ? 'border-accent-400 bg-ink-800/70 text-zinc-100 ring-2 ring-accent-500/30'
          : 'border-ink-700 bg-ink-900 text-zinc-300 hover:border-ink-600 hover:bg-ink-800/50',
      )}
    >
      <input
        type="radio"
        name={name}
        value={value}
        checked={checked}
        onChange={() => onChange(value)}
        className="h-4 w-4 shrink-0 accent-accent-500"
      />
      <span>{label}</span>
    </label>
  )
}

/**
 * Client-only appearance customization. Everything lives in the browser's
 * appearance store (localStorage + <html> attributes) and applies immediately:
 * there is no server section, Save button or unsaved-changes guard here.
 */
export function GeneralSettings() {
  const baseId = useId()
  const { preference, family, backdrop, motion, setPreference, setFamily, setBackdrop, setMotion, resetAppearance } =
    useTheme()

  const ids = {
    theme: `${baseId}-theme`,
    colorMode: `${baseId}-color-mode`,
    backdrop: `${baseId}-backdrop`,
    motion: `${baseId}-motion`,
  }

  return (
    <div className="space-y-6">
      <div id={settingsFieldTargetId('general.theme')} className="min-w-0">
        <fieldset aria-labelledby={ids.theme}>
          <legend className="mb-3 text-sm font-semibold text-zinc-200">
            <span className="inline-flex items-center gap-1.5">
              <span id={ids.theme}>Theme</span>
              <InfoTip
                id={helpIdFor('Theme')}
                label="Theme"
                text={settingsHelp('general', 'theme') ?? ''}
              />
            </span>
          </legend>
          <div className="grid gap-3 md:grid-cols-3">
            {FAMILY_OPTIONS.map((option) => {
              const inputId = `${baseId}-family-${option.value}`
              const titleId = `${inputId}-title`
              const descriptionId = `${inputId}-description`
              const selected = family === option.value
              return (
                <label
                  key={option.value}
                  htmlFor={inputId}
                  className={cn(
                    'relative flex cursor-pointer flex-col gap-2.5 rounded-xl border-2 p-3 transition-colors',
                    'has-[:focus-visible]:outline-2 has-[:focus-visible]:outline-offset-2 has-[:focus-visible]:outline-accent-400',
                    selected
                      ? 'border-accent-400 bg-ink-800/70 ring-2 ring-accent-500/30'
                      : 'border-ink-700 bg-ink-900 hover:border-ink-600 hover:bg-ink-800/40',
                  )}
                >
                  <input
                    id={inputId}
                    type="radio"
                    name="appearance-family"
                    value={option.value}
                    checked={selected}
                    onChange={() => setFamily(option.value)}
                    aria-labelledby={titleId}
                    aria-describedby={descriptionId}
                    className="absolute right-3 top-3 z-10 h-4 w-4 accent-accent-500"
                  />
                  <FamilyPreview family={option.value} />
                  <span className="flex flex-wrap items-center gap-2 pr-7">
                    <span id={titleId} className="text-sm font-semibold text-zinc-100">
                      {option.title}
                    </span>
                    {option.isDefault && (
                      <span className="rounded-full border border-accent-500/40 bg-accent-500/10 px-1.5 py-0.5 text-xs font-semibold uppercase tracking-wider text-accent-400">
                        Default
                      </span>
                    )}
                  </span>
                  <span id={descriptionId} className="text-xs text-zinc-400">
                    {option.description}
                  </span>
                </label>
              )
            })}
          </div>
        </fieldset>
      </div>

      <div id={settingsFieldTargetId('general.color_mode')} className="min-w-0">
        <fieldset aria-labelledby={ids.colorMode}>
          <legend className="mb-2 text-sm font-semibold text-zinc-200">
            <span className="inline-flex items-center gap-1.5">
              <span id={ids.colorMode}>Color mode</span>
              <InfoTip
                id={helpIdFor('Color mode')}
                label="Color mode"
                text={settingsHelp('general', 'color_mode') ?? ''}
              />
            </span>
          </legend>
          <p className="mb-3 text-xs text-zinc-400">
            System follows your OS light/dark preference.
          </p>
          <div className="grid gap-2 sm:grid-cols-3">
            {THEME_PREFERENCES.map((option) => (
              <OptionChoice
                key={option}
                name="appearance-color-mode"
                value={option}
                label={COLOR_MODE_LABELS[option]}
                checked={preference === option}
                onChange={setPreference}
              />
            ))}
          </div>
        </fieldset>
      </div>

      <div id={settingsFieldTargetId('general.backdrop')} className="min-w-0">
        <fieldset aria-labelledby={ids.backdrop}>
          <legend className="mb-2 text-sm font-semibold text-zinc-200">
            <span className="inline-flex items-center gap-1.5">
              <span id={ids.backdrop}>Backdrop art</span>
              <InfoTip
                id={helpIdFor('Backdrop art')}
                label="Backdrop art"
                text={settingsHelp('general', 'backdrop') ?? ''}
              />
            </span>
          </legend>
          <p className="mb-3 text-xs text-zinc-400">
            Decorative art behind the interface. Off uses flat theme surfaces.
          </p>
          <div className="grid gap-2 sm:grid-cols-3">
            {BACKDROP_LEVELS.map((option) => (
              <OptionChoice
                key={option}
                name="appearance-backdrop"
                value={option}
                label={BACKDROP_LABELS[option]}
                checked={backdrop === option}
                onChange={setBackdrop}
              />
            ))}
          </div>
        </fieldset>
      </div>

      <div id={settingsFieldTargetId('general.motion')} className="min-w-0">
        <fieldset aria-labelledby={ids.motion}>
          <legend className="mb-2 text-sm font-semibold text-zinc-200">
            <span className="inline-flex items-center gap-1.5">
              <span id={ids.motion}>Motion</span>
              <InfoTip
                id={helpIdFor('Motion')}
                label="Motion"
                text={settingsHelp('general', 'motion') ?? ''}
              />
            </span>
          </legend>
          <p className="mb-3 text-xs text-zinc-400">
            Reduced stops decorative animation. Your OS reduced-motion setting is always honored.
          </p>
          <div className="grid gap-2 sm:grid-cols-2">
            {MOTION_PREFERENCES.map((option) => (
              <OptionChoice
                key={option}
                name="appearance-motion"
                value={option}
                label={MOTION_LABELS[option]}
                checked={motion === option}
                onChange={setMotion}
              />
            ))}
          </div>
        </fieldset>
      </div>

      <div
        id={settingsFieldTargetId('general.reset')}
        className="border-t border-ink-800 pt-4"
      >
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <div className="flex items-center gap-1.5">
              <p className="text-sm font-medium text-zinc-200">Reset appearance</p>
              <InfoTip
                id={helpIdFor('Reset appearance')}
                label="Reset appearance"
                text={settingsHelp('general', 'reset') ?? ''}
              />
            </div>
            <p className="mt-0.5 max-w-xl text-xs text-zinc-400">
              Restores Hi-Fi, Light, Full backdrop and Full motion.
            </p>
          </div>
          <Button type="button" size="sm" variant="secondary" onClick={resetAppearance}>
            Reset appearance
          </Button>
        </div>
      </div>
    </div>
  )
}
