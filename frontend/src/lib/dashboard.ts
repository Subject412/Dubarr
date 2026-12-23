// Pure Dashboard helpers (#549): queue buckets, poll policies, running work,
// the language-breakdown rule and byte formatting. Kept free of React/hooks so
// the formulas are unit-tested without a query client or timers.
import type {
  LiveProgress,
  MuxQueueItem,
  MuxQueueResponse,
  WatchFile,
  WatchFileCandidate,
  WatchFilesResponse,
} from './api'
import { mediaHeading } from './library-import-identify'
import { extractionStageLabel } from './library-import-progress'

/** The four disjoint Library Import decision buckets of Dashboard D3. */
export type DashboardImportBuckets = {
  /** No candidate yet, or not_picked_up / not_identified / not_in_library / needs_match. */
  identification: number
  /** pending ready/nothing_wanted with an unfixable track whose language is empty. */
  language: number
  /** ready with no language gap. */
  ready: number
  /** multi_episode_parked / target_missing / source_unreadable / nothing_wanted without gap / other pending. */
  parked: number
}

const identificationStates = new Set([
  'not_picked_up',
  'not_identified',
  'not_in_library',
  'needs_match',
])

/** States/statuses that are not in the four decision buckets at all. */
const excludedStates = new Set(['approved', 'completed', 'failed', 'rejected'])
const excludedStatuses = new Set(['approved', 'extracting', 'completed', 'failed', 'rejected'])

/**
 * Whether the page's own approval blocker applies: a track whose reason is
 * neither commentary nor duplicate_language still has an empty normalised
 * language. The server already normalises `track.language` to ISO 639-1, ""
 * when untagged.
 */
function hasLanguageGap(candidate: WatchFileCandidate): boolean {
  return candidate.tracks.some(
    (track) =>
      track.reason !== 'commentary' &&
      track.reason !== 'duplicate_language' &&
      track.language.trim() === '',
  )
}

/**
 * Maps the Library Import listing to the four D3 buckets. Approved/extracting,
 * completed grace, failed and rejected rows are excluded (extracting appears in
 * Work in progress; failed/rejected stay on the queue page). Any other
 * non-terminal pending state lands in `parked` rather than vanishing.
 */
export function dashboardImportBuckets(items: WatchFile[]): DashboardImportBuckets {
  const buckets: DashboardImportBuckets = {
    identification: 0,
    language: 0,
    ready: 0,
    parked: 0,
  }
  for (const file of items) {
    const candidate = file.candidate
    if (!candidate) {
      buckets.identification += 1
      continue
    }
    if (excludedStates.has(candidate.state) || excludedStatuses.has(candidate.status)) {
      continue
    }
    if (identificationStates.has(candidate.state)) {
      buckets.identification += 1
      continue
    }
    if (candidate.state === 'ready' || candidate.state === 'nothing_wanted') {
      if (hasLanguageGap(candidate)) {
        buckets.language += 1
        continue
      }
      if (candidate.state === 'ready') {
        buckets.ready += 1
        continue
      }
      // nothing_wanted without a language gap is parked.
      buckets.parked += 1
      continue
    }
    // multi_episode_parked, target_missing, source_unreadable and any other
    // non-terminal pending state.
    buckets.parked += 1
  }
  return buckets
}

const dashboardLiveMuxStates = new Set([
  'queued',
  'analyzing',
  'needs_review',
  'ready_for_review',
  'muxing',
])
const dashboardActiveMuxPollMs = 1_000
const dashboardMuxPollMs = 3_000

/**
 * Dashboard's Mux Queue poll policy: 1 s while any item is analyzing/muxing
 * (matched to the queue policy), 3 s while other live waiting states remain,
 * false when the queue is empty or only held/failed rows remain. Unlike the
 * Mux Queue page, an empty dashboard queue stops polling entirely (D8).
 */
export function dashboardMuxPollInterval(data?: MuxQueueResponse): number | false {
  const items = data?.items ?? []
  if (items.some((item) => item.state === 'analyzing' || item.state === 'muxing')) {
    return dashboardActiveMuxPollMs
  }
  return items.some((item) => dashboardLiveMuxStates.has(item.state))
    ? dashboardMuxPollMs
    : false
}

/** The Dashboard summary poll interval: 5 s only while live work is running. */
export const DASHBOARD_SUMMARY_POLL_MS = 5_000

export function dashboardSummaryPollInterval(active: boolean): number | false {
  return active ? DASHBOARD_SUMMARY_POLL_MS : false
}

export type DashboardWorkItem = {
  id: string
  kind: 'extraction' | 'mux'
  title: string
  /** Stage/status label: extraction stage or Analysing/Muxing. */
  status: string
  /** RFC 3339 timestamp elapsed counts from (started_at / updated_at). */
  since: string
  /** Live progress when the server attached a fresh sample; absent otherwise. */
  progress?: LiveProgress
}

/** The Work in progress card shows at most five running items. */
export const DASHBOARD_WORK_LIMIT = 5

/** The same media label the Mux Queue uses: "Title (Year)" or "Title SxxExx". */
function muxWorkTitle(item: MuxQueueItem): string {
  if (
    item.media_type === 'series' &&
    item.season_number != null &&
    item.episode_number != null
  ) {
    return `${item.media_title} S${item.season_number}E${item.episode_number}`
  }
  return item.media_year > 0 ? `${item.media_title} (${item.media_year})` : item.media_title
}

/**
 * Running work only (D8): extracting Library Import rows and Mux Queue jobs in
 * `analyzing`/`muxing`, capped at five. Queued/ready/needs_review rows are not
 * running work; they still count in the Queues card and poll the queue.
 */
export function dashboardWorkItems(
  watch?: WatchFilesResponse,
  mux?: MuxQueueResponse,
): DashboardWorkItem[] {
  const items: DashboardWorkItem[] = []
  for (const file of watch?.items ?? []) {
    const candidate = file.candidate
    if (!candidate || candidate.status !== 'extracting') continue
    items.push({
      id: `extraction-${candidate.id}`,
      kind: 'extraction',
      title: mediaHeading(candidate, file.filename),
      status: extractionStageLabel(candidate.stage),
      since: candidate.started_at ?? '',
      ...(candidate.progress ? { progress: candidate.progress } : {}),
    })
  }
  for (const job of mux?.items ?? []) {
    if (job.state !== 'analyzing' && job.state !== 'muxing') continue
    items.push({
      id: `mux-${job.id}`,
      kind: 'mux',
      title: muxWorkTitle(job),
      status: job.state === 'analyzing' ? 'Analysing' : 'Muxing',
      since: job.updated_at ?? '',
      ...(job.progress ? { progress: job.progress } : {}),
    })
  }
  return items.slice(0, DASHBOARD_WORK_LIMIT)
}

/**
 * D6: the per-language breakdown renders only when more than one distinct
 * concrete (non-`org`) target language is configured. The default ["pl", "org"]
 * shows the single headline number only.
 */
export function showLanguageBreakdown(targetLanguages: string[]): boolean {
  const concrete = new Set(
    targetLanguages
      .map((language) => language.trim().toLowerCase())
      .filter((language) => language !== '' && language !== 'org'),
  )
  return concrete.size > 1
}

/** Human bytes; an unknown size (null on the wire) is an em dash, not "0 B". */
export function formatBytes(bytes: number | null): string {
  if (bytes === null) return '—'
  if (bytes < 1024) return `${bytes} B`
  const units = ['KiB', 'MiB', 'GiB', 'TiB']
  let value = bytes / 1024
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  return `${value.toFixed(1)} ${units[unit]}`
}
