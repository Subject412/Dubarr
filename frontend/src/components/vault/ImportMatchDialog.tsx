import { useState, type RefObject } from 'react'
import type { VaultImportMatchItem, VaultImportRow } from '../../lib/api'
import { useDebouncedValue, useVaultImportSearchTitles } from '../../lib/hooks'
import { importMediaTypeLabel } from '../../lib/vault-import'
import { Drawer } from '../Drawer'
import { Alert, Badge, Button, Input, Spinner } from '../ui'

export type ImportMatchDialogProps = {
  open: boolean
  /** The parseable preview row whose identity is being overridden. */
  row: VaultImportRow
  onClose: () => void
  onPick: (item: VaultImportMatchItem) => void
  busy?: boolean
  returnFocusRef?: RefObject<HTMLElement | null>
}

function mediaTypeTone(mediaType: string): 'accent' | 'violet' | 'neutral' {
  if (mediaType === 'movie') return 'accent'
  if (mediaType === 'series') return 'violet'
  return 'neutral'
}

function candidateKey(item: VaultImportMatchItem): string {
  return `${item.media_type}-${item.series_id}-${item.tmdb_id}-${item.tvdb_id}`
}

/**
 * Mirror-only manual match picker. It searches `/api/vault/import/search-titles`
 * (never Radarr/Sonarr) and offers the same media kind as the parsed filename;
 * the pick changes media identity only — season, episode, variant, role and
 * language stay from the filename.
 */
export function ImportMatchDialog({
  open,
  row,
  onClose,
  onPick,
  busy = false,
  returnFocusRef,
}: ImportMatchDialogProps) {
  const parsed = row.parsed
  const [filter, setFilter] = useState(parsed?.title ?? '')
  const debounced = useDebouncedValue(filter, 300)
  const search = useVaultImportSearchTitles(debounced, open && parsed !== null)
  const wantedType = parsed?.media_type
  const items = (search.data?.items ?? []).filter((item) => item.media_type === wantedType)

  const pick = (item: VaultImportMatchItem) => {
    if (busy) return
    onPick(item)
  }

  const filenameFacts = parsed
    ? [
        importMediaTypeLabel(parsed.media_type),
        parsed.title,
        parsed.year > 0 ? `(${parsed.year})` : '',
        parsed.season !== null && parsed.episode !== null
          ? `S${String(parsed.season).padStart(2, '0')}E${String(parsed.episode).padStart(2, '0')}`
          : '',
        parsed.variant,
        parsed.role,
        parsed.lang_iso2,
      ]
        .filter((part) => part !== '')
        .join(' · ')
    : ''

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title="Manual match"
      description="Pick the film or series from the synced library mirror. Vault Import keeps the season, episode, variant, role and language from the filename; nothing is fetched from Radarr or Sonarr."
      size="xl"
      returnFocusRef={returnFocusRef}
      footer={
        <div className="flex justify-end">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
        </div>
      }
    >
      <div className="space-y-4">
        <div className="rounded-lg border border-ink-800 bg-ink-950/50 px-3 py-2">
          <p className="break-all font-mono text-xs text-zinc-300">{row.path}</p>
          {filenameFacts !== '' && (
            <p className="mt-1 text-xs text-zinc-500">Filename: {filenameFacts}</p>
          )}
          {parsed && (
            <p className="mt-0.5 text-xs text-zinc-500">
              The pick must be a {importMediaTypeLabel(parsed.media_type).toLowerCase()}; the
              filename's coordinates and tags stay as written.
            </p>
          )}
        </div>

        <Input
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
          placeholder="Filter films and series…"
          aria-label="Filter library mirror titles"
          autoComplete="off"
        />

        {search.isPending && (
          <div data-testid="vault-import-match-loading">
            <Spinner label="Searching the library mirror" />
          </div>
        )}
        {search.isError && (
          <Alert>Could not search the library mirror: {search.error.message}</Alert>
        )}
        {!search.isPending && !search.isError && items.length === 0 && (
          <p data-testid="vault-import-match-empty" className="text-sm text-zinc-400">
            {filter.trim() === ''
              ? `No ${wantedType === 'movie' ? 'films' : 'series'} are in the synced library mirror.`
              : 'No library titles match this filter.'}
          </p>
        )}

        {!search.isPending && !search.isError && items.length > 0 && (
          <div className="overflow-x-auto rounded-lg border border-ink-800">
            <table
              aria-label="Library mirror titles"
              className="w-full min-w-[40rem] border-collapse text-left"
            >
              <thead>
                <tr className="border-b border-ink-800 bg-ink-900/60 text-[11px] uppercase tracking-wider text-zinc-500">
                  <th scope="col" className="px-4 py-3 font-medium">Title</th>
                  <th scope="col" className="px-4 py-3 font-medium">Year</th>
                  <th scope="col" className="px-4 py-3 font-medium">TMDB ID</th>
                  <th scope="col" className="px-4 py-3 font-medium">TVDB ID</th>
                  <th scope="col" className="px-4 py-3 font-medium">IMDB ID</th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr
                    key={candidateKey(item)}
                    data-testid={`vault-import-match-${candidateKey(item)}`}
                    className="border-b border-ink-800/70 last:border-0"
                  >
                    <td className="px-4 py-2">
                      <button
                        type="button"
                        onClick={() => pick(item)}
                        disabled={busy}
                        className="flex w-full items-center gap-2 rounded text-left text-sm text-zinc-200 hover:text-accent-300 disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-accent-400"
                      >
                        <Badge tone={mediaTypeTone(item.media_type)}>
                          {importMediaTypeLabel(item.media_type)}
                        </Badge>
                        <span className="truncate">{item.title}</span>
                      </button>
                    </td>
                    <td className="px-4 py-2 text-xs text-zinc-400">{item.year || '—'}</td>
                    <td className="px-4 py-2 text-xs text-zinc-400">
                      {item.tmdb_id > 0 ? item.tmdb_id : '—'}
                    </td>
                    <td className="px-4 py-2 text-xs text-zinc-400">
                      {item.tvdb_id > 0 ? item.tvdb_id : '—'}
                    </td>
                    <td className="px-4 py-2 font-mono text-xs text-zinc-400">
                      {item.imdb_id.trim() !== '' ? item.imdb_id : '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </Drawer>
  )
}
