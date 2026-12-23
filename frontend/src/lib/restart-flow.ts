import { api } from './api'

/** Upper bound on the POST /api/system/restart acknowledgement. */
export const RESTART_REQUEST_TIMEOUT_MS = 15_000

const RESTART_REQUEST_TIMED_OUT = Symbol('restart-request-timed-out')

/**
 * Bounds `api.restart()` so a hung POST cannot leave the dialog on "Restarting…"
 * forever. A timeout is reported as 'timeout' (Retry/Reload); a refusal or
 * network rejection still throws so the caller renders the server's message.
 * The restart call is injectable so tests can drive the timeout without a
 * hanging fetch.
 */
export async function requestRestart(
  restart: () => Promise<unknown> = () => api.restart(),
  timeoutMs: number = RESTART_REQUEST_TIMEOUT_MS,
): Promise<'sent' | 'timeout'> {
  let timer: ReturnType<typeof setTimeout> | undefined
  try {
    await Promise.race([
      restart(),
      new Promise<never>((_, reject) => {
        timer = setTimeout(
          () => reject(RESTART_REQUEST_TIMED_OUT),
          timeoutMs,
        )
      }),
    ])
    return 'sent'
  } catch (err) {
    if (err === RESTART_REQUEST_TIMED_OUT) return 'timeout'
    throw err
  } finally {
    if (timer !== undefined) clearTimeout(timer)
  }
}
