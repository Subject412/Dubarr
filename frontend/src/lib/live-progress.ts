import { useEffect, useState } from 'react'
import type { LiveProgress } from './api'
import { formatBytes } from './dashboard'

/**
 * Active progress is displayed below 100 until the row/phase ends, matching
 * the server's 99.0 cap and keeping a stale 100 sample from reading finished.
 */
export const MAX_ACTIVE_PROGRESS_PERCENT = 99

function finiteNumber(value: number | undefined): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined
}

function clampPercent(value: number): number {
  return Math.min(MAX_ACTIVE_PROGRESS_PERCENT, Math.max(0, value))
}

function normalizeProgress(progress: LiveProgress): LiveProgress {
  const percent = finiteNumber(progress.percent)
  if (percent === undefined) return progress
  return { ...progress, percent: clampPercent(percent) }
}

function maxDefined(a: number | undefined, b: number | undefined): number | undefined {
  if (a === undefined) return b
  if (b === undefined) return a
  return Math.max(a, b)
}

/**
 * Folds a sampled live-progress value into the previous one. Within one phase
 * percent, done and bytes_done only move forward (a stale/lower sample is
 * ignored); a different phase starts a fresh bar/label; `undefined` clears the
 * progress so callers fall back to the persisted stage badge.
 */
export function mergeLiveProgress(
  prev: LiveProgress | undefined,
  next: LiveProgress | undefined,
): LiveProgress | undefined {
  if (next === undefined) return undefined
  const cleanNext = normalizeProgress(next)
  if (prev === undefined || prev.phase !== cleanNext.phase) return cleanNext

  const cleanPrev = normalizeProgress(prev)
  const hasNumeric =
    cleanNext.percent !== undefined ||
    cleanNext.done !== undefined ||
    cleanNext.total !== undefined ||
    cleanNext.bytes_done !== undefined ||
    cleanNext.bytes_total !== undefined
  const updatedAt = cleanNext.updated_at ?? cleanPrev.updated_at
  if (!hasNumeric) {
    // A label-only sample in the same phase (e.g. analysis falling back to
    // whole-track and restarting its counts) drops the old numbers so the bar
    // never stays stuck at the previous phase's high-water mark.
    const reset: LiveProgress = {
      phase: cleanNext.phase,
      label: cleanNext.label ?? cleanPrev.label,
    }
    if (updatedAt !== undefined) reset.updated_at = updatedAt
    return reset
  }
  const percent = maxDefined(cleanPrev.percent, cleanNext.percent)
  const done = maxDefined(cleanPrev.done, cleanNext.done)
  const total = cleanNext.total ?? cleanPrev.total
  const bytesDone = maxDefined(cleanPrev.bytes_done, cleanNext.bytes_done)
  const bytesTotal = cleanNext.bytes_total ?? cleanPrev.bytes_total

  const merged: LiveProgress = {
    phase: cleanNext.phase,
    label: cleanNext.label ?? cleanPrev.label,
  }
  if (percent !== undefined) merged.percent = percent
  if (done !== undefined) merged.done = done
  if (total !== undefined) merged.total = total
  if (bytesDone !== undefined) merged.bytes_done = bytesDone
  if (bytesTotal !== undefined) merged.bytes_total = bytesTotal
  if (updatedAt !== undefined) merged.updated_at = updatedAt
  return merged
}

/**
 * Holds one keyed live-progress sample, folding each polled value into the
 * previous one via {@link mergeLiveProgress}. A new key (row/job/scene) starts a
 * fresh bar and a missing sample clears back to the caller's fallback.
 */
export function useMergedLiveProgress(
  key: string | number | undefined,
  next: LiveProgress | undefined,
): LiveProgress | undefined {
  const [state, setState] = useState<{
    key: string | number | undefined
    sample: LiveProgress | undefined
    value: LiveProgress | undefined
  }>(() => ({ key, sample: next, value: mergeLiveProgress(undefined, next) }))
  if (state.key !== key || state.sample !== next) {
    const value = mergeLiveProgress(state.key === key ? state.value : undefined, next)
    setState({ key, sample: next, value })
    return value
  }
  return state.value
}

/** Whole-number display percent, floored and capped at 99 while active. */
export function progressPercent(progress?: LiveProgress): number | null {
  const percent = finiteNumber(progress?.percent)
  if (percent === undefined) return null
  return Math.floor(clampPercent(percent))
}

function clampFraction(value: number): number {
  if (!Number.isFinite(value)) return 0
  return Math.min(MAX_ACTIVE_PROGRESS_PERCENT / 100, Math.max(0, value))
}

/** Bar fraction 0..0.99, or null when the sample is indeterminate. */
export function progressFraction(progress?: LiveProgress): number | null {
  if (!progress) return null
  const percent = progressPercent(progress)
  if (percent !== null) return clampFraction(percent / 100)
  const done = finiteNumber(progress.done)
  const total = finiteNumber(progress.total)
  if (done !== undefined && total !== undefined && total > 0) {
    return clampFraction(done / total)
  }
  const bytesDone = finiteNumber(progress.bytes_done)
  const bytesTotal = finiteNumber(progress.bytes_total)
  if (bytesDone !== undefined && bytesTotal !== undefined && bytesTotal > 0) {
    return clampFraction(bytesDone / bytesTotal)
  }
  return null
}

/**
 * Deterministic text for a progress sample: percent first, then done/total,
 * then bytes. Null means the sample is label-only (indeterminate).
 */
export function progressText(progress?: LiveProgress): string | null {
  if (!progress) return null
  const percent = progressPercent(progress)
  if (percent !== null) return `${percent}%`
  if (progress.done !== undefined && progress.total !== undefined) {
    return `${progress.done} of ${progress.total}`
  }
  if (progress.bytes_done !== undefined && progress.bytes_total !== undefined) {
    return `${formatBytes(progress.bytes_done)} of ${formatBytes(progress.bytes_total)}`
  }
  return null
}

/** The progress label, falling back to the caller's stage/status wording. */
export function progressLabel(
  progress: LiveProgress | undefined,
  fallbackLabel: string,
): string {
  const label = progress?.label?.trim()
  return label ? progress!.label : fallbackLabel
}

/**
 * A locally ticking clock for elapsed labels. Ticks only while `active`, stops
 * when the work ends, and resyncs immediately when the tab becomes visible
 * again after being hidden.
 */
export function useNow(active: boolean, intervalMs = 1_000): number {
  const [now, setNow] = useState(() => Date.now())

  useEffect(() => {
    if (!active) return
    let sync: ReturnType<typeof setTimeout> | undefined
    let timer: ReturnType<typeof setInterval> | undefined
    const startTicker = () => {
      if (timer !== undefined) return
      timer = setInterval(() => setNow(Date.now()), intervalMs)
    }
    const stopTicker = () => {
      if (timer === undefined) return
      clearInterval(timer)
      timer = undefined
    }
    const isHidden = () => document.visibilityState === 'hidden'

    if (!isHidden()) {
      // Resync on becoming active without a synchronous state update in the
      // effect body; the 0 ms tick lands before the next visible second.
      sync = setTimeout(() => setNow(Date.now()), 0)
      startTicker()
    }

    const onVisibility = () => {
      if (isHidden()) {
        stopTicker()
        return
      }
      setNow(Date.now())
      startTicker()
    }
    document.addEventListener('visibilitychange', onVisibility)
    return () => {
      if (sync !== undefined) clearTimeout(sync)
      stopTicker()
      document.removeEventListener('visibilitychange', onVisibility)
    }
  }, [active, intervalMs])

  return now
}
