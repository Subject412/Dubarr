import { act, renderHook } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { LiveProgress } from '../lib/api'
import {
  mergeLiveProgress,
  progressFraction,
  progressLabel,
  progressPercent,
  progressText,
  useMergedLiveProgress,
  useNow,
} from '../lib/live-progress'

describe('mergeLiveProgress', () => {
  const base: LiveProgress = {
    phase: 'extracting',
    label: 'Wrapping track 2 of 3',
    percent: 40,
    done: 2,
    total: 6,
    bytes_done: 200,
    bytes_total: 1_000,
    updated_at: '2026-12-23T17:00:00Z',
  }

  it('clears on an undefined sample and returns a fresh phase as-is', () => {
    expect(mergeLiveProgress(base, undefined)).toBeUndefined()
    expect(mergeLiveProgress(undefined, base)).toEqual(base)
  })

  it('never lowers percent, done or bytes_done within the same phase', () => {
    const merged = mergeLiveProgress(base, {
      phase: 'extracting',
      label: 'Still extracting',
      percent: 30,
      done: 1,
      total: 6,
      bytes_done: 100,
      bytes_total: 1_000,
      updated_at: '2026-12-23T17:00:02Z',
    })
    expect(merged).toEqual({
      ...base,
      label: 'Still extracting',
      updated_at: '2026-12-23T17:00:02Z',
    })
  })

  it('takes higher values and retains missing fields within the same phase', () => {
    const merged = mergeLiveProgress(base, {
      phase: 'extracting',
      label: 'Wrapping track 3 of 3',
      percent: 55.5,
      done: 3,
      bytes_done: 500,
    })
    expect(merged).toEqual({
      ...base,
      label: 'Wrapping track 3 of 3',
      percent: 55.5,
      done: 3,
      bytes_done: 500,
    })
  })

  it('resets numeric fields when the same-phase next sample has none', () => {
    const merged = mergeLiveProgress(base, {
      phase: 'extracting',
      label: 'Analysing',
      updated_at: '2026-12-23T17:00:05Z',
    })
    expect(merged).toEqual({
      phase: 'extracting',
      label: 'Analysing',
      updated_at: '2026-12-23T17:00:05Z',
    })
    expect(merged).not.toHaveProperty('percent')
    expect(merged).not.toHaveProperty('done')
    expect(merged).not.toHaveProperty('total')
    expect(merged).not.toHaveProperty('bytes_done')
    expect(merged).not.toHaveProperty('bytes_total')

    // A next sample with any numeric field keeps the monotonic merge.
    expect(
      mergeLiveProgress(base, { phase: 'extracting', label: 'Still', total: 8 }),
    ).toEqual({
      ...base,
      label: 'Still',
      total: 8,
    })
    expect(
      mergeLiveProgress(base, { phase: 'extracting', label: 'Still', done: 3 }),
    ).toEqual({
      ...base,
      label: 'Still',
      done: 3,
    })
  })

  it('replaces the value when the phase changes, resetting phase-local values', () => {
    const merged = mergeLiveProgress(base, {
      phase: 'verifying',
      label: 'Verifying',
      percent: 10,
      done: 1,
      total: 6,
      bytes_done: 10,
      bytes_total: 100,
    })
    expect(merged).toEqual({
      phase: 'verifying',
      label: 'Verifying',
      percent: 10,
      done: 1,
      total: 6,
      bytes_done: 10,
      bytes_total: 100,
    })
  })

  it('caps active percent below 100', () => {
    expect(
      mergeLiveProgress(undefined, { phase: 'extracting', label: 'Extracting', percent: 100 }),
    ).toEqual({ phase: 'extracting', label: 'Extracting', percent: 99 })
    expect(mergeLiveProgress(base, { phase: 'extracting', label: 'Extracting', percent: 120 })).toEqual({
      ...base,
      label: 'Extracting',
      percent: 99,
    })
  })
})

describe('useMergedLiveProgress', () => {
  const sample: LiveProgress = {
    phase: 'extracting',
    label: 'Wrapping track 2 of 3',
    percent: 40,
    updated_at: '2026-12-23T17:00:00Z',
  }

  it('folds within a key, clears on undefined and resets when the key changes', () => {
    const { result, rerender } = renderHook(
      ({ key, next }: { key: string | number | undefined; next: LiveProgress | undefined }) =>
        useMergedLiveProgress(key, next),
      { initialProps: { key: 'row-1', next: sample } as { key: string | number | undefined; next: LiveProgress | undefined } },
    )
    expect(result.current).toEqual(sample)

    // Same key: a lower same-phase sample never lowers the bar.
    rerender({
      key: 'row-1',
      next: { ...sample, label: 'Still extracting', percent: 25 },
    })
    expect(result.current).toEqual({ ...sample, label: 'Still extracting' })

    // Undefined clears back to the caller's fallback.
    rerender({ key: 'row-1', next: undefined })
    expect(result.current).toBeUndefined()

    // A new key starts a fresh bar, even at a lower percent.
    rerender({ key: 'row-2', next: sample })
    expect(result.current).toEqual(sample)
    rerender({
      key: 'row-3',
      next: { phase: 'extracting', label: 'Lower', percent: 10 },
    })
    expect(result.current).toEqual({ phase: 'extracting', label: 'Lower', percent: 10 })
  })
})

