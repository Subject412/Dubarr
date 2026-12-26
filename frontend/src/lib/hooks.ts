import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
  type InfiniteData,
  type QueryClient,
  type UseInfiniteQueryResult,
  type UseMutationResult,
  type UseQueryResult,
} from '@tanstack/react-query'
import { useEffect, useRef, useState } from 'react'
import {
  api,
  ApiError,
  type ApiTokenCreated,
  type ApiTokensResponse,
  type ApproveImportTrack,
  type ArrConnection,
  type ArrConnectionKind,
  type ArrConnectionPayload,
  type ArrConnectionsResponse,
  type ArrConnectionTestPayload,
  type ArrConnectionTestResult,
  type AuthStatus,
  type BrowseResponse,
  type BulkApproveRow,
  type BulkLanguagePreviewResponse,
  type BulkResponse,
  type CreateSyncJobBody,
  type DashboardResponse,
  type ExtractionHistoryItem,
  type Health,
  type HintResponse,
  type HistoryPage,
  type HistoryQuery,
  type HistorySource,
  type LibraryMovieResource,
  type LibraryRootsInstance,
  type LibrarySearchResponse,
  type LanguagesResponse,
  type LogLevel,
  type LogsQuery,
  type LogsResponse,
  type MuxQueueResponse,
  type MuxHistoryItem,
  type PreviewResult,
  type ImportApproveResponse,
  type ImportIdentifyResponse,
  type ImportTransition,
  type MatchEpisodesResponse,
  type MatchSeasonsResponse,
  type MatchTitleSearchResponse,
  type ReprocessCoordinates,
  type ReprocessImportResponse,
  type ReprocessImportRow,
  type ReprocessRowResult,
  type SettingsEnvelope,
  type SyncHint,
  type SyncJob,
  type SyncJobStatus,
  type SyncJobsResponse,
  type User,
  type VaultApplyResponse,
  type VaultImportApplyResponse,
  type VaultImportApplyRow,
  type VaultImportOverride,
  type VaultImportScanResponse,
  type VaultImportSearchResponse,
  type VaultImportStatusResponse,
  type VaultLanguageTagApplyResponse,
  type VaultLanguageTagPreviewResponse,
  type VaultOrganiseRunsResponse,
  type VaultOrganiseScope,
  type VaultPlanResponse,
  type VaultReferenceCompressApplyResponse,
  type VaultReferenceCompressPreviewResponse,
  type VaultResponse,
  type VaultSetAnomaliesResponse,
  type VaultSetsResponse,
  type VaultTrackHistoryResponse,
  type WatchFileAssignment,
  type WatchFilesResponse,
} from './api'
import {
  dashboardMuxPollInterval,
  dashboardSummaryPollInterval,
} from './dashboard'
import { fetchLibraryHealth, librarySyncPollInterval, type LibraryHealthResponse } from './library'

/**
 * The filters the History page's own reads take: one Radarr/episode cache row,
 * or one Sonarr series, plus the mux-only source filter (#342). The global page
 * passes only `source`; per-file cards pass the cache scope and never a source.
 */
export type HistoryFilters = {
  libraryCacheId?: number
  seriesId?: number
  /** Mux history only; the extraction read would 400 on it. */
  source?: HistorySource
}

export const queryKeys = {
  authStatus: ['auth', 'status'] as const,
  me: ['auth', 'me'] as const,
  settings: ['settings'] as const,
  /** The language vocabulary; one request per page, cached for the session. */
  languages: ['languages'] as const,
  health: ['health'] as const,
  /** The read-only Dashboard summary (#549). */
  dashboard: ['dashboard'] as const,
  watchFiles: ['watch', 'files'] as const,
  vault: ['vault'] as const,
  /** The set listing and its conflict report annotate the vault table. */
  vaultSets: ['vault', 'sets'] as const,
  vaultSetAnomalies: ['vault', 'sets', 'anomalies'] as const,
  organiseRuns: ['vault', 'organise', 'runs'] as const,
  /** One track's history; under `['vault']` so an apply invalidation covers it. */
  vaultTrackHistory: (id: number) => ['vault', 'tracks', id, 'history'] as const,
  /** Vault Import readiness (the page and the Library page action read it). */
  vaultImportStatus: ['vault', 'import', 'status'] as const,
  /** Mirror-only manual-match search while the picker is open. */
  vaultImportSearch: (q: string) => ['vault', 'import', 'search', q] as const,
  syncJobs: ['sync', 'jobs'] as const,
  /**
   * One job list, keyed by its status filter. The bare `syncJobs` key stays the
   * invalidation prefix, so a write drops every filter and the detail at once.
   */
  syncJobsList: (status?: SyncJobStatus) => ['sync', 'jobs', 'list', status ?? 'all'] as const,
  /** The Studio's capped active read (#339); same `syncJobs` invalidation prefix. */
  syncJobsActive: (limit: number) => ['sync', 'jobs', 'active', limit] as const,
  syncJob: (id: number) => ['sync', 'jobs', id] as const,
  /** The Mux Queue read; every start or dismiss invalidates it as one key. */
  muxQueue: ['sync', 'queue'] as const,
  /** One review row's bench manifest; keyed by job and scene (#253). */
  preview: (id: number, scene: number) =>
    ['sync', 'jobs', id, 'preview', scene] as const,
  /** One review row's hint audit trail, newest first (#253, P4). */
  syncHints: (id: number) => ['sync', 'jobs', id, 'hints'] as const,
  /**
   * The history reads. The bare `history` key is the invalidation prefix; each
   * tab is keyed by its per-file filters (none on the global History page).
   */
  history: ['history'] as const,
  extractionHistory: (filters: HistoryFilters = {}) =>
    ['history', 'extractions', filters] as const,
  muxHistory: (filters: HistoryFilters = {}) => ['history', 'muxes', filters] as const,
  browse: (path: string) => ['browse', path] as const,
  librarySearch: (q: string, includeSpecials = false) =>
    ['library', 'search', q, includeSpecials] as const,
  /** Mirror-only picker reads, cached briefly while their dialog is open. */
  matchTitleSearch: (q: string) => ['library-import', 'match', 'titles', q] as const,
  matchSeriesSeasons: (seriesId: number) =>
    ['library-import', 'match', 'seasons', seriesId] as const,
  matchSeasonEpisodes: (seriesId: number, season: number) =>
    ['library-import', 'match', 'episodes', seriesId, season] as const,
  /** Prefix `['library','health']`; the Library page invalidates it as one key. */
  libraryHealth: ['library', 'health'] as const,
  /** Both kinds' roots in one read; `useLibraryRoots(kind)` selects its half. */
  libraryRoots: ['library', 'roots'] as const,
  libraryMovie: (id: number) => ['library', 'movies', 'detail', id] as const,
  tokens: ['auth', 'tokens'] as const,
  arrConnections: ['settings', 'arr'] as const,
  logs: (query: LogsQuery = {}) => ['logs', query] as const,
  logLevel: ['logs', 'level'] as const,
}

