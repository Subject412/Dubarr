import { useQueryClient } from '@tanstack/react-query'
import { useHealth, useSettings, queryKeys } from '../lib/hooks'
import { Alert, Badge, Button, Card, InfoTip, PageHeader, Spinner } from '../components/ui'
import { RestartDialog } from '../components/RestartDialog'
import { useRestartFlow } from '../components/useRestartFlow'
import { api, type SettingsEnvelope } from '../lib/api'
import { restartRequiredLabels } from '../lib/settings-restart'
import { helpIdFor } from '../lib/help-id'
import { SYSTEM_HEALTH_HELP } from '../lib/system-help'

function Flag({ label, value, help }: { label: string; value: boolean; help?: string }) {
  return (
    <div className="flex items-center justify-between rounded-lg border border-ink-800 bg-ink-950/50 px-3 py-2">
      <span className="flex items-center gap-1.5 text-sm text-zinc-400">
        {label}
        {help && <InfoTip id={helpIdFor(label)} label={label} text={help} />}
      </span>
      <Badge tone={value ? 'success' : 'warning'}>{value ? 'yes' : 'no'}</Badge>
    </div>
  )
}

export function SystemPage() {
  const health = useHealth()
  const settings = useSettings()
  const queryClient = useQueryClient()
  const restartRequired = settings.data?.restart_required ?? []

  const refreshSettings = async (): Promise<SettingsEnvelope> => {
    const envelope = await api.settings()
    const normalized: SettingsEnvelope = {
      settings: envelope?.settings ?? {},
      restart_required: envelope?.restart_required ?? [],
    }
    queryClient.setQueryData(queryKeys.settings, normalized)
    return normalized
  }

  const restart = useRestartFlow({
    pendingKeys: restartRequired,
    refreshSettings,
    onRestarted: () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.health })
    },
  })

  return (
    <div className="theme-page">
      <PageHeader
        title="System"
        section="System"
        breadcrumbPage="Status"
        description="Readiness of the appliance database, secrets and external tools."
        primaryAction={
          <Button
            variant="secondary"
            size="sm"
            onClick={() => void health.refetch()}
            disabled={health.isFetching}
          >
            {health.isFetching ? 'Refreshing…' : 'Refresh'}
          </Button>
        }
      />

      {health.isLoading && <Spinner label="Checking health" />}
      {health.error && <Alert>Could not load health: {health.error.message}</Alert>}

      <div className="space-y-6">
        {health.data && (
          <>
            <Card>
              <div role="group" aria-labelledby="system-health-heading">
                <h2
                  id="system-health-heading"
                  className="text-sm font-semibold uppercase tracking-wider text-zinc-500"
                >
                  Health
                </h2>
                {health.data.status === 'ok' ? (
                  <p className="mt-1 text-sm text-emerald-300">No issues with your configuration</p>
                ) : (
                  <p data-tone="warning" className="mt-1 text-sm text-amber-300">
                    Configuration needs attention — db {health.data.db_ok ? 'ok' : 'unreachable'}.
                  </p>
                )}
              </div>
              <div className="mt-4 flex flex-wrap items-center gap-3">
                <Badge tone={health.data.status === 'ok' ? 'success' : 'warning'}>
                  {health.data.status}
                </Badge>
                <span className="text-sm text-zinc-400">
                  version <span className="font-mono text-zinc-200">{health.data.version}</span>
                </span>
                <Badge tone={health.data.db_ok ? 'success' : 'danger'}>
                  db {health.data.db_ok ? 'ok' : 'unreachable'}
                </Badge>
              </div>
              <div className="mt-4 grid gap-2 sm:grid-cols-3">
                <Flag
                  label="Keyring"
                  value={health.data.keyring_available}
                  help={SYSTEM_HEALTH_HELP.keyring}
                />
                <Flag label="Secrets initialised" value={health.data.secrets_initialized} />
                <Flag label="Auth initialised" value={health.data.auth_initialized} />
              </div>
            </Card>

            <div>
              <h2 className="mb-3 text-sm font-semibold uppercase tracking-wider text-zinc-500">
                External tools
              </h2>
              <div className="grid gap-3 sm:grid-cols-2">
                {Object.entries(health.data.tools).map(([name, tool]) => (
                  <div
                    key={name}
                    className="rounded-xl border border-ink-800 bg-ink-900 p-5 shadow-sm"
                    data-testid={`tool-${name}`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <h3 className="font-mono text-sm text-zinc-100">{name}</h3>
                      <Badge tone={tool.available ? 'success' : 'warning'}>
                        {tool.available ? 'available' : 'not available'}
                      </Badge>
                    </div>
                    <p className="mt-2 text-xs text-zinc-500">
                      {tool.version ? `version ${tool.version}` : tool.available ? 'version unknown' : 'not built yet'}
                    </p>
                    {tool.path && (
                      <p className="mt-1 truncate font-mono text-[11px] text-zinc-600">{tool.path}</p>
                    )}
                  </div>
                ))}
              </div>
            </div>
          </>
        )}

        <Card title="Restart Dubarr">
          <p className="text-sm text-zinc-400">
            Restart Dubarr to reload the appliance and apply boot-time settings. Active sync
            jobs must finish or be cancelled first.
          </p>
          {restartRequired.length > 0 && (
            <div className="mt-3">
              <p className="text-sm text-amber-300">Restart required to apply:</p>
              <ul className="mt-1 list-disc pl-5 text-sm text-amber-200">
                {restartRequiredLabels(restartRequired).map((label, index) => (
                  <li key={`${label}-${index}`}>{label}</li>
                ))}
              </ul>
            </div>
          )}
          <div className="mt-4">
            <Button
              type="button"
              variant="danger"
              onClick={() => restart.request()}
              disabled={restart.phase === 'restarting'}
            >
              Restart Dubarr
            </Button>
          </div>
        </Card>
      </div>

      <RestartDialog
        phase={restart.phase}
        labels={restart.labels}
        error={restart.error}
        onLater={restart.close}
        onRestartNow={() => void restart.start()}
        onRetry={() => void restart.retry()}
        onReload={() => window.location.reload()}
        onClose={restart.close}
      />
    </div>
  )
}
