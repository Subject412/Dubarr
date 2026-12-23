import { useId, useRef, type KeyboardEvent as ReactKeyboardEvent, type RefObject } from 'react'
import { createPortal } from 'react-dom'
import { useFocusTrap } from '../useFocusTrap'
import { Badge, Button } from '../ui'

export type ApproveConfirmRow = {
  /** The import_queue id when the row is a candidate; used only as a stable key. */
  id?: number
  /** The source filename. */
  source: string
  /** `Title (Year)` for a film or `Title SxxExx` for an episode. */
  assignment: string
  /** True when the row is a manual assignment or carries pinned overrides. */
  manual: boolean
  /** The matched target filename. */
  target: string
}

export type ApproveConfirmDialogProps = {
  open: boolean
  /** The rows snapshotted when the action was clicked. */
  rows: readonly ApproveConfirmRow[]
  onConfirm: () => void
  onCancel: () => void
  returnFocusRef?: RefObject<HTMLElement | null>
}

/**
 * Confirmation for approving manually assigned sources (#552). Lists each
 * source, its assignment and its target before extraction starts. Cancel is
 * the only close control and receives focus on open; Escape cancels; Enter
 * never confirms. Focus, Escape, Tab and focus restoration come from
 * `useFocusTrap`, matching ConfirmDialog.
 */
export function ApproveConfirmDialog({
  open,
  rows,
  onConfirm,
  onCancel,
  returnFocusRef,
}: ApproveConfirmDialogProps) {
  const panelRef = useRef<HTMLDivElement>(null)
  const titleId = useId()
  const descriptionId = useId()

  useFocusTrap(open, panelRef, { onEscape: onCancel, returnFocusRef })

  if (!open) return null

  const count = rows.length
  const title = count === 1 ? 'Approve this source?' : `Approve ${count} sources?`
  const confirmLabel = count === 1 ? 'Approve source' : `Approve ${count} sources`

  function confirm() {
    onConfirm()
  }

  /**
   * A focused button natively confirms on Enter. This dialog must never
   * confirm on Enter, so Enter is swallowed and Space is handled here (with
   * its native keyup click suppressed by `preventDefault`).
   */
  function onConfirmKeyDown(event: ReactKeyboardEvent<HTMLButtonElement>) {
    if (event.key === 'Enter') {
      event.preventDefault()
      return
    }
    if (event.key === ' ') {
      event.preventDefault()
      confirm()
    }
  }

  return createPortal(
    <>
      <div
        data-testid="approve-confirm-backdrop"
        aria-hidden="true"
        className="theme-modal-backdrop fixed inset-0 z-[60] bg-scrim"
      />
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={descriptionId}
        tabIndex={-1}
        data-testid="approve-confirm-dialog"
        className="theme-modal theme-dialog-panel fixed left-1/2 top-1/2 z-[70] w-full max-w-2xl -translate-x-1/2 -translate-y-1/2 rounded-xl border border-ink-700 bg-ink-900 p-5 shadow-2xl outline-none"
      >
        <h2 id={titleId} className="text-lg font-semibold text-zinc-100">
          {title}
        </h2>
        <div id={descriptionId} className="mt-2 text-sm text-zinc-400">
          Approving starts extraction for every source below. Cancel if any assignment is wrong;
          nothing is written until you confirm.
        </div>

        <div className="mt-4 max-h-80 overflow-auto rounded-lg border border-ink-800">
          <table
            aria-label="Sources to approve"
            className="w-full min-w-[36rem] border-collapse text-left"
          >
            <thead>
              <tr className="border-b border-ink-800 bg-ink-900/60 text-[11px] uppercase tracking-wider text-zinc-500">
                <th scope="col" className="px-4 py-3 font-medium">
                  Source
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  Assignment
                </th>
                <th scope="col" className="px-4 py-3 font-medium">
                  Target file
                </th>
              </tr>
            </thead>
            <tbody>
              {rows.map((row, index) => (
                <tr
                  key={row.id ?? index}
                  data-testid={row.id != null ? `approve-confirm-row-${row.id}` : `approve-confirm-row-${index}`}
                  className="border-b border-ink-800/70 align-top last:border-b-0"
                >
                  <td className="px-4 py-3">
                    <p className="break-all font-mono text-xs text-zinc-200">{row.source}</p>
                  </td>
                  <td className="px-4 py-3">
                    <p className="flex flex-wrap items-center gap-2 text-xs text-zinc-200">
                      <span>{row.assignment}</span>
                      {row.manual && <Badge tone="warning">Manual</Badge>}
                    </p>
                  </td>
                  <td className="px-4 py-3">
                    <p className="break-all font-mono text-xs text-zinc-300" title={row.target}>
                      {row.target}
                    </p>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>

        <div className="mt-5 flex justify-end gap-2">
          <Button type="button" variant="secondary" onClick={onCancel}>
            Cancel
          </Button>
          <Button
            type="button"
            onClick={confirm}
            onKeyDown={onConfirmKeyDown}
          >
            {confirmLabel}
          </Button>
        </div>
      </div>
    </>,
    document.body,
  )
}