describe('progress formatting helpers', () => {
  it('floors and caps the display percent', () => {
    expect(progressPercent(undefined)).toBeNull()
    expect(progressPercent({ phase: 'extracting', label: 'x' })).toBeNull()
    expect(progressPercent({ phase: 'extracting', label: 'x', percent: 42.5 })).toBe(42)
    expect(progressPercent({ phase: 'extracting', label: 'x', percent: 100 })).toBe(99)
    expect(progressPercent({ phase: 'extracting', label: 'x', percent: -3 })).toBe(0)
  })

  it('prefers percent, then done/total, then bytes, then indeterminate', () => {
    expect(
      progressText({
        phase: 'extracting',
        label: 'x',
        percent: 42.5,
        done: 2,
        total: 6,
        bytes_done: 1,
        bytes_total: 2,
      }),
    ).toBe('42%')
    expect(progressText({ phase: 'analyzing', label: 'x', done: 2, total: 6 })).toBe('2 of 6')
    expect(
      progressText({
        phase: 'writing_vault',
        label: 'x',
        bytes_done: 1024 * 1024,
        bytes_total: 40 * 1024 * 1024,
      }),
    ).toBe('1.0 MiB of 40.0 MiB')
    expect(progressText({ phase: 'extracting', label: 'x' })).toBeNull()
    expect(progressText(undefined)).toBeNull()
  })

  it('derives a bar fraction capped for active work', () => {
    expect(progressFraction(undefined)).toBeNull()
    expect(progressFraction({ phase: 'extracting', label: 'x' })).toBeNull()
    expect(progressFraction({ phase: 'extracting', label: 'x', percent: 42.5 })).toBe(0.42)
    expect(progressFraction({ phase: 'extracting', label: 'x', percent: 100 })).toBe(0.99)
    expect(progressFraction({ phase: 'analyzing', label: 'x', done: 2, total: 6 })).toBeCloseTo(
      2 / 6,
    )
    expect(progressFraction({ phase: 'analyzing', label: 'x', done: 6, total: 6 })).toBe(0.99)
    expect(
      progressFraction({
        phase: 'writing_vault',
        label: 'x',
        bytes_done: 500,
        bytes_total: 1_000,
      }),
    ).toBe(0.5)
    expect(progressFraction({ phase: 'analyzing', label: 'x', done: 1, total: 0 })).toBeNull()
  })

  it('uses the fallback label only when progress has no label', () => {
    expect(progressLabel({ phase: 'extracting', label: 'Writing to vault' }, 'Extracting')).toBe(
      'Writing to vault',
    )
    expect(progressLabel({ phase: 'extracting', label: '' }, 'Extracting')).toBe('Extracting')
    expect(progressLabel(undefined, 'Starting')).toBe('Starting')
  })
})

describe('useNow', () => {
  it('ticks every second while active, stops when inactive and resyncs on reactivation', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:00Z'))
    try {
      const { result, rerender, unmount } = renderHook(({ active }) => useNow(active), {
        initialProps: { active: true },
      })
      const start = result.current
      expect(start).toBe(Date.parse('2026-12-23T17:00:00Z'))

      act(() => {
        vi.advanceTimersByTime(999)
      })
      expect(result.current).toBe(start)
      act(() => {
        vi.advanceTimersByTime(1)
      })
      expect(result.current).toBe(start + 1_000)
      act(() => {
        vi.advanceTimersByTime(1_000)
      })
      expect(result.current).toBe(start + 2_000)

      rerender({ active: false })
      act(() => {
        vi.advanceTimersByTime(5_000)
      })
      expect(result.current).toBe(start + 2_000)

      rerender({ active: true })
      act(() => {
        vi.advanceTimersByTime(0)
      })
      expect(result.current).toBe(start + 7_000)
      act(() => {
        vi.advanceTimersByTime(1_000)
      })
      expect(result.current).toBe(start + 8_000)
      unmount()
    } finally {
      vi.useRealTimers()
    }
  })

  it('stops ticking while hidden and resyncs immediately when visible again', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:00Z'))
    let visibility: DocumentVisibilityState = 'visible'
    Object.defineProperty(document, 'visibilityState', {
      configurable: true,
      get: () => visibility,
    })
    const start = Date.now()
    try {
      const { result, unmount } = renderHook(() => useNow(true))
      act(() => {
        vi.advanceTimersByTime(0)
      })
      expect(result.current).toBe(start)
      act(() => {
        vi.advanceTimersByTime(1_000)
      })
      expect(result.current).toBe(start + 1_000)

      visibility = 'hidden'
      act(() => {
        document.dispatchEvent(new Event('visibilitychange'))
      })
      act(() => {
        vi.advanceTimersByTime(5_000)
      })
      expect(result.current).toBe(start + 1_000)

      visibility = 'visible'
      act(() => {
        document.dispatchEvent(new Event('visibilitychange'))
      })
      expect(result.current).toBe(start + 6_000)
      act(() => {
        vi.advanceTimersByTime(1_000)
      })
      expect(result.current).toBe(start + 7_000)
      unmount()
    } finally {
      delete (document as unknown as { visibilityState?: DocumentVisibilityState }).visibilityState
      vi.useRealTimers()
    }
  })

  it('resyncs immediately when the tab becomes visible', () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:00Z'))
    const start = Date.now()
    try {
      const { result, unmount } = renderHook(() => useNow(true))
      expect(result.current).toBe(start)
      act(() => {
        vi.setSystemTime(start + 12_000)
      })
      expect(result.current).toBe(start)
      act(() => {
        document.dispatchEvent(new Event('visibilitychange'))
      })
      expect(result.current).toBe(start + 12_000)
      unmount()
    } finally {
      vi.useRealTimers()
    }
  })
})