/** Public first-run probe; drives the route gate. */
export function useAuthStatus(): UseQueryResult<AuthStatus> {
  return useQuery({
    queryKey: queryKeys.authStatus,
    queryFn: api.authStatus,
    retry: false,
    staleTime: 5_000,
  })
}

export function useMe(enabled = true): UseQueryResult<User> {
  return useQuery({
    queryKey: queryKeys.me,
    queryFn: api.me,
    enabled,
    retry: false,
  })
}

export function useSettings(enabled = true): UseQueryResult<SettingsEnvelope> {
  return useQuery({
    queryKey: queryKeys.settings,
    queryFn: api.settings,
    enabled,
  })
}

/**
 * The language vocabulary the combobox offers. It is one page-level read: the
 * query is cached for the session, so a table of untagged tracks renders one
 * request, not one per row.
 */
export function useLanguages(enabled = true): UseQueryResult<LanguagesResponse> {
  return useQuery({
    queryKey: queryKeys.languages,
    queryFn: api.languages,
    enabled,
    staleTime: Infinity,
    retry: false,
  })
}

/**
 * Saved Radarr/Sonarr connections. Never returns plaintext keys: the API only
 * exposes the masked suffix, and the query is invalidated after every write.
 */
export function useArrConnections(enabled = true): UseQueryResult<ArrConnectionsResponse> {
  return useQuery({
    queryKey: queryKeys.arrConnections,
    queryFn: api.arrConnections,
    enabled,
    retry: false,
  })
}

export function useSaveArrConnection(): UseMutationResult<
  ArrConnection,
  Error,
  { kind: ArrConnectionKind; payload: ArrConnectionPayload }
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ kind, payload }) => api.saveArrConnection(kind, payload),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.arrConnections })
    },
  })
}

export function useDeleteArrConnection(): UseMutationResult<void, Error, ArrConnectionKind> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (kind) => api.deleteArrConnection(kind),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.arrConnections })
    },
  })
}

/**
 * Variables for the connection test: a bare kind (test the saved connection) or
 * an object carrying the draft values typed into the form. The request never
 * persists anything, so no list invalidation is needed.
 */
export type ArrTestConnectionVariables =
  | ArrConnectionKind
  | { kind: ArrConnectionKind; payload?: ArrConnectionTestPayload }

export function useTestArrConnection(): UseMutationResult<
  ArrConnectionTestResult,
  Error,
  ArrTestConnectionVariables
> {
  return useMutation({
    mutationFn: (variables) =>
      typeof variables === 'string'
        ? api.testArrConnection(variables)
        : api.testArrConnection(variables.kind, variables.payload),
  })
}

export function useHealth(): UseQueryResult<Health> {
  return useQuery({
    queryKey: queryKeys.health,
    queryFn: api.health,
    staleTime: 10_000,
  })
}

/**
 * The Dashboard's read-only summary (#549). Polls every 5 s only while live
 * work is running (an extraction is `extracting` or a mux job is
 * `analyzing`/`muxing`); otherwise no polling (D8).
 */
export function useDashboardSummary(active: boolean): UseQueryResult<DashboardResponse> {
  const client = useQueryClient()
  const previousActive = useRef<boolean | null>(null)
  const query = useQuery({
    queryKey: queryKeys.dashboard,
    queryFn: api.dashboard,
    staleTime: 5_000,
    refetchInterval: dashboardSummaryPollInterval(active),
  })
  // When running work finishes, polling stops; one final invalidation refreshes
  // the summary so the last polled counts cannot outlive the extraction/mux
  // that produced them.
  useEffect(() => {
    const wasActive = previousActive.current
    previousActive.current = active
    if (wasActive === true && !active) {
      void client.invalidateQueries({ queryKey: queryKeys.dashboard })
    }
  }, [active, client])
  return query
}

/**
 * Library sync health, polled while a pass runs so the strip flips to the
 * finished state without a reload. The page invalidates the lists on the
 * true -> false transition; a type without `syncing` (an older payload) reads
 * as idle. The cadence itself is [librarySyncPollInterval].
 */
export function useLibraryHealth(): UseQueryResult<LibraryHealthResponse> {
  // dataUpdateCount when the current pass was first observed, so the backoff
  // counts real fetches rather than interval-callback re-evaluations.
  const syncBaseline = useRef<number | null>(null)
  const query = useQuery({
    queryKey: queryKeys.libraryHealth,
    queryFn: fetchLibraryHealth,
    retry: false,
    staleTime: 10_000,
    refetchInterval: (current) => {
      const syncing = current.state.data?.syncing === true
      if (!syncing) {
        syncBaseline.current = null
        return librarySyncPollInterval(false, 0)
      }
      syncBaseline.current ??= current.state.dataUpdateCount
      const reads = current.state.dataUpdateCount - syncBaseline.current
      return librarySyncPollInterval(true, reads)
    },
  })
  // End the backoff window on a false read even if the interval callback is
  // not re-evaluated after the last update.
  const syncing = query.data?.syncing === true
  useEffect(() => {
    if (!syncing) syncBaseline.current = null
  }, [syncing])
  return query
}

/**
 * One kind's root folders, as the Library page's tabs read them. The endpoint
 * answers both kinds in one read, so the query key is shared and the page
 * selects its own half; `undefined` while the read is in flight.
 */
export function useLibraryRoots(
  kind: ArrConnectionKind,
): UseQueryResult<LibraryRootsInstance | undefined> {
  return useQuery({
    queryKey: queryKeys.libraryRoots,
    queryFn: api.libraryRoots,
    retry: false,
    // Human-paced reads and react-query dedupes the two pages: no polling, but
    // a revisit within half a minute must not re-ask the arr.
    staleTime: 30_000,
    select: (data) => data.instances.find((instance) => instance.kind === kind),
  })
}

