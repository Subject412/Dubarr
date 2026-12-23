import type {
  ButtonHTMLAttributes,
  InputHTMLAttributes,
  ReactElement,
  ReactNode,
  SelectHTMLAttributes,
} from 'react'
import { cloneElement, isValidElement, useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { cn } from '../lib/cn'
import { helpIdFor } from '../lib/help-id'
import type { LiveProgress } from '../lib/api'
import {
  MAX_ACTIVE_PROGRESS_PERCENT,
  progressFraction,
  progressLabel,
  progressText,
} from '../lib/live-progress'
import { Menu, type MenuProps } from './Menu'

type ButtonVariant = 'primary' | 'secondary' | 'ghost' | 'danger'

type ButtonProps = ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant
  size?: 'sm' | 'md'
}

const buttonVariants: Record<ButtonVariant, string> = {
  primary:
    'bg-accent-500 text-on-accent hover:bg-accent-400 focus-visible:outline-accent-400 disabled:bg-accent-500/40',
  secondary:
    'bg-ink-700 text-zinc-100 hover:bg-ink-600 border border-ink-600 focus-visible:outline-ink-500',
  ghost: 'bg-transparent text-zinc-300 hover:bg-ink-800 hover:text-zinc-100',
  danger: 'bg-danger text-on-danger hover:bg-danger/90 focus-visible:outline-danger',
}

export function Button({ variant = 'primary', size = 'md', className, ...props }: ButtonProps) {
  return (
    <button
      data-variant={variant}
      className={cn(
        'theme-button inline-flex items-center justify-center gap-2 rounded-lg font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 disabled:cursor-not-allowed disabled:opacity-60 aria-disabled:cursor-not-allowed aria-disabled:opacity-60',
        size === 'sm' ? 'px-3 py-1.5 text-sm' : 'px-4 py-2 text-sm',
        buttonVariants[variant],
        className,
      )}
      {...props}
    />
  )
}

export function Input({ className, ...props }: InputHTMLAttributes<HTMLInputElement>) {
  return (
    <input
      className={cn(
        'theme-input w-full rounded-lg border border-ink-700 bg-ink-950/70 px-3 py-2 text-sm text-zinc-100 placeholder:text-zinc-500',
        'focus:border-accent-400 focus:outline-none disabled:opacity-60',
        className,
      )}
      {...props}
    />
  )
}

export function Select({ className, children, ...props }: SelectHTMLAttributes<HTMLSelectElement>) {
  return (
    <select
      className={cn(
        'theme-input w-full rounded-lg border border-ink-700 bg-ink-950/70 px-3 py-2 text-sm text-zinc-100',
        'focus:border-accent-400 focus:outline-none',
        className,
      )}
      {...props}
    >
      {children}
    </select>
  )
}

export type CheckboxProps = Omit<InputHTMLAttributes<HTMLInputElement>, 'type'> & {
  /**
   * The accessible name. A row checkbox names the row it selects
   * ("Select Smerfy S01E01"), so the visible card needs no extra label text.
   */
  label: string
  /**
   * The partial-selection state. `indeterminate` is not an HTML attribute: it
   * is a live DOM property assistive tech exposes as "mixed", so it is set on
   * the element in an effect rather than faked in markup (#537).
   */
  indeterminate?: boolean
}

/** A labelled checkbox with the native indeterminate state. */
export function Checkbox({ label, indeterminate = false, className, ...props }: CheckboxProps) {
  const ref = useRef<HTMLInputElement>(null)
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = indeterminate
  }, [indeterminate])
  return (
    <label className={cn('inline-flex items-center', className)}>
      <input
        {...props}
        ref={ref}
        type="checkbox"
        aria-label={label}
        className="h-4 w-4 shrink-0 accent-accent-500"
      />
    </label>
  )
}

/**
 * Small "i" button with a hover/focus popover. Fixed positioning keeps the
 * tooltip out of the document flow (no layout shift) and clamped inside the
 * viewport; when there is no room above, it flips below the *control* it
 * documents so it never covers it.
 */
