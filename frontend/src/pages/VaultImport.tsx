import { useState } from 'react'
import { Link } from 'react-router-dom'
import type {
  VaultImportApplyResult,
  VaultImportMatchItem,
  VaultImportOverride,
  VaultImportReason,
  VaultImportRow,
} from '../lib/api'
import { useVaultImportApply, useVaultImportScan, useVaultImportStatus } from '../lib/hooks'
import {
  buildImportApplyRows,
  importApplyResultMeta,
  importFailureView,
  importLinkFor,
  importMediaTypeLabel,
  importRowReasonText,
  importRowStatusMeta,
  importWarningText,
  overrideForCandidate,
} from '../lib/vault-import'
import { ImportMatchDialog } from '../components/vault/ImportMatchDialog'
import {
  Alert,
  Badge,
  Button,
  Card,
  Checkbox,
  EmptyState,
  PageHeader,
  Spinner,
} from '../components/ui'

function ReasonList({ reasons }: { reasons: readonly VaultImportReason[] }) {
  return (
    <ul className="mt-1 space-y-1">
      {reasons.map((reason) => {
        const link = importLinkFor(reason.link)
        return (
          <li key={reason.code}>
            {reason.message}
            {link && (
              <>
                {' '}
                <Link
                  to={link.to}
                  className="font-medium text-accent-400 hover:text-accent-300"
                >
                  {link.label}
                </Link>
              </>
            )}
          </li>
        )
      })}
    </ul>
  )
}

function FailureAlert({ error }: { error: unknown }) {
  const failure = importFailureView(error)
  const link = importLinkFor(failure.link)
  return (
    <Alert tone="warning">
      <p>{failure.message}</p>
      {link && (
        <p className="mt-1">
          <Link to={link.to} className="font-medium text-accent-400 hover:text-accent-300">
            {link.label}
          </Link>
        </p>
      )}
    </Alert>
  )
}

function matchSummary(row: VaultImportRow): { title: string; meta: string } {
  if (row.vault_media) {
    const media = row.vault_media
    const title = media.year > 0 ? `${media.title} (${media.year})` : media.title
    const ids: string[] = []
    if (media.tmdb_id > 0) ids.push(`tmdb-${media.tmdb_id}`)
    if (media.tvdb_id > 0) ids.push(`tvdb-${media.tvdb_id}`)
    if (media.imdb_id.trim() !== '') ids.push(media.imdb_id.trim())
    const meta = [importMediaTypeLabel(media.media_type), ...ids].join(' · ')
    return { title, meta }
  }
  if (row.parsed) {
    const parsed = row.parsed
    const title = parsed.year > 0 ? `${parsed.title} (${parsed.year})` : parsed.title
    const meta = ['from filename', importMediaTypeLabel(parsed.media_type)].join(' · ')
    return { title, meta }
  }
  return { title: '—', meta: '' }
}

function filenameFacts(row: VaultImportRow): string {
  const parsed = row.parsed
  if (!parsed) return ''
  const parts = [
    parsed.season !== null && parsed.episode !== null
      ? `S${String(parsed.season).padStart(2, '0')}E${String(parsed.episode).padStart(2, '0')}`
      : '',
    parsed.variant,
    parsed.role,
    parsed.lang_iso2,
  ].filter((part) => part !== '')
  return parts.join(' · ')
}

/**
 * Vault Import (Part B): scans the one configured vault root read-only, previews
 * every canonical .mka file against the synced arr mirror, offers a mirror-only
 * manual match, and rebuilds the catalogue for the selected rows. The file path
 * is never editable or renamed here.
 */