/** One Radarr movie by cache row id for the detail page; 404 is `not_found`. */
export function useLibraryMovie(id: number): UseQueryResult<LibraryMovieResource> {
  return useQuery({
    queryKey: queryKeys.libraryMovie(id),
    queryFn: () => api.libraryMovie(id),
    enabled: Number.isInteger(id) && id > 0,
    retry: false,
    staleTime: 10_000,
  })
}

/** Extraction/completed-grace polling: live work at 1 s so the progress bar advances. */
export const LIBRARY_IMPORT_EXTRACTION_POLL_MS = 1_000
/** Auto-match/wake/scanner-settling cadence (unchanged at 2 s). */
export const LIBRARY_IMPORT_ACTIVE_POLL_MS = 2_000
export const LIBRARY_IMPORT_IDLE_POLL_MS = 5_000
export const WATCH_FILES_WAKE_POLL_WINDOW_MS = 15_000

export type LibraryImportPollOptions = {
  /** Library Import opts into a slow idle poll; default false preserves Dashboard. */
  idlePoll?: boolean
  /** True while an optimistic post-action wake window is open. */
  expectingAutoMatch?: boolean
}

/**
 * The Library Import poll policy: 1 s while any item is extracting or inside
 * the server's completed grace window, 2 s while the auto-match worker reports
 * activity, an optimistic wake window is open, or the scanner is scanning /
 * files are settling; otherwise the opted-in slow idle poll (Library Import
 * only) or no polling (Dashboard default).
 */
export function libraryImportPollInterval(
  data?: WatchFilesResponse,
  options?: LibraryImportPollOptions,
): number | false {
  const items = data?.items ?? []
  const inFlight = items.some(
    ({ candidate }) =>
      candidate?.status === 'extracting' || candidate?.status === 'completed',
  )
  if (inFlight) return LIBRARY_IMPORT_EXTRACTION_POLL_MS
  if (
    data?.auto_match?.active === true ||
    options?.expectingAutoMatch === true
  ) {
    return LIBRARY_IMPORT_ACTIVE_POLL_MS
  }
  if (
    options?.idlePoll === true &&
    (data?.watch_scan?.scanning === true ||
      (data?.watch_scan?.pending_stability ?? 0) > 0)
  ) {
    return LIBRARY_IMPORT_ACTIVE_POLL_MS
  }
  return options?.idlePoll === true ? LIBRARY_IMPORT_IDLE_POLL_MS : false
}

/** Per-client optimistic wake deadlines; separate tests/apps never share one. */
const watchFilesWakeDeadlines = new WeakMap<QueryClient, number>()

/**
 * Marks that a server-side auto-match worker was just woken via this
 * QueryClient, so the listing polls at 2 s for the next 15 s even if an early
 * refetch still reports inactive. Another signal extends, never shortens.
 */
export function expectWatchFilesAutoMatch(client: QueryClient, now = Date.now()): void {
  const deadline = Math.max(
    watchFilesWakeDeadlines.get(client) ?? 0,
    now + WATCH_FILES_WAKE_POLL_WINDOW_MS,
  )
  watchFilesWakeDeadlines.set(client, deadline)
}

function wakeWindowOpen(client: QueryClient, now: number): boolean {
  return now < (watchFilesWakeDeadlines.get(client) ?? 0)
}

/**
 * The Library Import listing: every media file currently in the Watch Folder,
 * joined to its candidate row when the scanner has recorded one. `assignments`
 * are the operator's in-flight language picks, sent as `?assign=…` so the
 * server recomputes the verdict; the key carries them, and the previous page
 * stays on screen while the recomputed read is in flight.
 */
export function useWatchFiles(
  assignments?: WatchFileAssignment[],
  options?: { idlePoll?: boolean },
): UseQueryResult<WatchFilesResponse> {
  const client = useQueryClient()
  const assigned = (assignments?.length ?? 0) > 0
  return useQuery({
    queryKey: assigned ? [...queryKeys.watchFiles, 'assign', assignments] : queryKeys.watchFiles,
    queryFn: () => api.watchFiles(assignments),
    placeholderData: (previous) => previous,
    staleTime: 5_000,
    refetchOnWindowFocus: 'always',
    refetchInterval: (query) =>
      libraryImportPollInterval(query.state.data, {
        idlePoll: options?.idlePoll,
        expectingAutoMatch: wakeWindowOpen(client, Date.now()),
      }),
  })
}

export function useVault(): UseQueryResult<VaultResponse> {
  return useQuery({
    queryKey: queryKeys.vault,
    queryFn: api.vault,
    staleTime: 10_000,
  })
}

/**
 * The set listing behind the vault table's set headers. It is a read-only
 * annotation: a failure drops the set detail rather than the vault rows.
 */
export function useVaultSets(): UseQueryResult<VaultSetsResponse> {
  return useQuery({
    queryKey: queryKeys.vaultSets,
    queryFn: api.vaultSets,
    staleTime: 10_000,
  })
}

/** The read-only mixed-set and duplicate-member report; same failure posture. */
export function useVaultSetAnomalies(): UseQueryResult<VaultSetAnomaliesResponse> {
  return useQuery({
    queryKey: queryKeys.vaultSetAnomalies,
    queryFn: api.vaultSetAnomalies,
    staleTime: 10_000,
  })
}

/**
 * One archived track's recorded events (#325), newest first. Disabled while no
 * track is selected, so one modal open is one request; a failure is the modal's
 * own error state rather than a retried background read.
 */
export function useVaultTrackHistory(
  id: number | null,
): UseQueryResult<VaultTrackHistoryResponse> {
  return useQuery({
    queryKey: queryKeys.vaultTrackHistory(id ?? 0),
    queryFn: () => api.vaultTrackHistory(id as number),
    enabled: id !== null,
    retry: false,
  })
}

/**
 * Vault Import readiness: whether the enabled arr connection, synced library
 * mirror and configured vault root are all usable. The Library page action and
 * the Import media page share this read.
 */
export function useVaultImportStatus(): UseQueryResult<VaultImportStatusResponse> {
  return useQuery({
    queryKey: queryKeys.vaultImportStatus,
    queryFn: api.vaultImportStatus,
    // Always re-check on mount: the operator may just have configured a
    // connection or synced the library on another page.
  })
}