const CONTROL_SELECTOR = 'input, select, textarea, [role="switch"], [role="combobox"]'

/** The form control associated with a help id (shares the trigger's aria-describedby). */
function controlForHelpId(id: string, trigger: Element): Element | null {
  if (!id) return null
  for (const element of document.querySelectorAll('[aria-describedby]')) {
    if (element === trigger || !element.matches(CONTROL_SELECTOR)) continue
    const ids = (element.getAttribute('aria-describedby') ?? '').split(/\s+/)
    if (ids.includes(id)) return element
  }
  return null
}

export function InfoTip({
  id,
  label,
  text,
  glyph = 'i',
}: {
  id: string
  label: string
  text: string
  /** The character in the trigger: `i` for long-form help, `?` for a token list. */
  glyph?: string
}) {
  const [open, setOpen] = useState(false)
  const [position, setPosition] = useState<{ top: number; left: number } | null>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const tipRef = useRef<HTMLDivElement>(null)

  // Measure after the tooltip exists so the clamp uses its real width/height.
  useLayoutEffect(() => {
    if (!open) return
    const trigger = triggerRef.current
    const tip = tipRef.current
    if (!trigger || !tip) return
    const anchor = trigger.getBoundingClientRect()
    const size = tip.getBoundingClientRect()
    const margin = 8
    const viewportWidth = window.innerWidth || 1024
    const viewportHeight = window.innerHeight || 768
    const centered = anchor.left + anchor.width / 2 - size.width / 2
    const left = Math.min(
      Math.max(margin, centered),
      Math.max(margin, viewportWidth - size.width - margin),
    )
    // Prefer above the trigger. With no room there, flip below the control the
    // tooltip describes (the next element in the label row), not below the
    // trigger, which would cover that control. Always clamp to the viewport.
    const above = anchor.top - size.height - margin
    let top = above
    if (above < margin) {
      const control = controlForHelpId(trigger.getAttribute('aria-describedby') ?? '', trigger)
      const controlRect = control?.getBoundingClientRect()
      const base = controlRect && controlRect.height > 0 ? controlRect.bottom : anchor.bottom
      top = base + margin
    }
    const maxTop = Math.max(margin, viewportHeight - size.height - margin)
    setPosition({ top: Math.min(Math.max(margin, top), maxTop), left })
  }, [open])

  useEffect(() => {
    if (!open) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false)
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [open])

  return (
    <span className="inline-flex align-middle">
      <button
        ref={triggerRef}
        type="button"
        aria-label={`About ${label}`}
        aria-describedby={id}
        onMouseEnter={() => setOpen(true)}
        onMouseLeave={() => setOpen(false)}
        onFocus={() => setOpen(true)}
        onBlur={() => setOpen(false)}
        onKeyDown={(event) => {
          if (event.key === 'Escape') setOpen(false)
        }}
        className="theme-tip inline-flex h-4 w-4 items-center justify-center rounded-full border border-ink-600 text-[10px] font-semibold leading-none text-zinc-400 hover:border-accent-500 hover:text-accent-400 focus-visible:outline-2 focus-visible:outline-accent-400"
      >
        {glyph}
      </button>
      {open && (
        <div
          ref={tipRef}
          id={id}
          role="tooltip"
          style={{ position: 'fixed', top: position?.top ?? 0, left: position?.left ?? 0 }}
          className="theme-tip z-50 w-72 max-w-[calc(100vw-1rem)] rounded-lg border border-ink-600 bg-ink-800 px-3 py-2 text-xs leading-relaxed text-zinc-200 shadow-xl"
        >
          {text}
        </div>
      )}
    </span>
  )
}

function FieldLabel({
  label,
  htmlFor,
  help,
  labelAction,
}: {
  label: string
  htmlFor?: string
  help?: string
  labelAction?: ReactNode
}) {
  return (
    <div className="flex items-center gap-1.5">
      <label htmlFor={htmlFor} className="block text-sm font-medium text-zinc-200">
        {label}
      </label>
      {help && <InfoTip id={helpIdFor(label)} label={label} text={help} />}
      {labelAction}
    </div>
  )
}

