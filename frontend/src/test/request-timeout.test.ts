import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../lib/api'
import { LibraryRefreshError, refreshLibrary } from '../lib/library'
import {
  DEFAULT_REQUEST_TIMEOUT_MS,
  LONG_REQUEST_TIMEOUT_MS,
  RequestTimeoutError,
  withTimeout,
} from '../lib/request-timeout'

/** A fetch stub that stays pending until its signal aborts. */
function hangingFetch() {
  const signals: AbortSignal[] = []
  const fetchMock = vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
    const signal = init?.signal
    if (signal) signals.push(signal)
    return new Promise<Response>((_resolve, reject) => {
      const abort = () =>
        reject(signal?.reason ?? new DOMException('The operation was aborted.', 'AbortError'))
      if (signal?.aborted) {
        abort()
        return
      }
      signal?.addEventListener('abort', abort, { once: true })
    })
  })
  return { fetchMock, signals }
}

afterEach(() => {
  vi.useRealTimers()
})

describe('withTimeout', () => {
  it('resolves before the deadline and clears its timer', async () => {
    vi.useFakeTimers()
    let resolveRun!: (value: string) => void
    const runPromise = new Promise<string>((resolve) => {
      resolveRun = resolve
    })
    const pending = withTimeout(1_000, undefined, () => runPromise)
    await vi.advanceTimersByTimeAsync(500)
    resolveRun('done')
    await expect(pending).resolves.toBe('done')
    await vi.advanceTimersByTimeAsync(1_000)
    expect(vi.getTimerCount()).toBe(0)
  })

  it('rejects with RequestTimeoutError at the deadline even if run ignores the signal', async () => {
    vi.useFakeTimers()
    let received: AbortSignal | undefined
    const pending = withTimeout(1_000, undefined, (signal) => {
      received = signal
      return new Promise<string>(() => {})
    })
    const observed = pending.then(
      () => null,
      (error: unknown) => error,
    )
    await vi.advanceTimersByTimeAsync(999)
    expect(received?.aborted).toBe(false)
    await vi.advanceTimersByTimeAsync(1)
    const error = await observed
    expect(error).toBeInstanceOf(RequestTimeoutError)
    expect((error as Error).message).toMatch(/timed out after 1s/i)
    expect(received?.aborted).toBe(true)
    expect(vi.getTimerCount()).toBe(0)
  })

  it('rethrows a caller abort unchanged and cleans up its listener', async () => {
    vi.useFakeTimers()
    const abort = new AbortController()
    const removeSpy = vi.spyOn(abort.signal, 'removeEventListener')
    let received: AbortSignal | undefined
    const pending = withTimeout(60_000, abort.signal, (signal) => {
      received = signal
      return new Promise<string>(() => {})
    })
    const observed = pending.then(
      () => null,
      (error: unknown) => error,
    )
    const callerError = new DOMException('caller aborted', 'AbortError')
    abort.abort(callerError)
    const error = await observed
    expect(error).toBe(callerError)
    expect(error).not.toBeInstanceOf(RequestTimeoutError)
    expect(received?.aborted).toBe(true)
    expect(removeSpy).toHaveBeenCalledWith('abort', expect.any(Function))
    await vi.advanceTimersByTimeAsync(60_000)
    expect(vi.getTimerCount()).toBe(0)
    removeSpy.mockRestore()
  })

  it('rejects immediately with the caller reason when the signal is already aborted', async () => {
    vi.useFakeTimers()
    const abort = new AbortController()
    const reason = new DOMException('already gone', 'AbortError')
    abort.abort(reason)
    const run = vi.fn(() => Promise.resolve('never'))
    const error = await withTimeout(1_000, abort.signal, run).then(
      () => null,
      (caught: unknown) => caught,
    )
    expect(error).toBe(reason)
    expect(vi.getTimerCount()).toBe(0)
  })
})