/**
 * Scans the configured vault root read-only. Overrides carry the operator's
 * mirror-only manual matches so a re-scan previews the warning/dedup result.
 */
export function useVaultImportScan(): UseMutationResult<
  VaultImportScanResponse,
  Error,
  VaultImportOverride[] | void
> {
  return useMutation({
    mutationFn: (overrides) => api.vaultImportScan(overrides ?? []),
  })
}

/** Mirror-only title search for the Vault Import manual-match picker. */
export function useVaultImportSearchTitles(
  q: string,
  enabled = true,
): UseQueryResult<VaultImportSearchResponse> {
  const query = q.trim()
  return useQuery({
    queryKey: queryKeys.vaultImportSearch(query),
    queryFn: () => api.vaultImportSearchTitles(query),
    enabled,
    staleTime: 30_000,
  })
}

/**
 * Rebuilds the catalogue for the selected rows, one transaction per file. A
 * success (or partial failure) makes the vault listing, sets and history stale;
 * an error can still have been a partial apply, so both outcomes invalidate the
 * same vault keys instead of leaving Library showing the pre-import catalogue.
 */
export function useVaultImportApply(): UseMutationResult<
  VaultImportApplyResponse,
  Error,
  VaultImportApplyRow[]
> {
  const client = useQueryClient()
  const invalidate = () => {
    void client.invalidateQueries({ queryKey: queryKeys.vault })
  }
  return useMutation({
    mutationFn: (rows) => api.vaultImportApply(rows),
    onSuccess: invalidate,
    onError: invalidate,
  })
}

/** Audit history of applied rollbacks and renames (#47), newest first. */
export function useOrganiseRuns(): UseQueryResult<VaultOrganiseRunsResponse> {
  return useQuery({
    queryKey: queryKeys.organiseRuns,
    queryFn: () => api.vaultOrganiseRuns(),
    staleTime: 10_000,
    retry: false,
  })
}

/** Plans a rename; writes nothing, so a press is always safe to repeat. */
export function useOrganisePreview(): UseMutationResult<
  VaultPlanResponse,
  Error,
  VaultOrganiseScope
> {
  return useMutation({
    mutationFn: (scope) => api.vaultOrganisePreview(scope),
  })
}

/**
 * Applies a previewed plan. A success makes both the vault listing and the
 * history stale: the paths changed and a new audit run exists. A failure can
 * still have written a run (a `needs_attention` apply answers 500 after the
 * moves), so it invalidates the same keys instead of leaving Library showing
 * the pre-apply, alarm-free list (#539).
 */
export function useOrganiseApply(): UseMutationResult<VaultApplyResponse, Error, string> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (planId) => api.vaultOrganiseApply(planId),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.vault })
      void client.invalidateQueries({ queryKey: queryKeys.organiseRuns })
    },
    onError: () => {
      // A partly-failed apply may have left the database and disk disagreeing,
      // which is exactly what the needs_attention alarm reports.
      void client.invalidateQueries({ queryKey: queryKeys.vault })
      void client.invalidateQueries({ queryKey: queryKeys.organiseRuns })
    },
  })
}

/**
 * Previews the archived language-tag backfill. It writes nothing, so a press is
 * safe to repeat; the caller keeps the returned plan id for the apply.
 */
export function useLanguageTagPreview(): UseMutationResult<
  VaultLanguageTagPreviewResponse,
  Error,
  void
> {
  return useMutation({
    mutationFn: () => api.vaultLanguageTagsPreview(),
  })
}

/**
 * Applies a previewed backfill. Every changed file has a new digest and a new
 * tag, so the whole vault listing (and the set report under it) goes stale.
 */
export function useLanguageTagApply(): UseMutationResult<
  VaultLanguageTagApplyResponse,
  Error,
  { planId: string; planHash: string }
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ planId, planHash }) => api.vaultLanguageTagsApply(planId, planHash),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.vault })
    },
  })
}

/**
 * Previews compressing the archived reference-only tracks (#327). It writes
 * nothing, so a press is safe to repeat; the caller keeps the returned plan id
 * for the apply.
 */
export function useReferenceCompressPreview(): UseMutationResult<
  VaultReferenceCompressPreviewResponse,
  Error,
  void
> {
  return useMutation({
    mutationFn: () => api.vaultReferenceCompressPreview(),
  })
}

/**
 * Applies a previewed compression. Every changed file has a new digest and a
 * new codec, so the whole vault listing (and the set report under it) goes
 * stale.
 */
export function useReferenceCompressApply(): UseMutationResult<
  VaultReferenceCompressApplyResponse,
  Error,
  { planId: string; planHash: string }
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ planId, planHash }) => api.vaultReferenceCompressApply(planId, planHash),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.vault })
    },
  })
}

/**
 * The job list, optionally narrowed to one public status. `held` is the
 * server-side filter (`?status=held`) for jobs that exist but wait (#48).
 */
export function useSyncJobs(status?: SyncJobStatus): UseQueryResult<SyncJobsResponse> {
  return useQuery({
    queryKey: queryKeys.syncJobsList(status),
    queryFn: () => api.syncJobs(status),
    staleTime: 5_000,
  })
}

/**
 * The Studio's active list (#339): non-terminal jobs only, five by default,
 * with the server's own `total` beside them. It polls every five seconds while
 * mounted so a job that starts, parks or finishes shows up without a refresh;
 * the detail keeps its own faster poll while queued/running.
 */
export function useActiveSyncJobs(limit = 5): UseQueryResult<SyncJobsResponse> {
  return useQuery({
    queryKey: queryKeys.syncJobsActive(limit),
    queryFn: () => api.syncJobs({ active: true, limit }),
    staleTime: 5_000,
    refetchInterval: 5_000,
  })
}

/**
 * One job detail. Polls while the job is queued/running so the Sync Studio
 * flips to the report without a manual refresh; a terminal status stops it.
 * A manual ready job with a Publish request (`publish_requested_at`) polls too:
 * the worker claims it and runs the mux, and the page reads that finished row
 * (and its output path) without a reload.
 */
export function useSyncJob(id: number | null): UseQueryResult<SyncJob> {
  return useQuery({
    queryKey: queryKeys.syncJob(id ?? 0),
    queryFn: () => api.syncJob(id as number),
    enabled: id !== null,
    refetchOnWindowFocus: 'always',
    refetchInterval: (query) => {
      const data = query.state.data
      const status = data?.status
      if (status === 'queued' || status === 'running') return 1_000
      if (status === 'ready_for_review' && data?.publish_requested_at) return 1_000
      return false
    },
  })
}

