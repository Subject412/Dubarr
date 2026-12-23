import {
  useId,
  useRef,
  type KeyboardEvent as ReactKeyboardEvent,
} from 'react'
import { createPortal } from 'react-dom'
import { useFocusTrap } from './useFocusTrap'
import { Alert, Button } from './ui'

export type RestartDialogPhase =
  | 'closed'
  | 'prompt'
  | 'restarting'
  | 'error'
  | 'timeout'

export type RestartDialogProps = {
  phase: RestartDialogPhase
  /** Human labels of the pending restart-required settings. */
  labels: string[]
  error?: string
  onLater: () => void
  onRestartNow: () => void
  onRetry: () => void
  onReload: () => void
  onClose: () => void
}

/**
 * Restart-required popout and restart progress modal. Modelled on
 * ConfirmDialog/useFocusTrap: prompt defaults focus to Later and Enter never
 * confirms a restart; restarting has no close action and ignores Escape.
 */
export function RestartDialog({
  phase,
  labels,
  error = '',
  onLater,
  onRestartNow,
  onRetry,
  onReload,
  onClose,
}: RestartDialogProps) {
  const panelRef = useRef<HTMLDivElement>(null)
  const titleId = useId()
  const descriptionId = useId()
  const open = phase !== 'closed'
  const onEscape =
    phase === 'prompt' ? onLater : phase === 'error' ? onClose : undefined

  useFocusTrap(open, panelRef, { onEscape })

  if (!open) return null

  /**
   * A focused button natively confirms on Enter. Enter must never implicitly
   * restart the server, so swallow it and handle Space explicitly (matching
   * ConfirmDialog's confirm button).
   */
  function onRestartNowKeyDown(event: ReactKeyboardEvent<HTMLButtonElement>) {
    if (event.key === 'Enter') {
      event.preventDefault()
      return
    }
    if (event.key === ' ') {
      event.preventDefault()
      onRestartNow()
    }
  }

  return createPortal(
    <>
      <div
        data-testid="restart-backdrop"
        aria-hidden="true"
        className="theme-modal-backdrop fixed inset-0 z-[60] bg-scrim"
      />
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={phase === 'restarting' ? undefined : descriptionId}
        aria-busy={phase === 'restarting' ? true : undefined}
        tabIndex={-1}
        className="theme-modal theme-dialog-panel fixed left-1/2 top-1/2 z-[70] w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-ink-700 bg-ink-900 p-5 shadow-2xl outline-none"
      >
        {phase === 'prompt' && (
          <>
            <h2 id={titleId} className="text-lg font-semibold text-zinc-100">
              {labels.length > 0 ? 'Restart required' : 'Restart Dubarr'}
            </h2>
            <div id={descriptionId} className="mt-2 text-sm text-zinc-400">
              {labels.length > 0 ? (
                <>
                  <p>These settings take effect after Dubarr restarts:</p>
                  <ul className="mt-1 list-disc pl-5">
                    {labels.map((label, index) => (
                      <li key={`${label}-${index}`}>{label}</li>
                    ))}
                  </ul>
                </>
              ) : (
                <p>
                  Restart Dubarr to reload the appliance. Active sync jobs must
                  finish or be cancelled first.
                </p>
              )}
            </div>
            <div className="mt-5 flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={onLater}>
                Later
              </Button>
              <Button
                type="button"
                variant="primary"
                onClick={onRestartNow}
                onKeyDown={onRestartNowKeyDown}
              >
                Restart now
              </Button>
            </div>
          </>
        )}

        {phase === 'restarting' && (
          <>
            <h2 id={titleId} className="text-lg font-semibold text-zinc-100">
              Restarting Dubarr
            </h2>
            <div
              role="status"
              aria-busy="true"
              className="mt-3 text-sm text-zinc-300"
            >
              Restarting…
            </div>
            <p className="mt-1 text-sm text-zinc-400">
              Waiting for Dubarr to come back. This can take a moment.
            </p>
          </>
        )}

        {phase === 'error' && (
          <>
            <h2 id={titleId} className="text-lg font-semibold text-zinc-100">
              Could not restart Dubarr
            </h2>
            <div id={descriptionId} className="mt-3">
              <Alert>{error || 'The restart request failed.'}</Alert>
            </div>
            <div className="mt-5 flex justify-end gap-2">
              <Button type="button" variant="secondary" onClick={onClose}>
                Close
              </Button>
            </div>
          </>
        )}

        {phase === 'timeout' && (
          <>
            <h2 id={titleId} className="text-lg font-semibold text-zinc-100">
              Couldn't reconnect
            </h2>
            <p id={descriptionId} className="mt-2 text-sm text-zinc-400">
              Couldn't reconnect to Dubarr. Reload the page or check the server logs.
            </p>
            <div className="mt-5 flex justify-end gap-2">
              <Button type="button" variant="primary" onClick={onRetry}>
                Retry
              </Button>
              <Button type="button" variant="secondary" onClick={onReload}>
                Reload
              </Button>
            </div>
          </>
        )}
      </div>
    </>,
    document.body,
  )
}
