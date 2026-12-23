/**
 * Where a source sample must play for a given film position (#253).
 *
 * The engine records `offset_ms = t_target − t_source`, and a source sample
 * starts `sourceLeadMs` before the preview window. Moving the source by the
 * operator's shift changes only the source's read head:
 *
 *   t_source = videoTime + sourceLeadMs/1000 − shiftMs/1000
 *
 * The result is clamped to the sample: seeking past the end makes the browser
 * hold the last frame, which can look like sync when it is only exhaustion.
 * A clamped result is reported so the bench can say the source has no audio at
 * this point instead of publishing a hint from a silent track.
 */
export type SourceTime = {
  /** The source sample's own playback position, seconds. */
  timeSec: number
  /** The formula pointed outside the sample and was clamped to it. */
  clamped: boolean
}

/**
 * Map the master video position to a source audio position. `sampleLenMs` is
 * the source sample's own extent; 0 means unknown, and only the lower bound is
 * clamped because an unmeasured extent must not become a fake end.
 */
export function sourceTimeSec(
  videoTimeSec: number,
  sourceLeadMs: number,
  shiftMs: number,
  sampleLenMs = 0,
): SourceTime {
  const wanted = videoTimeSec + (sourceLeadMs - shiftMs) / 1000
  const maxSec = sampleLenMs > 0 ? sampleLenMs / 1000 : Number.POSITIVE_INFINITY
  const timeSec = Math.min(Math.max(wanted, 0), maxSec)
  return { timeSec, clamped: timeSec !== wanted }
}