export function useCreateSyncJob(): UseMutationResult<SyncJob, Error, CreateSyncJobBody> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (body) => api.createSyncJob(body),
    onSuccess: (job) => {
      client.setQueryData(queryKeys.syncJob(job.id), job)
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
    },
  })
}

/**
 * The Mux Queue lists every job that has not finished yet. Poll while a row is
 * still moving: a start records a durable request and the row still reads
 * `ready_for_review` until the worker claims it, so without the poll the page
 * would keep offering a button the server would now refuse.
 *
 * A row that only waits — `failed`, `held`, `completed`, `cancelled` — does not
 * change on its own, so polling stops there. An empty list is the exception: it
 * still polls slowly so an open page picks up a job that parks in the queue.
 */
// `needs_review` keeps the queue polling rather than stopping: a hint or
// dismiss in another tab must reach this one without a manual refresh.
const liveQueueStates = new Set([
  'queued',
  'analyzing',
  'needs_review',
  'ready_for_review',
  'muxing',
])
/** Active analysis/mux policy: 1 s so live progress advances. */
const activeQueuePollMs = 1_000
/** Other live waiting states (queued/needs_review/ready_for_review). */
const liveQueuePollMs = 3_000
const emptyQueuePollMs = 12_000

/** The Mux Queue poll policy; pure so the interval is testable without timers. */
export function muxQueuePollInterval(data?: MuxQueueResponse): number | false {
  const items = data?.items ?? []
  if (items.length === 0) return emptyQueuePollMs
  if (items.some((item) => item.state === 'analyzing' || item.state === 'muxing')) {
    return activeQueuePollMs
  }
  return items.some((item) => liveQueueStates.has(item.state)) ? liveQueuePollMs : false
}

/**
 * The Dashboard's Mux Queue read: the same query key and placeholder data as
 * the Mux Queue page, but with the dashboard poll policy that stops when idle
 * instead of the page's slow empty poll.
 */
export function useDashboardMuxQueue(): UseQueryResult<MuxQueueResponse> {
  return useQuery({
    queryKey: queryKeys.muxQueue,
    queryFn: api.muxQueue,
    staleTime: 5_000,
    placeholderData: (previous) => previous,
    refetchOnWindowFocus: 'always',
    refetchInterval: (query) => dashboardMuxPollInterval(query.state.data),
  })
}

/** The Mux Queue read: five live states plus undismissed failed, oldest first. */
export function useMuxQueue(enabled = true): UseQueryResult<MuxQueueResponse> {
  return useQuery({
    queryKey: queryKeys.muxQueue,
    queryFn: api.muxQueue,
    enabled,
    staleTime: 5_000,
    // A start refetches the list; the previous rows must stay on screen while
    // that read is in flight so the row never gaps between the click and
    // `muxing` (#335).
    placeholderData: (previous) => previous,
    refetchOnWindowFocus: 'always',
    refetchInterval: (query) => muxQueuePollInterval(query.state.data),
  })
}

/** How often a bench polls while its samples are still being generated. */
export const previewPollMs = 1_000

/**
 * The preview poll policy: `generating` keeps polling, and so does a transient
 * first-read failure (a 500, a dropped connection) when no result has landed
 * yet — the cache may still be building, and giving up would strand the bench
 * until a manual Retry. An auth failure is terminal: signing in again is the
 * only fix, and 1/s requests cannot supply it. `ready` and `failed` are stable
 * until the row changes.
 */
export function previewPollInterval(
  data?: PreviewResult,
  error?: unknown,
): number | false {
  if (data?.state === 'generating') return previewPollMs
  if (error instanceof ApiError && (error.status === 401 || error.status === 403)) {
    return false
  }
  if (data === undefined && error != null) return previewPollMs
  return false
}

/**
 * One review row's bench manifest (#253). Disabled until the caller asks for
 * it, so the numeric P1 form costs no preview request. While the cache is
 * being built the server answers `generating` and the hook polls.
 */
export function usePreview(
  jobId: number,
  scene = 0,
  enabled = true,
): UseQueryResult<PreviewResult> {
  return useQuery({
    queryKey: queryKeys.preview(jobId, scene),
    queryFn: () => api.previewManifest(jobId, scene),
    enabled: enabled && jobId > 0,
    retry: false,
    refetchOnWindowFocus: 'always',
    refetchInterval: (query) =>
      previewPollInterval(query.state.data, query.state.error),
  })
}

/**
 * Queues another candidate window for a review row (#253, P4). The bench polls
 * that scene's manifest itself; dropping a previous answer for the same key
 * keeps a scene that once failed from replaying its old sentence before the
 * fresh read lands.
 */
export function usePreviewScene(): UseMutationResult<
  { state: string; scene: number },
  Error,
  { jobId: number; index: number }
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ jobId, index }) => api.previewScene(jobId, index),
    onSuccess: (_data, { jobId, index }) => {
      client.removeQueries({ queryKey: queryKeys.preview(jobId, index), exact: true })
    },
  })
}

/**
 * A review row's stored hints, newest first as the server orders them. It is
 * audit: the bench only reads it, and a submission is made from the player.
 */
export function useSyncHints(
  jobId: number,
  enabled = true,
): UseQueryResult<{ items: SyncHint[] }> {
  return useQuery({
    queryKey: queryKeys.syncHints(jobId),
    queryFn: () => api.syncHints(jobId),
    enabled: enabled && jobId > 0,
    retry: false,
  })
}

/**
 * One history request from the current filters and keyset cursor. `beforeId`
 * is 0 on the first page — the API omits a non-positive cursor rather than
 * sending one the server rejects.
 */
function historyRequest(filters: HistoryFilters, beforeId: number): HistoryQuery {
  const query: HistoryQuery = {}
  if (beforeId > 0) query.before_id = beforeId
  if (filters.libraryCacheId != null && filters.libraryCacheId > 0) {
    query.library_cache_id = filters.libraryCacheId
  }
  if (filters.seriesId != null && filters.seriesId > 0) {
    query.series_id = filters.seriesId
  }
  return query
}