describe('api request timeouts', () => {
  it('bounds api.health by the default timeout and aborts fetch', async () => {
    vi.useFakeTimers()
    const { fetchMock, signals } = hangingFetch()
    vi.stubGlobal('fetch', fetchMock)
    const observed = api.health().then(
      () => null,
      (error: unknown) => error,
    )
    await vi.advanceTimersByTimeAsync(DEFAULT_REQUEST_TIMEOUT_MS)
    const error = await observed
    expect(error).toBeInstanceOf(RequestTimeoutError)
    expect(signals).toHaveLength(1)
    expect(signals[0]?.aborted).toBe(true)
    expect(vi.getTimerCount()).toBe(0)
  })

  it('clears the timer when fetch resolves so a late deadline does not abort it', async () => {
    vi.useFakeTimers()
    let signal: AbortSignal | undefined
    const fetchMock = vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      signal = init?.signal ?? undefined
      return {
        status: 200,
        ok: true,
        json: async () => ({ status: 'ok' }),
      } as Response
    })
    vi.stubGlobal('fetch', fetchMock)
    await expect(api.health()).resolves.toMatchObject({ status: 'ok' })
    expect(signal?.aborted).toBe(false)
    await vi.advanceTimersByTimeAsync(DEFAULT_REQUEST_TIMEOUT_MS + 1_000)
    expect(signal?.aborted).toBe(false)
    expect(vi.getTimerCount()).toBe(0)
  })

  it('gives identifyImportItem the long timeout without sending timeoutMs to fetch', async () => {
    vi.useFakeTimers()
    const { fetchMock, signals } = hangingFetch()
    vi.stubGlobal('fetch', fetchMock)
    let settled = false
    const observed = api.identifyImportItem(7).then(
      (value) => {
        settled = true
        return value
      },
      (error: unknown) => {
        settled = true
        return error
      },
    )
    const init = fetchMock.mock.calls[0]?.[1] as Record<string, unknown> | undefined
    expect(init).toBeDefined()
    expect('timeoutMs' in (init ?? {})).toBe(false)
    expect(init?.signal).toBeInstanceOf(AbortSignal)
    await vi.advanceTimersByTimeAsync(DEFAULT_REQUEST_TIMEOUT_MS + 1_000)
    expect(settled).toBe(false)
    await vi.advanceTimersByTimeAsync(
      LONG_REQUEST_TIMEOUT_MS - DEFAULT_REQUEST_TIMEOUT_MS - 1_000,
    )
    const error = await observed
    expect(error).toBeInstanceOf(RequestTimeoutError)
    expect(signals[0]?.aborted).toBe(true)
    expect(vi.getTimerCount()).toBe(0)
  })

  it('still propagates an identifyImportItem caller abort immediately', async () => {
    vi.useFakeTimers()
    const { fetchMock } = hangingFetch()
    vi.stubGlobal('fetch', fetchMock)
    const abort = new AbortController()
    const observed = api.identifyImportItem(7, { signal: abort.signal }).then(
      () => null,
      (error: unknown) => error,
    )
    const callerError = new DOMException('closed', 'AbortError')
    abort.abort(callerError)
    const error = await observed
    expect(error).toBe(callerError)
    expect(error).not.toBeInstanceOf(RequestTimeoutError)
    await vi.advanceTimersByTimeAsync(LONG_REQUEST_TIMEOUT_MS)
    expect(vi.getTimerCount()).toBe(0)
  })
})

describe('library.ts raw fetch helpers', () => {
  it('bounds refreshLibrary by the default timeout and aborts fetch', async () => {
    vi.useFakeTimers()
    const { fetchMock, signals } = hangingFetch()
    vi.stubGlobal('fetch', fetchMock)
    const observed = refreshLibrary('radarr').then(
      () => null,
      (error: unknown) => error,
    )
    await vi.advanceTimersByTimeAsync(DEFAULT_REQUEST_TIMEOUT_MS)
    const error = await observed
    expect(error).toBeInstanceOf(RequestTimeoutError)
    expect(signals[0]?.aborted).toBe(true)
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/library/refresh',
      expect.objectContaining({ method: 'POST', body: JSON.stringify({ kind: 'radarr' }) }),
    )
    expect(vi.getTimerCount()).toBe(0)
  })

  it('still surfaces a busy 409 as LibraryRefreshError with code busy', async () => {
    const fetchMock = vi.fn(async () => ({
      status: 409,
      ok: false,
      json: async () => ({ error: 'a sync pass is already running', code: 'busy' }),
    })) as unknown as typeof fetch
    vi.stubGlobal('fetch', fetchMock)
    const error = await refreshLibrary('').then(
      () => null,
      (caught: unknown) => caught,
    )
    expect(error).toBeInstanceOf(LibraryRefreshError)
    expect(error).toMatchObject({
      status: 409,
      code: 'busy',
      message: 'a sync pass is already running',
    })
  })
})