export function VaultImportPage() {
  const status = useVaultImportStatus()
  const scan = useVaultImportScan()
  const apply = useVaultImportApply()

  const [rows, setRows] = useState<VaultImportRow[] | null>(null)
  const [overrides, setOverrides] = useState<Record<string, VaultImportOverride>>({})
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [matchTarget, setMatchTarget] = useState<VaultImportRow | null>(null)
  const [applyResponse, setApplyResponse] = useState<{
    results: VaultImportApplyResult[]
    imported: number
    failed: number
  } | null>(null)

  const ready = status.data?.ready === true
  const root = status.data?.vault_root || ''
  const busy = scan.isPending || apply.isPending
  const scanRoot = scan.data?.vault_root || root

  const scanRows = rows ?? []
  const selectableRows = scanRows.filter((row) => row.selectable)
  const selectedRows = selectableRows.filter((row) => selected.has(row.path))
  const resultByPath = new Map<string, VaultImportApplyResult>()
  for (const result of applyResponse?.results ?? []) resultByPath.set(result.path, result)

  const runScan = (nextOverrides: Record<string, VaultImportOverride>) => {
    setApplyResponse(null)
    scan.mutate(Object.values(nextOverrides), {
      onSuccess: (data) => {
        setRows(data.rows)
        setSelected(new Set(data.rows.filter((row) => row.selectable && row.recommended).map((row) => row.path)))
      },
    })
  }

  const toggleRow = (path: string, checked: boolean) => {
    setSelected((current) => {
      const next = new Set(current)
      if (checked) next.add(path)
      else next.delete(path)
      return next
    })
  }

  const toggleAll = (checked: boolean) => {
    setSelected(checked ? new Set(selectableRows.map((row) => row.path)) : new Set())
  }

  const applyManualMatch = (row: VaultImportRow, item: VaultImportMatchItem) => {
    if (!row.parsed) return
    const parsedType = row.parsed.media_type
    if (item.media_type !== parsedType) return
    const nextOverrides = {
      ...overrides,
      [row.path]: overrideForCandidate(row.path, parsedType, item),
    }
    setOverrides(nextOverrides)
    setMatchTarget(null)
    runScan(nextOverrides)
  }

  const clearManualMatch = (row: VaultImportRow) => {
    const nextOverrides = { ...overrides }
    delete nextOverrides[row.path]
    setOverrides(nextOverrides)
    setMatchTarget(null)
    runScan(nextOverrides)
  }

  const applySelected = () => {
    const payload = buildImportApplyRows(scanRows, selected, overrides)
    if (payload.length === 0) return
    setApplyResponse(null)
    apply.mutate(payload, {
      onSuccess: (response) => {
        setApplyResponse(response)
        setSelected(new Set())
      },
    })
  }

  const rootPlaceholder = status.isLoading
    ? 'Loading…'
    : status.isError
      ? 'Unavailable'
      : 'Not configured'

  return (
    <div className="theme-page">
      <PageHeader
        title="Import media"
        section="Media"
        parent={{ label: 'Library', to: '/vault' }}
        breadcrumbPage="Vault Import"
        description="Vault Import scans the configured vault folder and rebuilds the library catalogue from canonical .mka files. Files on disk are read-only: nothing is renamed or modified."
        status={
          rows !== null
            ? {
                label: `${rows.length} ${rows.length === 1 ? 'file' : 'files'}`,
                tone: rows.length > 0 ? 'accent' : 'neutral',
              }
            : undefined
        }
      />

      <div className="space-y-5">
        <Card
          title="Step 1 — Vault folder"
          description="Confirm the one configured Audio Vault folder, then scan it read-only. Nothing is written until you apply selected files."
          actions={
            <Button
              size="sm"
              onClick={() => runScan(overrides)}
              disabled={!ready || busy}
            >
              {scan.isPending ? 'Scanning…' : 'Scan'}
            </Button>
          }
        >
          <div className="space-y-3">
            <div>
              <p className="text-xs uppercase tracking-wider text-zinc-500">Vault folder</p>
              <p
                data-testid="vault-import-root"
                className="mt-1 break-all rounded-lg border border-ink-800 bg-ink-950/60 px-3 py-2 font-mono text-xs text-zinc-200"
              >
                {root || rootPlaceholder}
              </p>
              <p className="mt-1 text-xs text-zinc-500">
                The folder comes from Settings → Storage paths. Vault Import never picks another
                path.
              </p>
            </div>

            {status.isLoading && <Spinner label="Checking Vault Import readiness" />}
            {status.isError && (
              <div className="space-y-2">
                <Alert tone="warning">
                  Could not check Vault Import readiness: {status.error.message}
                </Alert>
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => void status.refetch()}
                >
                  Retry
                </Button>
              </div>
            )}
            {status.data && !status.data.ready && (
              <Alert tone="warning">
                <p className="font-medium">Vault Import is not ready yet.</p>
                <ReasonList reasons={status.data.reasons} />
              </Alert>
            )}
          </div>
        </Card>

        {scan.error && <FailureAlert error={scan.error} />}

        {rows !== null && (
          <Card
            title="Step 2 — Preview and select files"
            description="Every .mka found under the vault folder. Selected files rebuild the catalogue one transaction per file; existing files are never moved or rewritten."
            actions={
              <div className="flex items-center gap-2">
                <span className="text-xs text-zinc-500" data-testid="vault-import-selected-count">
                  {selectedRows.length} selected
                </span>
                <Button
                  size="sm"
                  onClick={applySelected}
                  disabled={selectedRows.length === 0 || busy}
                >
                  {apply.isPending ? 'Applying…' : 'Apply selected'}
                </Button>
              </div>
            }
          >
            <div className="space-y-4">
              {apply.error && <FailureAlert error={apply.error} />}
              {applyResponse && (
                <Alert tone={applyResponse.failed > 0 ? 'warning' : 'success'}>
                  Imported {applyResponse.imported} of{' '}
                  {applyResponse.imported + applyResponse.failed} selected{' '}
                  {applyResponse.imported + applyResponse.failed === 1 ? 'file' : 'files'}
                  {applyResponse.failed > 0 ? `; ${applyResponse.failed} failed.` : '.'}
                </Alert>
              )}

              {rows.length === 0 ? (
                <EmptyState
                  testId="vault-import-empty"
                  title="No .mka files found"
                  hint={`Vault Import scanned ${
                    scanRoot || 'the vault folder'
                  } and found no Matroska audio files.`}
                />
              ) : (
                <>
                  <div className="overflow-x-auto rounded-lg border border-ink-800">
                    <table
                      aria-label="Vault import preview"
                      className="w-full min-w-[64rem] border-collapse text-left"
                    >
                      <thead>
                        <tr className="border-b border-ink-800 bg-ink-900/60 text-[11px] uppercase tracking-wider text-zinc-500">
                          <th scope="col" className="w-10 px-3 py-3 font-medium">
                            <Checkbox
                              label="Select all selectable files"
                              checked={
                                selectableRows.length > 0 &&
                                selectedRows.length === selectableRows.length
                              }
                              indeterminate={
                                selectedRows.length > 0 &&
                                selectedRows.length < selectableRows.length
                              }
                              disabled={selectableRows.length === 0 || busy}
                              onChange={(event) => toggleAll(event.target.checked)}
                            />
                          </th>
                          <th scope="col" className="px-4 py-3 font-medium">File</th>
                          <th scope="col" className="px-4 py-3 font-medium">Match</th>
                          <th scope="col" className="px-4 py-3 font-medium">Status</th>
                          <th scope="col" className="px-4 py-3 font-medium">Result</th>
                          <th scope="col" className="px-4 py-3 font-medium">Actions</th>
                        </tr>
                      </thead>
                      <tbody>
                        {rows.map((row) => {
                          const statusMeta = importRowStatusMeta(row.status)
                          const reasonText = importRowReasonText(row)
                          const warningText = row.warning ? importWarningText(row.warning) : ''
                          const result = resultByPath.get(row.path)
                          const resultMeta = result ? importApplyResultMeta(result) : null
                          const match = matchSummary(row)
                          const facts = filenameFacts(row)
                          const override = overrides[row.path]
                          return (
                            <tr
                              key={row.path}
                              data-testid={`vault-import-row-${row.path}`}
                              className="border-b border-ink-800/70 last:border-0"
                            >
                              <td className="px-3 py-3 align-top">
                                <Checkbox
                                  label={`Select ${row.path}`}
                                  checked={row.selectable && selected.has(row.path)}
                                  disabled={!row.selectable || busy}
                                  onChange={(event) => toggleRow(row.path, event.target.checked)}
                                />
                              </td>
                              <td className="max-w-[16rem] px-4 py-3 align-top">
                                <p className="break-all font-mono text-xs text-zinc-200">
                                  {row.path}
                                </p>
                                {facts !== '' && (
                                  <p className="mt-1 text-[11px] text-zinc-500">{facts}</p>
                                )}
                              </td>
                              <td className="max-w-[18rem] px-4 py-3 align-top">
                                <p className="text-sm text-zinc-200">{match.title}</p>
                                {match.meta !== '' && (
                                  <p className="mt-0.5 text-xs text-zinc-500">{match.meta}</p>
                                )}
                              </td>
                              <td className="max-w-[18rem] px-4 py-3 align-top">
                                <Badge tone={statusMeta.tone}>{statusMeta.label}</Badge>
                                {reasonText !== '' && (
                                  <p className="mt-1 text-xs text-zinc-400">{reasonText}</p>
                                )}
                                {warningText !== '' && (
                                  <p className="mt-1 text-xs text-amber-300">{warningText}</p>
                                )}
                              </td>
                              <td className="max-w-[14rem] px-4 py-3 align-top">
                                {result && resultMeta ? (
                                  <div>
                                    <Badge tone={resultMeta.tone}>{resultMeta.label}</Badge>
                                    {resultMeta.detail !== '' && (
                                      <p className="mt-1 text-xs text-zinc-400">
                                        {resultMeta.detail}
                                      </p>
                                    )}
                                  </div>
                                ) : (
                                  <span className="text-xs text-zinc-500">—</span>
                                )}
                              </td>
                              <td className="px-4 py-3 align-top">
                                {row.parsed && (
                                  <div className="flex flex-wrap items-center gap-2">
                                    <Button
                                      type="button"
                                      variant="secondary"
                                      size="sm"
                                      onClick={() => setMatchTarget(row)}
                                      disabled={busy}
                                    >
                                      Manual match
                                    </Button>
                                    {override && (
                                      <Button
                                        type="button"
                                        variant="ghost"
                                        size="sm"
                                        onClick={() => clearManualMatch(row)}
                                        disabled={busy}
                                      >
                                        Clear match
                                      </Button>
                                    )}
                                  </div>
                                )}
                              </td>
                            </tr>
                          )
                        })}
                      </tbody>
                    </table>
                  </div>
                  <p className="text-xs text-zinc-500">
                    Clean matched files are selected by default. Orphans and manual matches can be
                    selected after review; unimportable, already-in-vault and duplicate-conflict
                    rows cannot be selected.
                  </p>
                </>
              )}
            </div>
          </Card>
        )}
      </div>

      {matchTarget && (
        <ImportMatchDialog
          key={matchTarget.path}
          open
          row={matchTarget}
          busy={busy}
          onClose={() => setMatchTarget(null)}
          onPick={(item) => applyManualMatch(matchTarget, item)}
        />
      )}
    </div>
  )
}
