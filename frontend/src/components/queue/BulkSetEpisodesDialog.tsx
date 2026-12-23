import { useEffect, useMemo, useState, type RefObject } from 'react'
import type { ReprocessImportRow, WatchFile } from '../../lib/api'
import { useMatchSeasonEpisodes } from '../../lib/hooks'
import { useRowSelection } from '../../lib/use-row-selection'
import { useSelectionKeys } from '../../lib/use-selection-keys'
import { Drawer } from '../Drawer'
import { Alert, Button, Checkbox, Input, Spinner } from '../ui'

export type BulkSetEpisodesDialogProps = {
  open: boolean
  /** The selection captured when the action was clicked. */
  files: readonly WatchFile[]
  /** The one effective series every pending selected row shares. */
  seriesId: number
  /** The one effective season (0 = specials) every pending selected row shares. */
  seasonNumber: number
  onClose: () => void
  /** Sends the sorted selected episode numbers to every captured candidate. */
  onSubmit: (rows: ReprocessImportRow[]) => void
  busy?: boolean
  returnFocusRef?: RefObject<HTMLElement | null>
}

const pad2 = (n: number) => String(n).padStart(2, '0')

function rowsFor(
  files: readonly WatchFile[],
  episodeNumbers: number[],
): ReprocessImportRow[] {
  const sorted = [...new Set(episodeNumbers)].sort((a, b) => a - b)
  return files.flatMap((file) =>
    file.candidate ? [{ id: file.candidate.id, episode_numbers: sorted }] : [],
  )
}

/**
 * Mirror-only episode multi-select picker for bulk Set episodes. One selected
 * episode resolves that episode; two or more pin a multi-episode override that
 * parks the rows. Air dates come from the mirror (`—` when absent).
 */