export function Field({
  label,
  hint,
  error,
  htmlFor,
  help,
  labelAction,
  hidden = false,
  trailing,
  targetId,
  children,
}: {
  label: string
  hint?: string
  error?: string
  htmlFor?: string
  /** Optional search/anchor DOM id on the outer wrapper; omitted leaves DOM unchanged. */
  targetId?: string
  /**
   * A short unit or suffix (e.g. `s`) rendered as a sibling after the control
   * rather than wrapped around it, so the control keeps its own props.
   */
  trailing?: ReactNode
  /** Long-form definition rendered in an info popover instead of inline text. */
  help?: string
  /** An extra affordance rendered after the built-in help tip, in the label row. */
  labelAction?: ReactNode
  /**
   * A control that does not apply under the current settings must be absent,
   * not greyed out: render nothing at all (no label, no input, no disabled
   * placeholder) so it cannot be found or focused.
   */
  hidden?: boolean
  children: ReactNode
}) {
  if (hidden) return null

  const describedBy = help ? helpIdFor(label) : undefined
  const content =
    describedBy && isValidElement(children)
      ? cloneElement(children as ReactElement<{ 'aria-describedby'?: string }>, {
          'aria-describedby':
            (children.props as { 'aria-describedby'?: string })['aria-describedby'] ?? describedBy,
        })
      : children

  return (
    <div id={targetId} className="space-y-1.5">
      <FieldLabel label={label} htmlFor={htmlFor} help={help} labelAction={labelAction} />
      {trailing ? (
        <div className="flex items-center gap-2">
          <div className="min-w-0 flex-1">{content}</div>
          <span className="shrink-0">{trailing}</span>
        </div>
      ) : (
        content
      )}
      {hint && !error && <p className="text-xs text-zinc-500">{hint}</p>}
      {error && (
        <p role="alert" className="text-xs text-danger">
          {error}
        </p>
      )}
    </div>
  )
}

export function Card({
  id,
  title,
  description,
  actions,
  children,
  className,
  scrollMarginClassName = 'scroll-mt-6',
}: {
  id?: string
  title?: ReactNode
  description?: ReactNode
  actions?: ReactNode
  children?: ReactNode
  className?: string
  /**
   * The card's `scroll-mt-*` class. Settings cards clear a sticky group heading
   * by passing a larger offset; the default keeps today's 1.5 rem.
   */
  scrollMarginClassName?: string
}) {
  return (
    <section
      id={id}
      className={cn(
        scrollMarginClassName,
        'theme-card rounded-xl border border-ink-800 bg-ink-900 shadow-sm',
        className,
      )}
    >
      {(title || actions) && (
        <header className="flex flex-wrap items-start justify-between gap-3 border-b border-ink-800 px-5 py-4">
          <div>
            {title && <h2 className="text-base font-semibold text-zinc-100">{title}</h2>}
            {description && <p className="mt-1 text-sm text-zinc-400">{description}</p>}
          </div>
          {actions && <div className="flex items-center gap-2">{actions}</div>}
        </header>
      )}
      <div className="p-5">{children}</div>
    </section>
  )
}

export type Tone = 'neutral' | 'success' | 'warning' | 'danger' | 'accent' | 'violet'

/** Border/fill palette shared by `Badge` and any control that reuses its tones. */
// oxlint-disable-next-line react/only-export-components -- the palette is the point of the export
export const badgeTones: Record<Tone, string> = {
  neutral: 'border-ink-600 bg-ink-800 text-zinc-300',
  success:
    'border-[color:var(--status-success-border)] bg-[color:var(--status-success-bg)] text-[color:var(--status-success-text)]',
  warning:
    'border-[color:var(--status-warning-border)] bg-[color:var(--status-warning-bg)] text-[color:var(--status-warning-text)]',
  danger:
    'border-[color:var(--status-danger-border)] bg-[color:var(--status-danger-bg)] text-[color:var(--status-danger-text)]',
  accent: 'border-accent-500/40 bg-accent-500/10 text-accent-400',
  violet:
    'border-[color:var(--status-violet-border)] bg-[color:var(--status-violet-bg)] text-[color:var(--status-violet-text)]',
}