/**
 * The mux read's own request: the shared history fields plus the origin filter.
 * `source` stays out of `historyRequest` so the extraction read, which the
 * server answers with 400 for `source`, can never pick it up (#342).
 */
function muxHistoryRequest(filters: HistoryFilters, beforeId: number): HistoryQuery {
  const query = historyRequest(filters, beforeId)
  if (filters.source) query.source = filters.source
  return query
}

/**
 * Terminal source extractions, newest id first. The cursor is the last returned
 * id and lives only in this query's cache, so each tab and each per-file card
 * pages independently.
 */
export function useExtractionHistory(
  filters: HistoryFilters = {},
): UseInfiniteQueryResult<InfiniteData<HistoryPage<ExtractionHistoryItem>, number>> {
  return useInfiniteQuery({
    queryKey: queryKeys.extractionHistory(filters),
    queryFn: ({ pageParam }) => api.historyExtractions(historyRequest(filters, pageParam)),
    initialPageParam: 0,
    getNextPageParam: (lastPage) => lastPage.next_before_id ?? undefined,
    staleTime: 10_000,
  })
}

/** Terminal mux jobs, newest id first; the same keyset contract as extractions. */
export function useMuxHistory(
  filters: HistoryFilters = {},
): UseInfiniteQueryResult<InfiniteData<HistoryPage<MuxHistoryItem>, number>> {
  return useInfiniteQuery({
    queryKey: queryKeys.muxHistory(filters),
    queryFn: ({ pageParam }) => api.historyMuxes(muxHistoryRequest(filters, pageParam)),
    initialPageParam: 0,
    getNextPageParam: (lastPage) => lastPage.next_before_id ?? undefined,
    staleTime: 10_000,
  })
}

/**
 * Records the durable start request for a parked job and re-reads the queue so
 * the row reflects the state the server now reports. The Studio reads the same
 * job list and detail, so both are refreshed too: its own click must not wait
 * for the next five-second poll (#339). A refused start surfaces as the
 * mutation's error; the row itself is not guessed forward.
 */
export function useStartMux(): UseMutationResult<
  { id: number; requested: boolean },
  Error,
  number
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (id) => api.startMuxJob(id),
    onSuccess: (_data, id) => {
      void client.invalidateQueries({ queryKey: queryKeys.muxQueue })
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
      void client.invalidateQueries({ queryKey: queryKeys.syncJob(id) })
    },
  })
}

/**
 * Records the durable Publish request for a manual ready job (#341) and re-reads
 * the detail and the active list: the row says it is publishing as soon as the
 * marker lands, and the poll follows the worker through to completed. A refusal
 * (409) surfaces as the mutation's error; the page is not guessed forward.
 */
export function usePublishSyncJob(): UseMutationResult<
  { id: number; publish_requested: boolean },
  Error,
  number
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (id) => api.publishSyncJob(id),
    onSuccess: (_data, id) => {
      void client.invalidateQueries({ queryKey: queryKeys.syncJob(id) })
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
    },
  })
}

/**
 * Stamps the waiting rows' approval posture when the process mode is switched;
 * the queue is re-read because the same rows now carry a different
 * `can_start`/reason.
 */
export function useSetStartGate(): UseMutationResult<
  { gated: boolean; updated: number },
  Error,
  boolean
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (gated) => api.setSyncQueueStartGate(gated),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.muxQueue })
    },
  })
}

/** Acknowledges a failed job; the refetched queue no longer lists it. */
export function useDismissSyncJob(): UseMutationResult<
  { id: number; dismissed: boolean },
  Error,
  number
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (id) => api.dismissSyncJob(id),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.muxQueue })
    },
  })
}

export type SubmitHintVariables = {
  jobId: number
  /** The playhead film time the hint refers to, from the row's anchor. */
  filmTimeMs: number
  /** The source shift in ms; positive follows offset = t_target − t_source. */
  sourceShiftMs: number
}

/**
 * Submits a review hint (#253) and re-reads the queue and the job. A 409 means
 * the row was not in review any more (a second submit, a cancel), so the read
 * that follows is what corrects the page; the error itself is shown verbatim.
 */
export function useSubmitHint(): UseMutationResult<
  HintResponse,
  Error,
  SubmitHintVariables
> {
  const client = useQueryClient()
  const refresh = (jobId: number) => {
    void client.invalidateQueries({ queryKey: queryKeys.muxQueue })
    void client.invalidateQueries({ queryKey: queryKeys.syncJob(jobId) })
    void client.invalidateQueries({ queryKey: queryKeys.syncHints(jobId) })
  }
  return useMutation({
    mutationFn: ({ jobId, filmTimeMs, sourceShiftMs }) =>
      api.submitHint(jobId, { film_time_ms: filmTimeMs, source_shift_ms: sourceShiftMs }),
    onSuccess: (_data, { jobId }) => refresh(jobId),
    onError: (error, { jobId }) => {
      if (error instanceof ApiError && error.status === 409) refresh(jobId)
    },
  })
}

/**
 * Cancels a queued, held or review job (`→ cancelled`). On a review row the
 * menu calls it Dismiss; the queued and held rows offer the same route as
 * Cancel. This is not the failed-row acknowledgement: it withdraws a live job,
 * so the queue and the job detail are both re-read.
 */
export function useCancelSyncJob(): UseMutationResult<
  { id: number; state: string },
  Error,
  number
> {
  const client = useQueryClient()
  const refresh = (id: number) => {
    void client.invalidateQueries({ queryKey: queryKeys.muxQueue })
    void client.invalidateQueries({ queryKey: queryKeys.syncJob(id) })
  }
  return useMutation({
    mutationFn: (id) => api.cancelSyncJob(id),
    onSuccess: (_data, id) => refresh(id),
    onError: (error, id) => {
      // A 409 means another tab already moved the row; re-read instead of
      // leaving a stale review row offering an action the server refuses.
      if (error instanceof ApiError && error.status === 409) refresh(id)
    },
  })
}

/**
 * Starts many jobs in one envelope (#537). Each row reports its own outcome;
 * the queue is re-read once the envelope lands. The row itself is not guessed
 * forward — the page records the applied ids optimistically until the read
 * reports `requested`.
 */
export function useBulkStartMuxJobs(): UseMutationResult<BulkResponse, Error, number[]> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (ids) => api.startMuxJobs(ids),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.muxQueue })
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
    },
  })
}

