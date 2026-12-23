import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import {
  useDashboardMuxQueue,
  useMuxQueue,
  usePreview,
  useSyncJob,
  useWatchFiles,
} from '../lib/hooks'
import { jsonResponse } from './helpers'

function wrapperFor(client: QueryClient) {
  return function Wrapper({ children }: { children: ReactNode }) {
    return <QueryClientProvider client={client}>{children}</QueryClientProvider>
  }
}

async function flush(ms = 0) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
}

function clientWithDefaultFocusOff(): QueryClient {
  // Mirrors main.tsx: the app default is refetchOnWindowFocus: false, so the
  // live hooks must opt in individually.
  return new QueryClient({
    defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } },
  })
}

async function expectRefetchesOnVisibility(
  useHook: () => unknown,
  body: unknown,
  status = 200,
) {
  vi.useFakeTimers()
  const client = clientWithDefaultFocusOff()
  const fetchMock = vi.fn(async () => jsonResponse(body, status))
  vi.stubGlobal('fetch', fetchMock)
  const { unmount } = renderHook(useHook, { wrapper: wrapperFor(client) })
  try {
    await flush()
    expect(fetchMock).toHaveBeenCalledTimes(1)

    // Well inside the 5 s staleTime: 'always' must refetch on return anyway.
    await flush(1_000)
    expect(fetchMock).toHaveBeenCalledTimes(1)

    await act(async () => {
      window.dispatchEvent(new Event('visibilitychange'))
    })
    await flush()
    expect(fetchMock).toHaveBeenCalledTimes(2)
  } finally {
    unmount()
    client.clear()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  }
}

const syncJob = {
  id: 1,
  status: 'done',
  vault_track_id: 1,
  target_library_cache_id: 1,
  calculated_offset_ms: 0,
}

describe('live queries refetch on window visibility', () => {
  it('useWatchFiles opts into refetchOnWindowFocus despite the app default', async () => {
    await expectRefetchesOnVisibility(
      () => useWatchFiles(),
      {
        watch_dir: '/watch',
        configured: true,
        scan_error: '',
        policy_error: '',
        items: [],
      },
    )
  })

  it('useSyncJob opts into refetchOnWindowFocus', async () => {
    await expectRefetchesOnVisibility(() => useSyncJob(1), syncJob)
  })

  it.each(['queued', 'running'])('useSyncJob polls every 1 s while %s', async (status) => {
    vi.useFakeTimers()
    const client = clientWithDefaultFocusOff()
    const fetchMock = vi.fn(async () => jsonResponse({ ...syncJob, status }))
    vi.stubGlobal('fetch', fetchMock)
    const { unmount } = renderHook(() => useSyncJob(1), { wrapper: wrapperFor(client) })
    try {
      await flush()
      expect(fetchMock).toHaveBeenCalledTimes(1)

      await flush(500)
      expect(fetchMock).toHaveBeenCalledTimes(1)
      await flush(500)
      expect(fetchMock).toHaveBeenCalledTimes(2)
      await flush(1_000)
      expect(fetchMock).toHaveBeenCalledTimes(3)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })

  it('useSyncJob polls every 1 s while a publish request is in flight', async () => {
    vi.useFakeTimers()
    const client = clientWithDefaultFocusOff()
    const fetchMock = vi.fn(async () =>
      jsonResponse({
        ...syncJob,
        status: 'ready_for_review',
        publish_requested_at: '2026-12-23T17:00:00Z',
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const { unmount } = renderHook(() => useSyncJob(1), { wrapper: wrapperFor(client) })
    try {
      await flush()
      expect(fetchMock).toHaveBeenCalledTimes(1)

      await flush(500)
      expect(fetchMock).toHaveBeenCalledTimes(1)
      await flush(500)
      expect(fetchMock).toHaveBeenCalledTimes(2)
      await flush(1_000)
      expect(fetchMock).toHaveBeenCalledTimes(3)
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })

  it.each(['done', 'ready_for_review', 'held', 'failed', 'cancelled'])(
    'useSyncJob stops polling in %s',
    async (status) => {
      vi.useFakeTimers()
      const client = clientWithDefaultFocusOff()
      const fetchMock = vi.fn(async () => jsonResponse({ ...syncJob, status }))
      vi.stubGlobal('fetch', fetchMock)
      const { unmount } = renderHook(() => useSyncJob(1), { wrapper: wrapperFor(client) })
      try {
        await flush()
        expect(fetchMock).toHaveBeenCalledTimes(1)

        await flush(10_000)
        expect(fetchMock).toHaveBeenCalledTimes(1)
      } finally {
        unmount()
        client.clear()
        vi.useRealTimers()
        vi.unstubAllGlobals()
      }
    },
  )

  it('useMuxQueue opts into refetchOnWindowFocus without firing the 12 s empty poll', async () => {
    await expectRefetchesOnVisibility(() => useMuxQueue(), { items: [] })
  })

  it('useDashboardMuxQueue opts into refetchOnWindowFocus', async () => {
    await expectRefetchesOnVisibility(() => useDashboardMuxQueue(), { items: [] })
  })

  it('usePreview opts into refetchOnWindowFocus', async () => {
    await expectRefetchesOnVisibility(
      () => usePreview(1, 0, true),
      { error: 'still generating' },
      409,
    )
  })

  it('pauses the 1 s active poll while hidden and refetches/resumes immediately when visible', async () => {
    vi.useFakeTimers()
    let visibility: DocumentVisibilityState = 'visible'
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => visibility,
    })
    const client = clientWithDefaultFocusOff()
    const activeListing = {
      watch_dir: '/watch',
      configured: true,
      scan_error: '',
      policy_error: '',
      items: [
        {
          path: '/watch/a.mkv',
          filename: 'a.mkv',
          file_size: 1,
          modified_at: '2026-12-23T17:00:00Z',
          candidate: {
            id: 1,
            status: 'extracting',
            matched: false,
            state: 'approved',
            state_reason: '',
            library_title: 'A',
            year: 2020,
            media_type: 'movie',
            season_number: null,
            episode_number: null,
            target_filename: '',
            target_path: '',
            arr_instance_id: 0,
            arr_instance_name: '',
            root_folder: '',
            parsed_title: 'A',
            parsed_year: 2020,
            target_languages: [],
            target_languages_known: true,
            vault_languages: [],
            tracks: [],
            language_assignments: [],
          },
        },
      ],
    }
    const fetchMock = vi.fn(async () => jsonResponse(activeListing))
    vi.stubGlobal('fetch', fetchMock)
    const { unmount } = renderHook(() => useWatchFiles(), { wrapper: wrapperFor(client) })
    try {
      await flush()
      expect(fetchMock).toHaveBeenCalledTimes(1)

      // Active extraction polls every second while visible.
      await flush(1_000)
      expect(fetchMock).toHaveBeenCalledTimes(2)

      visibility = 'hidden'
      await act(async () => {
        window.dispatchEvent(new Event('visibilitychange'))
      })
      await flush(10_000)
      expect(fetchMock).toHaveBeenCalledTimes(2)

      visibility = 'visible'
      await act(async () => {
        window.dispatchEvent(new Event('visibilitychange'))
      })
      await flush()
      expect(fetchMock).toHaveBeenCalledTimes(3)

      await flush(1_000)
      expect(fetchMock).toHaveBeenCalledTimes(4)
    } finally {
      unmount()
      client.clear()
      delete (document as unknown as { visibilityState?: DocumentVisibilityState }).visibilityState
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })
})