export function BulkSetEpisodesDialog({
  open,
  files,
  seriesId,
  seasonNumber,
  onClose,
  onSubmit,
  busy = false,
  returnFocusRef,
}: BulkSetEpisodesDialogProps) {
  const episodes = useMatchSeasonEpisodes(seriesId, seasonNumber, open)
  const [filter, setFilter] = useState('')
  const selection = useRowSelection()
  const clearSelection = selection.clear

  // oxlint-disable react/set-state-in-effect -- opening starts from a blank filter/selection
  useEffect(() => {
    if (!open) return
    setFilter('')
    clearSelection()
  }, [open, clearSelection])
  // oxlint-enable react/set-state-in-effect

  const items = useMemo(() => episodes.data?.items ?? [], [episodes.data?.items])
  const filtered = useMemo(() => {
    const query = filter.trim().toLowerCase()
    if (query === '') return items
    return items.filter((episode) => {
      const number = String(episode.episode_number)
      const code = `s${pad2(episode.season_number)}e${pad2(episode.episode_number)}`
      return (
        episode.title.toLowerCase().includes(query) ||
        number.includes(query) ||
        pad2(episode.episode_number).includes(query) ||
        `e${pad2(episode.episode_number)}`.includes(query) ||
        code.includes(query)
      )
    })
  }, [items, filter])

  const visibleIds = useMemo(
    () => filtered.map((episode) => episode.episode_number),
    [filtered],
  )
  const visibleSelectedIds = selection.visibleSelected(visibleIds)
  const hiddenSelected = selection.hiddenCount(visibleIds)
  const selectAllChecked =
    visibleIds.length > 0 && visibleSelectedIds.length === visibleIds.length
  const selectAllPartial = !selectAllChecked && visibleSelectedIds.length > 0
  const selectionKeys = useSelectionKeys({ selection, visibleIds })

  const confirm = () => {
    if (busy || visibleSelectedIds.length === 0) return
    onSubmit(rowsFor(files, visibleSelectedIds))
  }

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title="Select episodes"
      description="Choose one episode to resolve the rows, or several to pin a multi-episode override. The same selection applies to every captured source."
      size="xl"
      returnFocusRef={returnFocusRef}
      footer={
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <p data-testid="set-episodes-selected" className="text-xs text-zinc-500">
              {visibleSelectedIds.length} selected
            </p>
            {hiddenSelected > 0 && (
              <p data-testid="set-episodes-hidden" className="text-xs text-amber-400">
                {hiddenSelected} hidden — not included
              </p>
            )}
          </div>
          <div className="flex items-center gap-2">
            <Button
              type="button"
              variant="secondary"
              data-testid="set-episodes-clear"
              disabled={selection.selected.size === 0}
              onClick={selection.clear}
            >
              Clear
            </Button>
            <Button type="button" variant="secondary" onClick={onClose}>
              Cancel
            </Button>
            <Button
              type="button"
              variant="primary"
              disabled={visibleSelectedIds.length === 0 || busy}
              onClick={confirm}
            >
              Select episode(s)
            </Button>
          </div>
        </div>
      }
    >
      <div className="space-y-4">
        <Input
          value={filter}
          onChange={(event) => setFilter(event.target.value)}
          placeholder="Filter episodes by title or number…"
          aria-label="Filter episodes by title or number"
          autoComplete="off"
        />

        {episodes.isPending && (
          <div data-testid="set-episodes-loading">
            <Spinner label="Loading episodes" />
          </div>
        )}
        {episodes.isError && <Alert>{episodes.error.message}</Alert>}
        {!episodes.isPending && !episodes.isError && items.length === 0 && (
          <p data-testid="set-episodes-empty" className="text-sm text-zinc-400">
            No episodes in this season.
          </p>
        )}

        {!episodes.isPending && !episodes.isError && items.length > 0 && (
          <div
            data-testid="set-episodes-list"
            tabIndex={0}
            className="overflow-x-auto rounded-lg border border-ink-800 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent-400"
            {...selectionKeys.containerProps}
          >
            <table
              aria-label="Season episodes"
              className="w-full min-w-[32rem] border-collapse text-left"
            >
              <thead>
                <tr className="border-b border-ink-800 bg-ink-900/60 text-[11px] uppercase tracking-wider text-zinc-500">
                  <th scope="col" className="w-10 px-3 py-3 font-medium">
                    <Checkbox
                      label={`Select all ${visibleIds.length} filtered episodes`}
                      checked={selectAllChecked}
                      indeterminate={selectAllPartial}
                      disabled={visibleIds.length === 0}
                      onChange={(event) =>
                        selection.setVisible(visibleIds, event.target.checked)
                      }
                      data-testid="set-episodes-select-all"
                    />
                  </th>
                  <th scope="col" className="w-16 px-3 py-3 font-medium">#</th>
                  <th scope="col" className="px-3 py-3 font-medium">Title</th>
                  <th scope="col" className="px-3 py-3 font-medium">Air date</th>
                </tr>
              </thead>
              <tbody>
                {filtered.length === 0 ? (
                  <tr>
                    <td colSpan={4} className="px-3 py-4 text-sm text-zinc-400">
                      <span data-testid="set-episodes-no-match">
                        No episodes match this filter.
                      </span>
                    </td>
                  </tr>
                ) : (
                  filtered.map((episode) => {
                    const checkboxProps = selectionKeys.checkboxProps(episode.episode_number)
                    return (
                      <tr
                        key={episode.library_cache_id}
                        data-testid={`set-episodes-row-${episode.episode_number}`}
                        className="border-b border-ink-800/70 last:border-0"
                      >
                        <td className="px-3 py-2">
                          <Checkbox
                            label={`Select episode ${episode.episode_number}${
                              episode.title ? ` ${episode.title}` : ''
                            }`}
                            {...checkboxProps}
                          />
                        </td>
                        <td className="px-3 py-2 font-mono text-xs text-zinc-400">
                          {episode.episode_number}
                        </td>
                        <td className="px-3 py-2 text-sm text-zinc-200">
                          {episode.title || '—'}
                        </td>
                        <td className="px-3 py-2 font-mono text-xs text-zinc-400">
                          {episode.air_date || '—'}
                        </td>
                      </tr>
                    )
                  })
                )}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </Drawer>
  )
}
