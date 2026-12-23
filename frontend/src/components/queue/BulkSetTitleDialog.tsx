import { useEffect, useState, type RefObject } from 'react'
import type { MatchTitleItem, ReprocessImportRow, WatchFile } from '../../lib/api'
import { useDebouncedValue, useMatchTitleSearch } from '../../lib/hooks'
import { Drawer } from '../Drawer'
import { Alert, Badge, Button, Input, Spinner } from '../ui'

export type BulkSetTitleDialogProps = {
  open: boolean
  /** The selection captured when the action was clicked. */
  files: readonly WatchFile[]
  onClose: () => void
  /** Sends one reprocess entry per captured candidate for the picked title. */
  onSubmit: (rows: ReprocessImportRow[]) => void
  busy?: boolean
  returnFocusRef?: RefObject<HTMLElement | null>
}

function mediaTypeLabel(mediaType: string): string {
  if (mediaType === 'movie') return 'Film'
  if (mediaType === 'series') return 'Series'
  return mediaType || '—'
}

function mediaTypeTone(mediaType: string): 'accent' | 'violet' | 'neutral' {
  if (mediaType === 'movie') return 'accent'
  if (mediaType === 'series') return 'violet'
  return 'neutral'
}

function rowsFor(files: readonly WatchFile[], libraryCacheId: number): ReprocessImportRow[] {
  return files.flatMap((file) =>
    file.candidate ? [{ id: file.candidate.id, library_cache_id: libraryCacheId }] : [],
  )
}

/**
 * Mirror-only title picker for bulk Set series/film. The filter reaches the
 * synced library read (`/api/library-import/search-titles`), never an arr
 * lookup; picking a film sends its own cache row id and picking a series sends
 * the representative episode cache row the mirror grouped it under.
 */
export function BulkSetTitleDialog({
  open,
  files,
  onClose,
  onSubmit,
  busy = false,
  returnFocusRef,
}: BulkSetTitleDialogProps) {
  const [filter, setFilter] = useState('')
  const debounced = useDebouncedValue(filter, 300)
  const search = useMatchTitleSearch(debounced, open)

  // oxlint-disable react/set-state-in-effect -- opening starts from a blank filter
  useEffect(() => {
    if (!open) return
    setFilter('')
  }, [open])
  // oxlint-enable react/set-state-in-effect

  const items: MatchTitleItem[] = search.data?.items ?? []

  const pick = (item: MatchTitleItem) => {
    if (busy) return
    onSubmit(rowsFor(files, item.library_cache_id))
  }

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title="Set series/film"
      description="Pick the series or film for every selected source from the synced library. This only pins the choice and reprocesses the selected rows; nothing is approved."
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
        <Input
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
          placeholder="Filter series and films…"
          aria-label="Filter series and films"
          autoComplete="off"
        />

        {search.isPending && (
          <div data-testid="set-title-loading">
            <Spinner label="Searching the synced library" />
          </div>
        )}
        {search.isError && <Alert>{search.error.message}</Alert>}
        {!search.isPending && !search.isError && items.length === 0 && (
          <p
            data-testid={filter.trim() === '' ? 'set-title-empty' : 'set-title-no-match'}
            className="text-sm text-zinc-400"
          >
            {filter.trim() === ''
              ? 'No series or films in the synced library.'
              : 'No series or films match this filter.'}
          </p>
        )}

        {!search.isPending && !search.isError && items.length > 0 && (
          <div className="overflow-x-auto rounded-lg border border-ink-800">
            <table
              aria-label="Series and films"
              className="w-full min-w-[36rem] border-collapse text-left"
            >
              <thead>
                <tr className="border-b border-ink-800 bg-ink-900/60 text-[11px] uppercase tracking-wider text-zinc-500">
                  <th scope="col" className="px-4 py-3 font-medium">Title</th>
                  <th scope="col" className="px-4 py-3 font-medium">Year</th>
                  <th scope="col" className="px-4 py-3 font-medium">TVDB ID</th>
                  <th scope="col" className="px-4 py-3 font-medium">IMDB ID</th>
                </tr>
              </thead>
              <tbody>
                {items.map((item) => (
                  <tr
                    key={`${item.media_type}-${item.library_cache_id}`}
                    data-testid={`set-title-row-${item.media_type}-${item.library_cache_id}`}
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
                          {mediaTypeLabel(item.media_type)}
                        </Badge>
                        <span className="truncate">{item.title}</span>
                      </button>
                    </td>
                    <td className="px-4 py-2 text-xs text-zinc-400">{item.year || '—'}</td>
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
