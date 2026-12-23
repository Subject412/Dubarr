import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  STALE_RELOAD_STORAGE_KEY,
  STALE_RELOAD_WINDOW_MS,
  installStaleAssetRecovery,
  type StaleReloadStorage,
} from '../lib/stale-recovery'

function memoryStorage(): StaleReloadStorage & { values: Map<string, string> } {
  const values = new Map<string, string>()
  return {
    values,
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => {
      values.set(key, value)
    },
  }
}

function deferred<T>() {
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((_resolve, rej) => {
    reject = rej
  })
  return { promise, reject }
}

const cleanups: Array<() => void> = []

function install(
  overrides: Partial<{
    storage: StaleReloadStorage | null
    reload: () => void
    now: () => number
  }> = {},
) {
  const storage =
    overrides.storage === undefined ? memoryStorage() : overrides.storage
  const reload = overrides.reload ?? vi.fn()
  const now = overrides.now ?? (() => 1_000_000)
  const uninstall = installStaleAssetRecovery({
    target: window,
    storage,
    reload,
    now,
  })
  cleanups.push(uninstall)
  return { storage, reload, now, uninstall }
}

function scriptError() {
  const script = document.createElement('script')
  document.body.append(script)
  script.dispatchEvent(new Event('error'))
  script.remove()
}

function linkError(rel: string) {
  const link = document.createElement('link')
  link.rel = rel
  document.body.append(link)
  link.dispatchEvent(new Event('error'))
  link.remove()
}

function chunkError(message: string) {
  window.dispatchEvent(new ErrorEvent('error', { message }))
}

function rejection(reason: unknown) {
  const event = new Event('unhandledrejection') as Event & { reason?: unknown }
  Object.defineProperty(event, 'reason', { value: reason })
  window.dispatchEvent(event)
}

afterEach(() => {
  while (cleanups.length) cleanups.pop()?.()
})

describe('installStaleAssetRecovery', () => {
  it('never reloads on a normal load or ordinary runtime errors', () => {
    const { reload, storage } = install()

    window.dispatchEvent(new Event('load'))
    window.dispatchEvent(new ErrorEvent('error', { message: 'boom' }))
    rejection(new Error('some rejected promise'))
    rejection('plain string rejection')
    const script = document.createElement('script')
    script.addEventListener('load', () => {})
    script.dispatchEvent(new Event('load'))

    expect(reload).not.toHaveBeenCalled()
    expect(storage?.getItem(STALE_RELOAD_STORAGE_KEY)).toBeNull()
  })

  it('reloads once on a script element error', () => {
    const { reload, storage } = install()

    scriptError()

    expect(reload).toHaveBeenCalledTimes(1)
    expect(storage?.getItem(STALE_RELOAD_STORAGE_KEY)).toBe('1000000')
  })

  it('reloads on stylesheet/modulepreload/preload link errors but not icon links', () => {
    for (const rel of ['stylesheet', 'modulepreload', 'preload']) {
      const { reload } = install()
      linkError(rel)
      expect(reload).toHaveBeenCalledTimes(1)
    }

    const { reload } = install()
    linkError('icon')
    linkError('shortcut icon')
    expect(reload).not.toHaveBeenCalled()
  })

  it('prevents default and reloads once on vite:preloadError', () => {
    const { reload } = install()

    const event = new Event('vite:preloadError', { cancelable: true })
    window.dispatchEvent(event)

    expect(event.defaultPrevented).toBe(true)
    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('reloads on known chunk-load error messages', () => {
    const messages = [
      'Failed to fetch dynamically imported module: http://127.0.0.1:8080/assets/index-old.js',
      'error loading dynamically imported module',
      'Importing a module script failed.',
      'Unable to preload CSS for /assets/foo.css',
      'Loading chunk 42 failed.',
    ]
    for (const message of messages) {
      const { reload } = install()
      chunkError(message)
      expect(reload).toHaveBeenCalledTimes(1)
    }
  })

  it('reloads on chunk-load signatures in unhandledrejection reasons', () => {
    const { reload } = install()
    rejection(new Error('Failed to fetch dynamically imported module: /assets/x.js'))
    expect(reload).toHaveBeenCalledTimes(1)

    const { reload: reloadString } = install()
    rejection('Unable to preload CSS for /assets/y.css')
    expect(reloadString).toHaveBeenCalledTimes(1)
  })

  it('guards to one reload per window, including across installs, then allows another', () => {
    let current = 1_000_000
    const now = () => current
    const storage = memoryStorage()
    const reload = vi.fn()

    install({ storage, reload, now })
    scriptError()
    expect(reload).toHaveBeenCalledTimes(1)

    // Multiple failures in the same failed load (and a fresh install) stay guarded.
    window.dispatchEvent(new Event('vite:preloadError', { cancelable: true }))
    chunkError('Failed to fetch dynamically imported module')
    expect(reload).toHaveBeenCalledTimes(1)

    install({ storage, reload, now })
    scriptError()
    expect(reload).toHaveBeenCalledTimes(1)

    // Still inside the window (one ms short).
    current += STALE_RELOAD_WINDOW_MS - 1
    scriptError()
    expect(reload).toHaveBeenCalledTimes(1)

    // Window expired: a later failure may recover again.
    current += 1
    scriptError()
    expect(reload).toHaveBeenCalledTimes(2)
  })

  it('treats future timestamps conservatively as blocked', () => {
    const storage = memoryStorage()
    storage.setItem(STALE_RELOAD_STORAGE_KEY, String(2_000_000))
    const reload = vi.fn()
    install({ storage, reload, now: () => 1_000_000 })

    scriptError()

    expect(reload).not.toHaveBeenCalled()
  })

  it('does not reload or throw when storage getItem throws', () => {
    const storage: StaleReloadStorage = {
      getItem: () => {
        throw new Error('blocked')
      },
      setItem: () => {},
    }
    const reload = vi.fn()
    install({ storage, reload })

    expect(() => scriptError()).not.toThrow()
    expect(reload).not.toHaveBeenCalled()
  })

  it('does not reload or throw when storage setItem throws', () => {
    const storage: StaleReloadStorage = {
      getItem: () => null,
      setItem: () => {
        throw new Error('quota')
      },
    }
    const reload = vi.fn()
    install({ storage, reload })

    expect(() => scriptError()).not.toThrow()
    expect(reload).not.toHaveBeenCalled()
  })

  it('does not reload when storage is unavailable (null)', () => {
    const reload = vi.fn()
    install({ storage: null, reload })

    expect(() => scriptError()).not.toThrow()
    expect(reload).not.toHaveBeenCalled()
  })

  it('does not reload on malformed stored values', () => {
    const storage = memoryStorage()
    storage.setItem(STALE_RELOAD_STORAGE_KEY, 'not-a-number')
    const reload = vi.fn()
    install({ storage, reload })

    scriptError()

    expect(reload).toHaveBeenCalledTimes(1)
  })

  it('cleanup removes every listener', () => {
    const { reload, uninstall } = install()
    uninstall()

    scriptError()
    linkError('stylesheet')
    const event = new Event('vite:preloadError', { cancelable: true })
    window.dispatchEvent(event)
    chunkError('Failed to fetch dynamically imported module')
    rejection(new Error('Importing a module script failed'))

    expect(event.defaultPrevented).toBe(false)
    expect(reload).not.toHaveBeenCalled()
  })

  it('does not reload on a rejected non-asset promise', async () => {
    const { reload } = install()
    const d = deferred<never>()
    const promise = d.promise
    d.reject(new Error('network down'))
    await promise.catch(() => {})

    expect(reload).not.toHaveBeenCalled()
  })
})