export function Badge({ tone = 'neutral', children }: { tone?: Tone; children: ReactNode }) {
  return (
    <span
      data-tone={tone}
      className={cn(
        'theme-badge inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-xs font-medium',
        badgeTones[tone],
      )}
    >
      {children}
    </span>
  )
}

/**
 * Compact *arr-style live-progress bar (§2.4). Renders the live label (or the
 * caller's stage/status fallback) with real percent, done/total or bytes when
 * the server sample carries them, and an indeterminate spinner/bar for a
 * label-only sample. When `progress` is absent it does not invent a bar or a
 * percentage: callers keep their existing stage badge/spinner.
 */
export function ProgressBar({
  progress,
  fallbackLabel,
  testId,
}: {
  progress?: LiveProgress
  fallbackLabel: string
  testId?: string
}) {
  const label = progressLabel(progress, fallbackLabel)
  if (!progress) {
    return (
      <span data-testid={testId} className="inline-flex text-xs text-zinc-400">
        {label}
      </span>
    )
  }

  const text = progressText(progress)
  const fraction = progressFraction(progress)
  if (fraction === null) {
    return (
      <span
        role="progressbar"
        aria-label={label}
        aria-valuemin={0}
        aria-valuemax={100}
        data-testid={testId}
        className="inline-flex min-w-36 flex-col gap-1 text-xs text-zinc-400"
      >
        <span className="flex items-center gap-2">
          <span className="truncate" title={label}>
            {label}
          </span>
          <span
            aria-hidden="true"
            className="h-3 w-3 shrink-0 animate-spin rounded-full border-2 border-ink-600 border-t-accent-500"
          />
        </span>
        <span className="block h-1.5 w-full overflow-hidden rounded-full bg-ink-800">
          <span className="block h-full w-1/3 animate-pulse rounded-full bg-accent-500/70" />
        </span>
      </span>
    )
  }

  const valueNow = Math.min(
    MAX_ACTIVE_PROGRESS_PERCENT,
    Math.max(0, Math.floor(fraction * 100)),
  )
  const width = Math.min(MAX_ACTIVE_PROGRESS_PERCENT, Math.max(0, fraction * 100))
  return (
    <span
      role="progressbar"
      aria-label={label}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={valueNow}
      data-testid={testId}
      className="inline-flex min-w-36 flex-col gap-1 text-xs text-zinc-400"
    >
      <span className="flex items-center justify-between gap-2">
        <span className="truncate" title={label}>
          {label}
        </span>
        {text && (
          <span className="shrink-0 font-mono text-[11px] text-zinc-300">{text}</span>
        )}
      </span>
      <span className="block h-1.5 w-full overflow-hidden rounded-full bg-ink-800">
        <span
          className="block h-full rounded-full bg-accent-500 transition-[width] duration-500"
          style={{ width: `${width}%` }}
        />
      </span>
    </span>
  )
}