/** Acknowledges an id set of failed jobs; the refetched queue omits them. */
export function useBulkDismissSyncJobs(): UseMutationResult<BulkResponse, Error, number[]> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (ids) => api.dismissSyncJobs(ids),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.muxQueue })
    },
  })
}

/** Cancels an id set of live jobs (not the failed-row acknowledgement). */
export function useBulkCancelSyncJobs(): UseMutationResult<BulkResponse, Error, number[]> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (ids) => api.cancelSyncJobs(ids),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.muxQueue })
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
    },
  })
}

export type ApproveImportVariables = {
  id: number
  /** The explicit source track selection; the server re-validates every entry. */
  tracks: ApproveImportTrack[]
  /** Manual arr library match for a queue row the automatic parse could not identify. */
  libraryCacheId?: number
  /** "Start now": skip the tag gate for this one job (setting-gated server-side). */
  forceIgnoreTagFilter?: boolean
  /** Explicit operator confirmation for approving a manually assigned row. */
  confirm?: boolean
}

export function useApproveImportItem(): UseMutationResult<
  ImportApproveResponse,
  Error,
  ApproveImportVariables
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ id, tracks, libraryCacheId, forceIgnoreTagFilter, confirm }) =>
      api.approveImportItem(id, { tracks, libraryCacheId, forceIgnoreTagFilter, confirm }),
    onSuccess: () => {
      // No job id comes back any more: the row leaves the pending list and the
      // job is born during extraction, so the source list is refreshed and the
      // Studio's cache is dropped rather than holding a stale "no job yet" read.
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
    },
  })
}

export function useRejectImportItem(): UseMutationResult<ImportTransition, Error, number> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (id) => api.rejectImportItem(id),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    },
  })
}

export type BulkApproveImportVariables = {
  /** The captured rows; the page chunks a large set itself. */
  rows: BulkApproveRow[]
  forceIgnoreTagFilter?: boolean
  /** Explicit operator confirmation for approving manually assigned rows. */
  confirm?: boolean
}

/**
 * Approves many sources in one envelope (#537). Each row reports its own
 * outcome; the listing is re-read once the envelope lands so applied rows move
 * on and refused rows keep their state. A transport failure is the mutation's
 * error — the page keeps the unprocessed rows selected.
 */
export function useBulkApproveImportItems(): UseMutationResult<
  BulkResponse,
  Error,
  BulkApproveImportVariables
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ rows, forceIgnoreTagFilter, confirm }) =>
      api.approveImportItems(rows, forceIgnoreTagFilter, confirm),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
    },
  })
}

/** Rejects an id set; a rejection also cancels any job the approval bred. */
export function useBulkRejectImportItems(): UseMutationResult<BulkResponse, Error, number[]> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (ids) => api.rejectImportItems(ids),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
    },
  })
}

/** Returns an id set to review: extracting rows requeue, rejected rows restore. */
export function useBulkRequeueImportItems(): UseMutationResult<BulkResponse, Error, number[]> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (ids) => api.requeueImportItems(ids),
    onSuccess: () => {
      expectWatchFilesAutoMatch(client)
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
      void client.invalidateQueries({ queryKey: queryKeys.syncJobs })
    },
  })
}

/** Acknowledges an id set of failed source rows; the next listing omits them. */
export function useBulkDismissImportItems(): UseMutationResult<BulkResponse, Error, number[]> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (ids) => api.dismissImportItems(ids),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    },
  })
}

/** The preview inputs: the captured ids, the track and the desired language. */
export type BulkLanguagePreviewVariables = {
  ids: number[]
  streamIndex: number
  language: string
}

/**
 * Previews setting one track's language across a captured selection (#537).
 * It writes nothing, so a press is safe to repeat; the caller keeps the plan
 * id/hash for the apply.
 */
export function useBulkLanguagePreview(): UseMutationResult<
  BulkLanguagePreviewResponse,
  Error,
  BulkLanguagePreviewVariables
> {
  return useMutation({
    mutationFn: ({ ids, streamIndex, language }) =>
      api.previewImportLanguage(ids, streamIndex, language),
  })
}

/**
 * Applies the previewed bulk language set (#537). Every applied row gains a
 * durable pending assignment, so the listing is re-read and a former
 * nothing-wanted row becomes ready. A stale plan is refused with 409; the
 * caller re-previews rather than writing.
 */
export function useBulkLanguageApply(): UseMutationResult<
  BulkResponse,
  Error,
  { planId: string; planHash: string }
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ planId, planHash }) => api.applyImportLanguage(planId, planHash),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    },
  })
}

/**
 * Acknowledges a failed source row. Dismissal is not a status move — the row
 * stays failed with its error — so the next listing simply omits it.
 */
export function useDismissImportItem(): UseMutationResult<ImportTransition, Error, number> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (id) => api.dismissImportItem(id),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    },
  })
}

export type IdentifyImportVariables = {
  id: number
  /** The arr library the operator picked after a 409 ambiguous_kind. */
  kind?: string
}

/**
 * Identifies one unmatched release with arr's own parser. Deliberately not
 * cached: the operator decides when to ask, and the verdict is not a match
 * until they pick a candidate.
 */
export function useIdentifyImportItem(): UseMutationResult<
  ImportIdentifyResponse,
  Error,
  IdentifyImportVariables
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ id, kind }) => api.identifyImportItem(id, { kind }),
    onSuccess: () => {
      // Identify writes nothing, but a caller that picks a candidate in the same
      // flow expects the source list to reflect the refreshed row.
      expectWatchFilesAutoMatch(client)
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    },
    onError: (error) => {
      // The backend resets the row's retry attempts and wakes the auto-match
      // worker before parsing, so 409/502 responses also started background work.
      if (error instanceof ApiError) expectWatchFilesAutoMatch(client)
    },
  })
}

export type MatchImportVariables = {
  id: number
  libraryCacheId: number
  /** Episode coordinates for an episode candidate; absent for a movie pick. */
  coords?: ReprocessCoordinates
}

/**
 * One reprocess write: sets or clears overrides and re-resolves the row.
 * Refreshes the listing so the candidate shows its new effective state.
 */
export function useReprocessImportItems(): UseMutationResult<
  ReprocessImportResponse,
  Error,
  ReprocessImportRow[]
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (rows) => api.reprocessImportItems(rows),
    onSuccess: () => {
      expectWatchFilesAutoMatch(client)
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    },
  })
}

