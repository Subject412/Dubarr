import type { Health, SettingsEnvelope } from './api'

export type WaitForRestartOptions = {
  health: () => Promise<Pick<Health, 'status'>>
  /** Refetch GET /api/settings into the query cache and return the envelope. */
  refreshSettings: () => Promise<SettingsEnvelope>
  firstDelayMs?: number
  intervalMs?: number
  timeoutMs?: number
  now?: () => number
  sleep?: (ms: number) => Promise<void>
}

export type WaitForRestartResult = 'restarted' | 'timeout'

const DEFAULT_FIRST_DELAY_MS = 500
const DEFAULT_INTERVAL_MS = 1000
const DEFAULT_TIMEOUT_MS = 60_000

type AttemptOutcome<T> =
  | { kind: 'settled'; value: T }
  | { kind: 'failed' }
  | { kind: 'timeout' }

/**
 * Races one poll attempt against the remaining deadline. A request that hangs
 * (e.g. a dead socket while the old process exits) must not keep the dialog
 * on "Restarting…" past the timeout, so the timer wins and reports 'timeout'.
 */
function attemptBeforeDeadline<T>(
  attempt: Promise<T>,
  remainingMs: number,
): Promise<AttemptOutcome<T>> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const settled = attempt.then(
    (value): AttemptOutcome<T> => ({ kind: 'settled', value }),
    (): AttemptOutcome<T> => ({ kind: 'failed' }),
  )
  const timedOut = new Promise<AttemptOutcome<T>>((resolve) => {
    timer = setTimeout(() => resolve({ kind: 'timeout' }), Math.max(0, remainingMs))
  })
  return Promise.race([settled, timedOut]).finally(() => {
    if (timer !== undefined) clearTimeout(timer)
  })
}

/**
 * Polls the public health endpoint and then the settings envelope until the
 * new process answers healthy with no pending restart keys. Requiring both
 * closes the race where the old process briefly answers /api/health before its
 * listener closes. Network errors/401s during the gap are retried until the
 * deadline; each attempt is bounded by the remaining time, and the clock and
 * sleep are injectable so timeout tests stay deterministic.
 */
export async function waitForRestart({
  health,
  refreshSettings,
  firstDelayMs = DEFAULT_FIRST_DELAY_MS,
  intervalMs = DEFAULT_INTERVAL_MS,
  timeoutMs = DEFAULT_TIMEOUT_MS,
  now = () => Date.now(),
  sleep = (ms) => new Promise<void>((resolve) => setTimeout(resolve, ms)),
}: WaitForRestartOptions): Promise<WaitForRestartResult> {
  const deadline = now() + timeoutMs
  let delay = firstDelayMs
  while (now() < deadline) {
    const remaining = deadline - now()
    await sleep(Math.min(delay, remaining))
    delay = intervalMs
    if (now() >= deadline) break
    const outcome = await attemptBeforeDeadline(
      (async () => {
        const status = await health()
        if (status.status !== 'ok') return false
        const envelope = await refreshSettings()
        return (envelope.restart_required ?? []).length === 0
      })(),
      deadline - now(),
    )
    if (outcome.kind === 'timeout') return 'timeout'
    if (outcome.kind === 'settled' && outcome.value) return 'restarted'
  }
  return 'timeout'
}
