// Bounds every frontend API request so a stalled network or server response
// cannot leave a surface hanging forever. Callers pass a shorter/longer
// `timeoutMs` only for operations the backend genuinely runs long.

/** Normal reads and quick writes. */
export const DEFAULT_REQUEST_TIMEOUT_MS = 30_000
/** Probes and single-item operations with backend budgets up to ~30 s and queue waits. */
export const LONG_REQUEST_TIMEOUT_MS = 5 * 60_000
/** Bulk previews/applies over many rows or a whole vault. */
export const EXTENDED_REQUEST_TIMEOUT_MS = 30 * 60_000

function formatTimeout(timeoutMs: number): string {
  if (timeoutMs < 1_000) return `${timeoutMs}ms`
  if (timeoutMs % 60_000 === 0) return `${timeoutMs / 60_000}m`
  const seconds = timeoutMs / 1_000
  return Number.isInteger(seconds) ? `${seconds}s` : `${Number(seconds.toFixed(1))}s`
}

/** A request exceeded its deadline; distinct from a network or server error. */
export class RequestTimeoutError extends Error {
  constructor(timeoutMs: number) {
    super(
      `Request timed out after ${formatTimeout(timeoutMs)}. Check your connection and try again.`,
    )
    this.name = 'RequestTimeoutError'
  }
}

function abortReason(signal: AbortSignal): unknown {
  if (signal.reason !== undefined) return signal.reason
  return new DOMException('The operation was aborted.', 'AbortError')
}

/**
 * Runs one request under a deadline and an optional caller `AbortSignal`.
 *
 * - The deadline aborts the merged controller and rejects with
 *   `RequestTimeoutError`, even if `run` ignores its signal.
 * - A caller abort aborts the merged controller and rejects with the caller's
 *   reason/AbortError unchanged (never wrapped as a timeout).
 * - The timer and external listener are removed as soon as the promise settles.
 */
export function withTimeout<T>(
  timeoutMs: number,
  externalSignal: AbortSignal | undefined,
  run: (signal: AbortSignal) => Promise<T>,
): Promise<T> {
  const controller = new AbortController()
  let timer: ReturnType<typeof setTimeout> | undefined
  let onExternalAbort: (() => void) | undefined
  let settled = false

  return new Promise<T>((resolve, reject) => {
    const cleanup = () => {
      if (timer !== undefined) {
        clearTimeout(timer)
        timer = undefined
      }
      if (externalSignal && onExternalAbort) {
        externalSignal.removeEventListener('abort', onExternalAbort)
        onExternalAbort = undefined
      }
    }
    const settle = (action: () => void) => {
      if (settled) return
      settled = true
      cleanup()
      action()
    }
    const resolveOnce = (value: T) => settle(() => resolve(value))
    const rejectOnce = (reason: unknown) => settle(() => reject(reason))

    if (externalSignal?.aborted) {
      const reason = abortReason(externalSignal)
      controller.abort(reason)
      rejectOnce(reason)
      return
    }

    if (externalSignal) {
      onExternalAbort = () => {
        const reason = abortReason(externalSignal)
        controller.abort(reason)
        rejectOnce(reason)
      }
      externalSignal.addEventListener('abort', onExternalAbort, { once: true })
    }

    timer = setTimeout(() => {
      const error = new RequestTimeoutError(timeoutMs)
      controller.abort(error)
      rejectOnce(error)
    }, timeoutMs)

    let result: Promise<T>
    try {
      result = run(controller.signal)
    } catch (error) {
      rejectOnce(error)
      return
    }
    result.then(resolveOnce, rejectOnce)
  })
}