/** Clears manual matches and pinned overrides for an id set. */
export function useClearImportOverrides(): UseMutationResult<BulkResponse, Error, number[]> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (ids) => api.clearImportOverrides(ids),
    onSuccess: () => {
      expectWatchFilesAutoMatch(client)
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    },
  })
}

/** Persists the operator's candidate pick and refreshes the card it belongs to. */
export function useMatchImportItem(): UseMutationResult<
  ReprocessRowResult,
  Error,
  MatchImportVariables
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ id, libraryCacheId, coords }) =>
      api.matchImportItem(id, libraryCacheId, coords),
    onSuccess: () => {
      expectWatchFilesAutoMatch(client)
      void client.invalidateQueries({ queryKey: queryKeys.watchFiles })
    },
  })
}

/** Mirror-only title search for the Set series/film picker. */
export function useMatchTitleSearch(
  q: string,
  enabled = true,
): UseQueryResult<MatchTitleSearchResponse> {
  const query = q.trim()
  return useQuery({
    queryKey: queryKeys.matchTitleSearch(query),
    queryFn: () => api.searchMatchTitles(query),
    enabled,
    staleTime: 30_000,
  })
}

/** Mirror-only seasons of one series for the Set season picker. */
export function useMatchSeriesSeasons(
  seriesId: number | null,
  enabled = true,
): UseQueryResult<MatchSeasonsResponse> {
  return useQuery({
    queryKey: queryKeys.matchSeriesSeasons(seriesId ?? 0),
    queryFn: () => api.matchSeriesSeasons(seriesId ?? 0),
    enabled: enabled && seriesId != null && seriesId > 0,
    staleTime: 30_000,
  })
}

/** Mirror-only episodes of one season for the Set episodes picker. */
export function useMatchSeasonEpisodes(
  seriesId: number | null,
  season: number | null,
  enabled = true,
): UseQueryResult<MatchEpisodesResponse> {
  return useQuery({
    queryKey: queryKeys.matchSeasonEpisodes(seriesId ?? 0, season ?? 0),
    queryFn: () => api.matchSeasonEpisodes(seriesId ?? 0, season ?? 0),
    enabled: enabled && seriesId != null && seriesId > 0 && season != null,
    staleTime: 30_000,
  })
}

export function useTokens(): UseQueryResult<ApiTokensResponse> {
  return useQuery({
    queryKey: queryKeys.tokens,
    queryFn: api.tokens,
  })
}

export function useCreateToken(): UseMutationResult<ApiTokenCreated, Error, string> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (name) => api.createToken(name),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.tokens })
    },
  })
}

export function useRevokeToken(): UseMutationResult<void, Error, number> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (id) => api.revokeToken(id),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.tokens })
    },
  })
}

/** Debounces a fast-changing value (search input) before it drives a query. */
export function useDebouncedValue<T>(value: T, delayMs = 300): T {
  const [debounced, setDebounced] = useState(value)
  useEffect(() => {
    const timer = setTimeout(() => setDebounced(value), delayMs)
    return () => clearTimeout(timer)
  }, [value, delayMs])
  return debounced
}

/** Manual library lookup; only runs once the debounced query has 2+ chars. */
export function useLibrarySearch(
  q: string,
  includeSpecials = false,
): UseQueryResult<LibrarySearchResponse> {
  const query = q.trim()
  return useQuery({
    queryKey: queryKeys.librarySearch(query, includeSpecials),
    queryFn: () => api.searchLibrary(query, includeSpecials),
    enabled: query.length >= 2,
    staleTime: 10_000,
  })
}

export function useBrowse(path: string | null): UseQueryResult<BrowseResponse> {
  return useQuery({
    queryKey: queryKeys.browse(path ?? ''),
    queryFn: () => api.browse(path ?? '/'),
    enabled: path !== null,
    retry: false,
  })
}

export function useSetup(): UseMutationResult<User, Error, { username: string; password: string }> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ username, password }) => api.setup(username, password),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.authStatus })
      void client.invalidateQueries({ queryKey: queryKeys.me })
    },
  })
}

export function useLogin(): UseMutationResult<User, Error, { username: string; password: string }> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: ({ username, password }) => api.login(username, password),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: queryKeys.authStatus })
      void client.invalidateQueries({ queryKey: queryKeys.me })
    },
  })
}

export function useLogout(): UseMutationResult<void, Error, void> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: () => api.logout(),
    onSettled: () => {
      client.clear()
    },
  })
}

/**
 * Changes the signed-in user's password. The server keeps this session valid
 * and revokes the user's other sessions, so there is nothing to redirect to.
 */
export function useChangePassword(): UseMutationResult<
  void,
  Error,
  { currentPassword: string; newPassword: string }
> {
  return useMutation({
    mutationFn: ({ currentPassword, newPassword }) => api.changePassword(currentPassword, newPassword),
  })
}

/**
 * Ring-buffer entries for the Logs page. Polls while `live` is true so the
 * tail follows the appliance without an SSE endpoint.
 */
export function useLogs(query: LogsQuery = {}, live = true): UseQueryResult<LogsResponse> {
  return useQuery({
    queryKey: queryKeys.logs(query),
    queryFn: () => api.logs(query),
    retry: false,
    refetchInterval: live ? 2_000 : false,
  })
}

/** Runtime minimum severity reported by GET /api/logs/level. */
export function useLogLevel(): UseQueryResult<{ level: LogLevel }> {
  return useQuery({
    queryKey: queryKeys.logLevel,
    queryFn: api.logLevel,
    retry: false,
  })
}

export function useSetLogLevel(): UseMutationResult<{ level: LogLevel }, Error, LogLevel> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (level) => api.setLogLevel(level),
    onSuccess: (data) => {
      client.setQueryData(queryKeys.logLevel, data)
      void client.invalidateQueries({ queryKey: ['logs'] })
    },
  })
}

export function useSaveSettings(): UseMutationResult<
  SettingsEnvelope,
  Error,
  Record<string, unknown>
> {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (settings) => api.saveSettings(settings),
    onSuccess: (data) => {
      client.setQueryData(queryKeys.settings, data)
      // The visible library is a function of the two per-product settings
      // (hide unmonitored movies / episodes). A saved toggle must refetch the
      // lists rather than leave a page that was read under the old setting.
      void client.invalidateQueries({ queryKey: ['library'] })
    },
  })
}