export function Toggle({
  checked,
  onChange,
  label,
  description,
  help,
  disabled,
  hidden = false,
  targetId,
}: {
  checked: boolean
  onChange: (next: boolean) => void
  label: string
  description?: string
  /** Long-form definition rendered in an info popover. */
  help?: string
  disabled?: boolean
  /** Inapplicable switches are absent from the DOM, never rendered disabled. */
  hidden?: boolean
  /** Optional search/anchor DOM id on the outer wrapper; omitted leaves DOM unchanged. */
  targetId?: string
}) {
  if (hidden) return null

  return (
    <div id={targetId} className="flex items-start justify-between gap-4 py-2">
      <div>
        <div className="flex items-center gap-1.5">
          <p className="text-sm font-medium text-zinc-200">{label}</p>
          {help && <InfoTip id={helpIdFor(label)} label={label} text={help} />}
        </div>
        {description && <p className="text-xs text-zinc-500">{description}</p>}
      </div>
      <button
        type="button"
        role="switch"
        aria-checked={checked}
        aria-label={label}
        aria-describedby={help ? helpIdFor(label) : undefined}
        disabled={disabled}
        onClick={() => onChange(!checked)}
        className={cn(
          'theme-toggle relative mt-0.5 h-6 w-11 shrink-0 rounded-full border transition-colors',
          checked ? 'border-accent-500 bg-accent-500/80' : 'border-ink-600 bg-ink-700',
          disabled && 'opacity-60',
        )}
      >
        <span
          className={cn(
            'absolute top-0.5 h-4.5 w-4.5 rounded-full bg-on-accent transition-all',
            checked ? 'left-5.5' : 'left-0.5',
          )}
        />
      </button>
    </div>
  )
}

export function Alert({
  tone = 'danger',
  children,
}: {
  tone?: 'danger' | 'success' | 'warning' | 'info'
  children: ReactNode
}) {
  const tones = {
    danger: 'border-red-800/70 bg-red-950/40 text-red-300',
    success: 'border-emerald-800/70 bg-emerald-950/40 text-emerald-300',
    warning: 'border-amber-800/70 bg-amber-950/40 text-amber-300',
    info: 'border-accent-500/30 bg-accent-500/5 text-accent-400',
  }
  return (
    <div
      role="alert"
      data-tone={tone}
      className={cn('theme-alert rounded-lg border px-3 py-2 text-sm', tones[tone])}
    >
      {children}
    </div>
  )
}

export type PageHeaderProps = {
  title: string
  /** Leading breadcrumb segment, e.g. "Media"; omit for single-segment Settings. */
  section?: string
  /** Parent list page for record/detail pages, rendered as a breadcrumb link. */
  parent?: { label: string; to: string }
  /** Final breadcrumb label when it differs from the h1 (System -> "Status"). */
  breadcrumbPage?: string
  description?: ReactNode
  /** Count/status pill rendered next to the title. */
  status?: { label: ReactNode; tone?: Tone }
  /** Page-mode control rendered before the primary action, e.g. <SegmentedControl/>. */
  mode?: ReactNode
  /** At most one action control; pages pass one <Button> (detail pages: ArrActions). */
  primaryAction?: ReactNode
  /** The `…` menu. Renders nothing when items is empty. */
  menu?: MenuProps
}

/** A slot is present only when it actually renders something. */
function isPresent(node: ReactNode): boolean {
  return node != null && node !== false
}

export function PageHeader({
  title,
  section,
  parent,
  breadcrumbPage,
  description,
  status,
  mode,
  primaryAction,
  menu,
}: PageHeaderProps) {
  const hasMenu = menu != null && menu.items.length > 0
  const hasRightCluster = isPresent(mode) || isPresent(primaryAction) || hasMenu

  return (
    <div className="theme-page-header mb-6 space-y-2">
      <nav aria-label="Breadcrumb" className="flex flex-wrap items-center gap-1 text-xs text-zinc-500">
        {section && (
          <>
            <span>{section}</span>
            <span aria-hidden="true">·</span>
          </>
        )}
        {parent && (
          <>
            <Link to={parent.to} className="text-zinc-400 hover:text-zinc-100">
              {parent.label}
            </Link>
            <span aria-hidden="true">·</span>
          </>
        )}
        <span aria-current="page" className="text-zinc-200">
          {breadcrumbPage ?? title}
        </span>
      </nav>
      <div className="flex flex-wrap items-end justify-between gap-3 border-b border-ink-800 pb-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl font-semibold tracking-tight text-zinc-100">{title}</h1>
            {status && <Badge tone={status.tone}>{status.label}</Badge>}
          </div>
          {description && <p className="mt-1 text-sm text-zinc-400">{description}</p>}
        </div>
        {hasRightCluster && (
          <div className="flex items-center gap-2">
            {mode}
            {primaryAction}
            {hasMenu && <Menu {...menu} />}
          </div>
        )}
      </div>
    </div>
  )
}

