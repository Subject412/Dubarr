import { type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import {
  Alert,
  Badge,
  Button,
  Card,
  EmptyState,
  PageHeader,
  ProgressBar,
  Spinner,
} from '../components/ui'
import {
  dashboardImportBuckets,
  dashboardWorkItems,
  formatBytes,
  showLanguageBreakdown,
  type DashboardWorkItem,
} from '../lib/dashboard'
import {
  useDashboardMuxQueue,
  useDashboardSummary,
  useHealth,
  useLibraryHealth,
  useWatchFiles,
} from '../lib/hooks'
import { arrSettingsHref, elapsedLabel, healthState, relativeTime } from '../lib/library'
import { useMergedLiveProgress, useNow } from '../lib/live-progress'

const linkClass =
  'rounded-sm font-medium text-accent-400 hover:text-accent-300 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-400'

/** One labelled figure in a card's summary grid. */
function Stat({
  label,
  value,
  hint,
}: {
  label: string
  value: ReactNode
  hint?: string
}) {
  return (
    <div
      className="rounded-lg border border-ink-800 bg-ink-950/50 px-3 py-2"
      title={hint}
    >
      <dt className="text-xs uppercase tracking-wide text-zinc-500">{label}</dt>
      <dd className="mt-1 text-lg font-semibold text-zinc-100">{value}</dd>
    </div>
  )
}

function SectionHeading({ children }: { children: ReactNode }) {
  return (
    <h3 className="text-sm font-semibold uppercase tracking-wider text-zinc-500">
      {children}
    </h3>
  )
}

function WorkItemRow({ item, now }: { item: DashboardWorkItem; now: number }) {
  const progress = useMergedLiveProgress(item.id, item.progress)
  const elapsed = elapsedLabel(item.since, now)
  return (
    <li className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-ink-800 bg-ink-950/50 px-3 py-2">
      <span className="text-sm text-zinc-200">{item.title}</span>
      {progress ? (
        <span className="flex items-center gap-3">
          <ProgressBar
            progress={progress}
            fallbackLabel={item.status}
            testId={`dashboard-progress-${item.id}`}
          />
          {elapsed && (
            <span
              data-testid={`dashboard-elapsed-${item.id}`}
              className="shrink-0 font-mono text-xs text-zinc-400"
            >
              {elapsed}
            </span>
          )}
        </span>
      ) : (
        <span className="text-xs text-zinc-400">
          {item.status}
          {elapsed ? ` · ${elapsed}` : ''}
        </span>
      )}
    </li>
  )
}

/**
 * The Dashboard home page (#549): library coverage per arr, queues, Audio
 * Vault totals, running work and the health strip. Read-only; every link is a
 * native router link. It is composed here but routed in P3.
 */
export function DashboardPage() {
  const watchFiles = useWatchFiles()
  const muxQueue = useDashboardMuxQueue()
  const watchingExtraction =
    watchFiles.data?.items.some((file) => file.candidate?.status === 'extracting') ??
    false
  const muxRunning =
    muxQueue.data?.items.some(
      (item) => item.state === 'analyzing' || item.state === 'muxing',
    ) ?? false
  const dashboard = useDashboardSummary(watchingExtraction || muxRunning)
  const health = useHealth()
  const libraryHealth = useLibraryHealth()

  const refreshAll = () => {
    void Promise.allSettled([
      dashboard.refetch(),
      health.refetch(),
      libraryHealth.refetch(),
      watchFiles.refetch(),
      muxQueue.refetch(),
    ])
  }

  const workItems = dashboardWorkItems(watchFiles.data, muxQueue.data)
  const now = useNow(workItems.length > 0)

  return (
    <div className="theme-page dashboard-page space-y-6">
      <PageHeader
        title="Dashboard"
        description="Library coverage, queues, Audio Vault and work in progress at a glance."
        primaryAction={
          <Button variant="secondary" size="sm" onClick={refreshAll}>
            Refresh
          </Button>
        }
      />

      {dashboard.error && (
        <Alert>Could not load the dashboard summary: {dashboard.error.message}</Alert>
      )}

      <div className="space-y-6">
        {/* 1. Library coverage */}
        <Card
          title="Library coverage"
          description="Titles mirrored from Radarr and Sonarr and whether their target files already carry the configured languages."
        >
          {dashboard.data ? (
            <div className="space-y-4">
              {dashboard.data.library.target_languages.length === 0 && (
                <p className="text-sm text-zinc-400">
                  No target languages are configured.{' '}
                  <Link to="/settings?section=languages.policy" className={linkClass}>
                    Configure languages
                  </Link>
                </p>
              )}
              {dashboard.data.library.instances.length === 0 ? (
                <EmptyState
                  title="No media manager connected"
                  hint="Connect Radarr or Sonarr in Settings to mirror your library and track coverage."
                  action={
                    <div className="flex flex-wrap justify-center gap-3">
                      <Link to="/settings?section=arr.radarr" className={linkClass}>
                        Connect Radarr
                      </Link>
                      <Link to="/settings?section=arr.sonarr" className={linkClass}>
                        Connect Sonarr
                      </Link>
                    </div>
                  }
                />
              ) : (
                <div className="space-y-4">
                  {dashboard.data.library.instances.map((instance, index) => {
                    const state = healthState(
                      instance,
                      libraryHealth.data?.syncing === true,
                    )
                    const breakdown = showLanguageBreakdown(
                      dashboard.data.library.target_languages,
                    )
                    return (
                      <div
                        key={`${instance.kind}-${instance.name}-${index}`}
                        className="rounded-lg border border-ink-800 bg-ink-950/40 p-4"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <div className="flex flex-wrap items-center gap-2">
                            <Link
                              to={`/library/${instance.kind}`}
                              className={linkClass}
                            >
                              {instance.name}
                            </Link>
                            <Badge tone={state.tone}>{state.label}</Badge>
                          </div>
                          <span
                            className="text-xs text-zinc-500"
                            title={instance.last_error || undefined}
                          >
                            Last sync: {relativeTime(instance.last_sync_at ?? instance.last_attempt_at)}
                          </span>
                        </div>
                        {(!instance.configured ||
                          !instance.enabled ||
                          instance.last_ok === null) && (
                          <p className="mt-2 text-sm text-zinc-400">
                            {!instance.configured
                              ? 'Not configured in Settings.'
                              : !instance.enabled
                                ? 'This connection is disabled.'
                                : 'This connection has not synced yet.'}{' '}
                            <Link to={arrSettingsHref(instance.kind)} className={linkClass}>
                              Open connection settings
                            </Link>
                          </p>
                        )}
                        <dl className="mt-3 grid gap-2 sm:grid-cols-3">
                          <Stat label="Titles" value={instance.titles} />
                          <Stat label="With a dub" value={instance.with_dub} />
                          <Stat
                            label="Missing a wanted language"
                            value={instance.missing_wanted}
                          />
                        </dl>
                        {breakdown && instance.missing_by_language.length > 0 && (
                          <div
                            className="mt-3"
                            data-testid={`missing-by-language-${instance.kind}`}
                          >
                            <p className="text-xs uppercase tracking-wide text-zinc-500">
                              Missing by language
                            </p>
                            <ul className="mt-1 flex flex-wrap gap-3 text-sm text-zinc-300">
                              {instance.missing_by_language.map((entry) => (
                                <li key={entry.language}>
                                  {entry.language}: {entry.titles}
                                </li>
                              ))}
                            </ul>
                          </div>
                        )}
                      </div>
                    )
                  })}
                </div>
              )}
            </div>
          ) : dashboard.isLoading ? (
            <Spinner label="Loading coverage" />
          ) : null}
        </Card>

        {/* 2. Queues */}
        <Card
          title="Queues"
          description="Library Import rows waiting for a decision and mux jobs waiting in the queue."
        >
          <div className="space-y-5">
            {watchFiles.data?.scan_error && (
              <Alert tone="warning">{watchFiles.data.scan_error}</Alert>
            )}
            {watchFiles.error && (
              <Alert>Could not load Library Import: {watchFiles.error.message}</Alert>
            )}
            {muxQueue.error && (
              <Alert>Could not load Mux Queue: {muxQueue.error.message}</Alert>
            )}

            <section aria-label="Library Import queue">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-semibold uppercase tracking-wider text-zinc-500">
                  Library Import
                </h3>
                <Link to="/library-import" className={linkClass}>
                  Open Library Import
                </Link>
              </div>
              {watchFiles.isLoading ? (
                <Spinner label="Loading Library Import" />
              ) : watchFiles.data ? (
                !watchFiles.data.configured ? (
                  <p className="mt-2 text-sm text-zinc-400">
                    The Watch Folder is not configured.{' '}
                    <Link to="/settings?section=storage.paths" className={linkClass}>
                      Configure storage paths
                    </Link>
                  </p>
                ) : (
                  (() => {
                    const buckets = dashboardImportBuckets(watchFiles.data.items)
                    const total =
                      buckets.identification +
                      buckets.language +
                      buckets.ready +
                      buckets.parked
                    if (total === 0) {
                      return (
                        <p className="mt-2 text-sm text-zinc-400">
                          No import items are waiting.
                        </p>
                      )
                    }
                    return (
                      <dl className="mt-2 grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
                        <Stat
                          label="Waiting for identification"
                          value={buckets.identification}
                        />
                        <Stat
                          label="Waiting for language"
                          value={buckets.language}
                        />
                        <Stat label="Ready to approve" value={buckets.ready} />
                        <Stat label="Parked" value={buckets.parked} />
                      </dl>
                    )
                  })()
                )
              ) : null}
            </section>

            <section aria-label="Mux Queue">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-semibold uppercase tracking-wider text-zinc-500">
                  Mux Queue
                </h3>
                <Link to="/mux" className={linkClass}>
                  Open Mux Queue
                </Link>
              </div>
              {muxQueue.isLoading ? (
                <Spinner label="Loading Mux Queue" />
              ) : muxQueue.data ? (
                muxQueue.data.items.length === 0 ? (
                  <p className="mt-2 text-sm text-zinc-400">
                    No mux jobs are waiting.
                  </p>
                ) : (
                  <p className="mt-2 text-sm text-zinc-300">
                    <span className="text-lg font-semibold text-zinc-100">
                      {muxQueue.data.items.length}
                    </span>{' '}
                    waiting
                  </p>
                )
              ) : null}
            </section>
          </div>
        </Card>

        {/* 3. Audio Vault */}
        <Card
          title="Audio Vault"
          description="Stored archive tracks and Vault Set health."
          actions={
            <Link to="/vault" className={linkClass}>
              Open Audio Vault
            </Link>
          }
        >
          {dashboard.data ? (
            (() => {
              const vault = dashboard.data.vault
              const root = dashboard.data.health.vault_root
              const empty =
                vault.tracks === 0 &&
                vault.complete_sets === 0 &&
                vault.incomplete_sets === 0
              const sizeValue =
                vault.size_bytes !== null ? (
                  formatBytes(vault.size_bytes)
                ) : !root.configured ? (
                  <Link to="/settings?section=storage.paths" className={linkClass}>
                    Not configured
                  </Link>
                ) : !root.available ? (
                  <span title={root.error || undefined}>Unavailable</span>
                ) : (
                  '—'
                )
              return (
                <div className="space-y-4">
                  {vault.missing_files > 0 && (
                    <Alert tone="warning">
                      {vault.missing_files} archived{' '}
                      {vault.missing_files === 1 ? 'file is' : 'files are'} missing
                      from disk.
                    </Alert>
                  )}
                  {empty && (
                    <p className="text-sm text-zinc-400">The Audio Vault is empty.</p>
                  )}
                  <dl className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
                    <Stat label="Tracks stored" value={vault.tracks} />
                    <Stat
                      label="Complete sets"
                      value={vault.complete_sets}
                      hint="Live Vault Sets whose member files all exist and are not mixed."
                    />
                    <Stat
                      label="Incomplete sets"
                      value={vault.incomplete_sets}
                      hint="Live Vault Sets that are installing, retiring, need attention, miss a file or are mixed."
                    />
                    <Stat label="Size on disk" value={sizeValue} />
                  </dl>
                  <p className="text-xs text-zinc-500">
                    Complete sets: live sets whose member files all exist and are not
                    mixed. Incomplete sets: installing, retiring, needing attention,
                    missing a file or mixed.
                  </p>
                </div>
              )
            })()
          ) : dashboard.isLoading ? (
            <Spinner label="Loading vault summary" />
          ) : null}
        </Card>

        {/* 4. Work in progress */}
        <Card
          title="Work in progress"
          description="Running audio extractions and mux jobs."
          actions={
            <Link to="/history" className={linkClass}>
              Open History
            </Link>
          }
        >
          {watchFiles.isLoading || muxQueue.isLoading ? (
            <Spinner label="Loading work in progress" />
          ) : workItems.length === 0 ? (
            <p className="text-sm text-zinc-400">No job is running.</p>
          ) : (
            <ul className="space-y-2">
              {workItems.map((item) => (
                <WorkItemRow key={item.id} item={item} now={now} />
              ))}
            </ul>
          )}
        </Card>

        {/* 5. Health strip */}
        <Card
          title="Health"
          description="External tool availability, arr sync health and free space on the vault root."
        >
          <div className="space-y-5">
            {health.error && (
              <Alert>Could not load tool health: {health.error.message}</Alert>
            )}
            {libraryHealth.error && (
              <Alert>Could not load arr health: {libraryHealth.error.message}</Alert>
            )}

            <section aria-label="External tools">
              <SectionHeading>External tools</SectionHeading>
              {health.isLoading ? (
                <Spinner label="Checking tools" />
              ) : health.data ? (
                <div className="mt-2 flex flex-wrap gap-2">
                  {Object.entries(health.data.tools).map(([name, tool]) => (
                    <span
                      key={name}
                      data-testid={`tool-${name}`}
                      className="inline-flex items-center gap-2 rounded-lg border border-ink-800 bg-ink-950/50 px-3 py-1.5"
                    >
                      <span className="font-mono text-sm text-zinc-100">{name}</span>
                      <Badge tone={tool.available ? 'success' : 'warning'}>
                        {tool.available ? 'available' : 'missing'}
                      </Badge>
                    </span>
                  ))}
                </div>
              ) : null}
            </section>

            <section aria-label="Arr sync health">
              <SectionHeading>Arr sync health</SectionHeading>
              {libraryHealth.isLoading ? (
                <Spinner label="Checking arr health" />
              ) : libraryHealth.data ? (
                libraryHealth.data.instances.length === 0 ? (
                  <p className="mt-2 text-sm text-zinc-400">
                    <span>No arr connections configured.</span>{' '}
                    <Link to="/settings?section=arr.radarr" className={linkClass}>
                      Connect Radarr
                    </Link>{' '}
                    <Link to="/settings?section=arr.sonarr" className={linkClass}>
                      Connect Sonarr
                    </Link>
                  </p>
                ) : (
                  <ul className="mt-2 space-y-2">
                    {libraryHealth.data.instances.map((instance, index) => {
                      const state = healthState(
                        instance,
                        libraryHealth.data?.syncing === true,
                      )
                      return (
                        <li
                          key={`${instance.kind}-${instance.name}-${index}`}
                          className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-ink-800 bg-ink-950/50 px-3 py-2"
                        >
                          <span className="flex flex-wrap items-center gap-2 text-sm text-zinc-200">
                            {instance.name}
                            <Badge tone={state.tone}>{state.label}</Badge>
                          </span>
                          <span
                            className="text-xs text-zinc-500"
                            title={instance.last_error || undefined}
                          >
                            {relativeTime(instance.last_sync_at)}
                          </span>
                        </li>
                      )
                    })}
                  </ul>
                )
              ) : null}
            </section>

            <section aria-label="Vault free space">
              <SectionHeading>Vault free space</SectionHeading>
              {dashboard.data ? (
                (() => {
                  const root = dashboard.data.health.vault_root
                  if (!root.configured) {
                    return (
                      <p className="mt-2 text-sm text-zinc-400">
                        The vault folder is not configured.{' '}
                        <Link
                          to="/settings?section=storage.paths"
                          className={linkClass}
                        >
                          Configure storage paths
                        </Link>
                      </p>
                    )
                  }
                  if (!root.available) {
                    return (
                      <div className="mt-2">
                        <Alert tone="warning">
                          Vault folder is unavailable
                          {root.error ? `: ${root.error}` : '.'}
                        </Alert>
                      </div>
                    )
                  }
                  return (
                    <p
                      className="mt-2 text-sm text-zinc-300"
                      data-testid="vault-free-space"
                    >
                      {formatBytes(root.free_bytes)} free of{' '}
                      {formatBytes(root.total_bytes)}
                    </p>
                  )
                })()
              ) : dashboard.isLoading ? (
                <Spinner label="Checking vault space" />
              ) : null}
            </section>
          </div>
        </Card>
      </div>
    </div>
  )
}
