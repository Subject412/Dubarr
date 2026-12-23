import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { WatchFilesResponse } from '../lib/api'
import {
  expectWatchFilesAutoMatch,
  queryKeys,
  useWatchFiles,
  WATCH_FILES_WAKE_POLL_WINDOW_MS,
} from '../lib/hooks'
import { jsonResponse } from '../test/helpers'

function listing(
  autoMatch?: { active: boolean; queued: number },
  watchScan?: WatchFilesResponse['watch_scan'],
): WatchFilesResponse {
  return {
    watch_dir: '/watch',
    configured: true,
    scan_error: '',
    policy_error: '',
    items: [],
    ...(autoMatch ? { auto_match: autoMatch } : {}),
    ...(watchScan ? { watch_scan: watchScan } : {}),
  }
}

function setupPolling(
  answer: (call: number) => WatchFilesResponse,
  useHook: () => ReturnType<typeof useWatchFiles>,
) {
  let calls = 0
  const fetchMock = vi.fn(async () => {
    calls += 1
    return jsonResponse(answer(calls))
  })
  vi.stubGlobal('fetch', fetchMock)
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  )
  const rendered = renderHook(useHook, { wrapper })
  return { ...rendered, client, calls: () => calls }
}

async function flush(ms = 0) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
}

describe('useWatchFiles live poll policy', () => {
  it('runs the idle slow poll and flips to 2 s once a later response reports active', async () => {
    vi.useFakeTimers()
    const { calls, client, unmount } = setupPolling(
      (call) => {
        if (call === 1) return listing() // auto_match absent reads as inactive
        if (call === 2) return listing({ active: false, queued: 0 })
        return listing({ active: true, queued: 2 })
      },
      () => useWatchFiles(undefined, { idlePoll: true }),
    )
    try {
      await flush()
      expect(calls()).toBe(1)

      await flush(4_999)
      expect(calls()).toBe(1)
      await flush(1)
      expect(calls()).toBe(2)

      await flush(5_000)
      expect(calls()).toBe(3)

      await flush(1_999)
      expect(calls()).toBe(3)
      await flush(1)
      expect(calls()).toBe(4)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('keeps 2 s polling through the wake window after an inactive refetch, then drops to 5 s idle', async () => {
    vi.useFakeTimers()
    const { calls, client, unmount } = setupPolling(
      () => listing({ active: false, queued: 0 }),
      () => useWatchFiles(undefined, { idlePoll: true }),
    )
    try {
      await flush()
      expect(calls()).toBe(1)

      await act(async () => {
        expectWatchFilesAutoMatch(client)
        await client.invalidateQueries({ queryKey: queryKeys.watchFiles })
      })
      expect(calls()).toBe(2)

      // The immediate refetch returned active:false, but the window stays open.
      await flush(1_999)
      expect(calls()).toBe(2)
      await flush(1)
      expect(calls()).toBe(3)

      // Keep the 2 s cadence through the 15 s window (ticks at 4..14 s).
      await flush(10_000)
      expect(calls()).toBe(8)
      await flush(2_000) // t=14 s
      expect(calls()).toBe(9)
      await flush(2_000) // t=16 s: the last 2 s-scheduled tick; now past the window
      expect(calls()).toBe(10)

      // After the window expires, an inactive response settles at 5 s idle.
      const beforeIdle = calls()
      await flush(4_000)
      expect(calls()).toBe(beforeIdle)
      await flush(1_000)
      expect(calls()).toBe(beforeIdle + 1)
      expect(WATCH_FILES_WAKE_POLL_WINDOW_MS).toBe(15_000)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('polls an active response every 2 s', async () => {
    vi.useFakeTimers()
    const { calls, client, unmount } = setupPolling(
      () => listing({ active: true, queued: 1 }),
      () => useWatchFiles(undefined, { idlePoll: true }),
    )
    try {
      await flush()
      expect(calls()).toBe(1)
      await flush(1_999)
      expect(calls()).toBe(1)
      await flush(1)
      expect(calls()).toBe(2)
      await flush(2_000)
      expect(calls()).toBe(3)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('polls every 2 s while the scanner is scanning or files settle, then returns to 5 s idle', async () => {
    vi.useFakeTimers()
    const { calls, client, unmount } = setupPolling(
      (call) => {
        if (call === 1) {
          return listing(undefined, {
            scanning: true,
            pending_stability: 0,
            stability_window_ms: 4_000,
          })
        }
        if (call === 2) {
          return listing(undefined, {
            scanning: false,
            pending_stability: 2,
            stability_window_ms: 4_000,
          })
        }
        return listing(undefined, {
          scanning: false,
          pending_stability: 0,
          stability_window_ms: 4_000,
        })
      },
      () => useWatchFiles(undefined, { idlePoll: true }),
    )
    try {
      await flush()
      expect(calls()).toBe(1)

      await flush(1_999)
      expect(calls()).toBe(1)
      await flush(1)
      expect(calls()).toBe(2)

      await flush(2_000)
      expect(calls()).toBe(3)

      // Scan idle again: the existing 5 s idle poll resumes.
      await flush(4_999)
      expect(calls()).toBe(3)
      await flush(1)
      expect(calls()).toBe(4)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('does not enable Dashboard polling for scan-only status', async () => {
    vi.useFakeTimers()
    const { calls, client, unmount } = setupPolling(
      () =>
        listing(undefined, {
          scanning: true,
          pending_stability: 3,
          stability_window_ms: 4_000,
        }),
      () => useWatchFiles(),
    )
    try {
      await flush()
      expect(calls()).toBe(1)
      await flush(60_000)
      expect(calls()).toBe(1)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('keeps Dashboard non-polling when idle with default options', async () => {
    vi.useFakeTimers()
    const { calls, client, unmount } = setupPolling(
      () => listing({ active: false, queued: 0 }),
      () => useWatchFiles(),
    )
    try {
      await flush()
      expect(calls()).toBe(1)
      await flush(60_000)
      expect(calls()).toBe(1)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('extends the wake window on another signal and never shortens it', async () => {
    vi.useFakeTimers()
    const { calls, client, unmount } = setupPolling(
      () => listing({ active: false, queued: 0 }),
      () => useWatchFiles(undefined, { idlePoll: true }),
    )
    try {
      await flush()
      const base = Date.now()
      expect(calls()).toBe(1)

      await act(async () => {
        expectWatchFilesAutoMatch(client, base)
        expectWatchFilesAutoMatch(client, base + 10_000)
        expectWatchFilesAutoMatch(client, base + 1_000) // must not shorten to base + 16 s
        await client.invalidateQueries({ queryKey: queryKeys.watchFiles })
      })
      expect(calls()).toBe(2)

      // At 16 s the first signal's window would have expired, but the extended
      // window stays open to 25 s, so the next gap remains 2 s rather than idle.
      await flush(16_000)
      expect(calls()).toBe(10)
      await flush(2_000)
      expect(calls()).toBe(11)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
    }
  })

  it('stores the wake window per QueryClient', async () => {
    vi.useFakeTimers()
    const fetchMock = vi.fn(async () => jsonResponse(listing({ active: false, queued: 0 })))
    vi.stubGlobal('fetch', fetchMock)
    const clientA = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const clientB = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const wrapperFor = (client: QueryClient) =>
      function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>
      }
    const a = renderHook(() => useWatchFiles(undefined, { idlePoll: true }), {
      wrapper: wrapperFor(clientA),
    })
    const b = renderHook(() => useWatchFiles(undefined, { idlePoll: true }), {
      wrapper: wrapperFor(clientB),
    })
    const totalCalls = () => fetchMock.mock.calls.length
    try {
      await flush()
      expect(totalCalls()).toBe(2)

      await act(async () => {
        expectWatchFilesAutoMatch(clientA)
        await clientA.invalidateQueries({ queryKey: queryKeys.watchFiles })
        await clientB.invalidateQueries({ queryKey: queryKeys.watchFiles })
      })
      expect(totalCalls()).toBe(4)

      // A's window is open (2 s); B has no window and drops to 5 s idle.
      await flush(2_000)
      expect(totalCalls()).toBe(5)
      await flush(2_000)
      expect(totalCalls()).toBe(6)
      // B's idle poll fires at 5 s only; A's next 2 s tick is at 6 s.
      await flush(1_000)
      expect(totalCalls()).toBe(7)
      await flush(1_000)
      expect(totalCalls()).toBe(8)
    } finally {
      a.unmount()
      b.unmount()
      clientA.clear()
      clientB.clear()
      vi.useRealTimers()
    }
  })
})