export type EmptyStateProps = {
  title: ReactNode
  hint?: ReactNode
  action?: ReactNode
  testId?: string
  className?: string
}

/** Shared full-width teal-outline empty state (Sonarr-style). */
export function EmptyState({ title, hint, action, testId, className }: EmptyStateProps) {
  return (
    <div
      data-testid={testId}
      className={cn(
        'theme-empty rounded-lg border border-accent-500/50 bg-ink-900/40 px-6 py-10 text-center',
        className,
      )}
    >
      <p className="text-sm font-medium text-zinc-100">{title}</p>
      {isPresent(hint) && (
        <p className="mx-auto mt-1 max-w-xl text-sm text-zinc-500">{hint}</p>
      )}
      {isPresent(action) && (
        <div className="mt-4 flex justify-center">{action}</div>
      )}
    </div>
  )
}

export function Spinner({ label = 'Loading' }: { label?: string }) {
  return (
    <div className="flex items-center gap-3 text-sm text-zinc-400" role="status">
      <span className="h-4 w-4 animate-spin rounded-full border-2 border-ink-600 border-t-accent-500" />
      {label}
    </div>
  )
}

export type DisclosureProps = {
  /** Controlled open state; the page owns it so no open/closed key reaches storage or URL. */
  open: boolean
  onOpenChange: (next: boolean) => void
  /** Accessible-name noun, e.g. `filters` or `mux source filters`. */
  label: string
  /** Active-filter count; only surfaced on the badge and name while collapsed. */
  count?: number
  /** Always-visible toolbar rendered next to the funnel (select-all, status, chips). */
  header?: ReactNode
  /** Panel contents; kept mounted with `hidden` so aria-controls always resolves. */
  children: ReactNode
  /** Test ids for the toggle button, collapsible panel and badge pill. */
  testIds?: {
    toggle?: string
    panel?: string
    badge?: string
  }
  /** Root wrapper, header row and panel class hooks. */
  className?: string
  headerClassName?: string
  panelClassName?: string
}

/**
 * Controlled, keyboard-operable filter disclosure: a fixed-size funnel toggle
 * with an overlay count badge and a `hidden` (not unmounted) panel.
 */
export function Disclosure({
  open,
  onOpenChange,
  label,
  count = 0,
  header,
  children,
  testIds,
  className,
  headerClassName,
  panelClassName,
}: DisclosureProps) {
  const panelId = useId()
  const showBadge = !open && count > 0
  const accessibleName = open
    ? `Hide ${label}`
    : showBadge
      ? `Show ${label}, ${count} active`
      : `Show ${label}`

  return (
    <div className={cn('theme-disclosure space-y-3', className)}>
      <div className={cn('flex flex-wrap items-center gap-2', headerClassName)}>
        <span className="relative inline-flex shrink-0">
          <button
            type="button"
            data-testid={testIds?.toggle}
            aria-label={accessibleName}
            aria-expanded={open}
            aria-controls={panelId}
            onClick={() => onOpenChange(!open)}
            className="inline-flex h-9 w-9 items-center justify-center rounded-lg border border-ink-700 bg-ink-800 text-zinc-300 hover:border-ink-600 hover:bg-ink-700 hover:text-zinc-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-400"
          >
            <svg
              viewBox="0 0 24 24"
              className="h-[18px] w-[18px]"
              fill="none"
              stroke="currentColor"
              strokeWidth="2"
              strokeLinecap="round"
              strokeLinejoin="round"
              aria-hidden="true"
            >
              <path d="M3 4h18l-7 8v7l-4-2v-5L3 4z" />
            </svg>
          </button>
          {showBadge && (
            <span
              data-testid={testIds?.badge}
              aria-hidden="true"
              className="pointer-events-none absolute -right-1 -top-1 inline-flex h-4 min-w-4 items-center justify-center rounded-full border border-ink-950 bg-accent-500 px-1 text-[10px] font-semibold leading-none text-ink-950"
            >
              {count}
            </span>
          )}
        </span>
        {header}
      </div>
      <div
        id={panelId}
        data-testid={testIds?.panel}
        hidden={!open}
        className={panelClassName}
      >
        {children}
      </div>
    </div>
  )
}

