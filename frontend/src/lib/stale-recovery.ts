/**
 * Stale-tab recovery after a Dubarr rebuild.
 *
 * Once the SPA has booted, a rebuild replaces the hashed entry/chunk files on
 * disk; an already-open tab that tries to load a lazy chunk or preload a CSS
 * file then fails against the new index/404. This helper reloads the tab once
 * (guarded by sessionStorage for one minute) so it picks up the fresh index.
 *
 * An initial module-script failure before main.tsx can execute is not covered
 * here: that path is handled by the backend serving a real 404 for missing
 * hashed assets and the browser revalidating `/` (ETag/no-cache).
 */

export const STALE_RELOAD_STORAGE_KEY = 'dubarr.stale-asset-reload'
export const STALE_RELOAD_WINDOW_MS = 60_000

export interface StaleReloadStorage {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
}

export interface StaleAssetRecoveryOptions {
  /** Event target that receives script/link/chunk failures. Defaults to `window`. */
  target?: Window
  /**
   * Storage used to remember the last reload attempt. Defaults to
   * `window.sessionStorage` resolved inside try/catch; pass `null` to disable
   * reloads when storage is unavailable.
   */
  storage?: StaleReloadStorage | null
  reload?: () => void
  now?: () => number
}

const CHUNK_LOAD_PATTERNS = [
  'failed to fetch dynamically imported module',
  'error loading dynamically imported module',
  'importing a module script failed',
  'unable to preload css',
]
const LOADING_CHUNK_PATTERN = /loading chunk \S+ failed/i

function isChunkLoadMessage(message: string): boolean {
  const lower = message.toLowerCase()
  if (CHUNK_LOAD_PATTERNS.some((signature) => lower.includes(signature))) {
    return true
  }
  return LOADING_CHUNK_PATTERN.test(message)
}

function isAssetElement(target: EventTarget | null): boolean {
  if (
    typeof HTMLScriptElement !== 'undefined' &&
    target instanceof HTMLScriptElement
  ) {
    return true
  }
  if (typeof HTMLLinkElement !== 'undefined' && target instanceof HTMLLinkElement) {
    const rel = (target.getAttribute('rel') ?? target.rel ?? '').toLowerCase()
    return rel
      .split(/\s+/)
      .some(
        (token) =>
          token === 'stylesheet' ||
          token === 'modulepreload' ||
          token === 'preload',
      )
  }
  return false
}

function reasonMessage(reason: unknown): string | undefined {
  if (typeof reason === 'string') return reason
  if (reason instanceof Error) return reason.message
  if (
    typeof reason === 'object' &&
    reason !== null &&
    'message' in reason &&
    typeof (reason as { message?: unknown }).message === 'string'
  ) {
    return (reason as { message: string }).message
  }
  return undefined
}

function resolveDefaultStorage(): StaleReloadStorage | null {
  try {
    return typeof window !== 'undefined' ? window.sessionStorage : null
  } catch {
    return null
  }
}

/**
 * Installs listeners for script/chunk load failures and reloads the page at
 * most once per `STALE_RELOAD_WINDOW_MS`. Returns a cleanup function that
 * removes every listener.
 */
export function installStaleAssetRecovery(
  options: StaleAssetRecoveryOptions = {},
): () => void {
  const target = options.target ?? window
  const storage =
    options.storage === undefined ? resolveDefaultStorage() : options.storage
  const reload = options.reload ?? (() => window.location.reload())
  const now = options.now ?? (() => Date.now())

  const attemptReload = () => {
    if (!storage) return

    let raw: string | null
    try {
      raw = storage.getItem(STALE_RELOAD_STORAGE_KEY)
    } catch {
      return
    }

    const current = now()
    if (raw !== null && raw.trim() !== '') {
      const last = Number(raw)
      // A numeric timestamp inside the window (including a future timestamp
      // from a clock jump) blocks the reload.
      if (!Number.isNaN(last) && current - last < STALE_RELOAD_WINDOW_MS) {
        return
      }
    }

    try {
      storage.setItem(STALE_RELOAD_STORAGE_KEY, String(current))
    } catch {
      return
    }

    try {
      reload()
    } catch {
      // A failing reload must never escape the listener.
    }
  }

  const onVitePreloadError = (event: Event) => {
    event.preventDefault?.()
    attemptReload()
  }

  const onError = (event: Event) => {
    if (isAssetElement(event.target)) {
      attemptReload()
      return
    }
    const message = 'message' in event ? (event as ErrorEvent).message : undefined
    if (typeof message === 'string' && isChunkLoadMessage(message)) {
      attemptReload()
    }
  }

  const onUnhandledRejection = (event: Event) => {
    const reason = (event as { reason?: unknown }).reason
    const message = reasonMessage(reason)
    if (message !== undefined && isChunkLoadMessage(message)) {
      attemptReload()
    }
  }

  target.addEventListener('vite:preloadError', onVitePreloadError)
  target.addEventListener('error', onError, true)
  target.addEventListener('unhandledrejection', onUnhandledRejection)

  return () => {
    target.removeEventListener('vite:preloadError', onVitePreloadError)
    target.removeEventListener('error', onError, true)
    target.removeEventListener('unhandledrejection', onUnhandledRejection)
  }
}