/** One-click preset for a StringListEditor (e.g. a reserved language token). */
export type StringListPreset = {
  /** Stored value, e.g. a reserved language token. */
  value: string
  /** Preset button text, e.g. `org — original language from *arr`. */
  label: string
  /** Explanation shown in the stored chip's tooltip; defaults to `label`. */
  description?: string
}

/** Editable list of short strings (languages, filename tags). */
export function StringListEditor({
  label,
  values,
  onChange,
  placeholder,
  addLabel = 'Add',
  inputLabel,
  help,
  hint,
  emptyText = 'No entries yet.',
  presets = [],
  targetId,
}: {
  label: string
  values: string[]
  onChange: (next: string[]) => void
  placeholder?: string
  addLabel?: string
  inputLabel: string
  /** Long-form definition rendered in an info popover. */
  help?: string
  /** One-line explanation under the label, always visible. */
  hint?: string
  /** Empty-state sentence; defaults to the shared generic copy. */
  emptyText?: string
  /** One-click special entries (e.g. reserved language tokens). */
  presets?: readonly StringListPreset[]
  /** Optional search/anchor DOM id on the outer wrapper; omitted leaves DOM unchanged. */
  targetId?: string
}) {
  const [text, setText] = useState('')

  const add = () => {
    const next = text.trim()
    if (next && !values.includes(next)) onChange([...values, next])
    setText('')
  }

  const presetFor = (value: string) => presets.find((preset) => preset.value === value)
  const available = presets.filter((preset) => !values.includes(preset.value))

  return (
    <div id={targetId} className="space-y-2">
      <div className="flex items-center gap-1.5">
        <span className="block text-sm font-medium text-zinc-200">{label}</span>
        {help && <InfoTip id={helpIdFor(label)} label={label} text={help} />}
      </div>
      {hint && <p className="text-xs text-zinc-500">{hint}</p>}
      <div className="flex flex-wrap gap-2">
        {values.length === 0 && <span className="text-xs text-zinc-500">{emptyText}</span>}
        {values.map((value) => {
          const preset = presetFor(value)
          return (
            <span
              key={value}
              className="inline-flex items-center gap-1 rounded-full border border-ink-600 bg-ink-800 px-2.5 py-1 text-xs text-zinc-200"
            >
              {value}
              {preset && (
                <InfoTip
                  id={`${helpIdFor(label)}-${value}`}
                  label={`${value} tokens`}
                  text={preset.description ?? preset.label}
                  glyph="?"
                />
              )}
              <button
                type="button"
                aria-label={`Remove ${value}`}
                className="text-zinc-500 hover:text-danger"
                onClick={() => onChange(values.filter((item) => item !== value))}
              >
                ×
              </button>
            </span>
          )
        })}
      </div>
      {available.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {available.map((preset) => (
            <button
              key={preset.value}
              type="button"
              aria-label={preset.label}
              className="rounded-full border border-dashed border-ink-600 px-2.5 py-1 text-xs text-zinc-400 hover:border-accent-500 hover:text-accent-400"
              onClick={() => onChange([...values, preset.value])}
            >
              + {preset.label}
            </button>
          ))}
        </div>
      )}
      <div className="flex gap-2">
        <Input
          aria-label={inputLabel}
          aria-describedby={help ? helpIdFor(label) : undefined}
          placeholder={placeholder}
          value={text}
          onChange={(event) => setText(event.target.value)}
          onKeyDown={(event) => {
            if (event.key !== 'Enter') return
            event.preventDefault()
            add()
          }}
        />
        <Button type="button" variant="secondary" size="sm" onClick={add}>
          {addLabel}
        </Button>
      </div>
    </div>
  )
}
