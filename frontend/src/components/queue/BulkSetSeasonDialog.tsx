import type { RefObject } from 'react'
import type { ReprocessImportRow, WatchFile } from '../../lib/api'
import { useMatchSeriesSeasons } from '../../lib/hooks'
import { Drawer } from '../Drawer'
import { Alert, Button, Spinner } from '../ui'

export type BulkSetSeasonDialogProps = {
  open: boolean
  /** The selection captured when the action was clicked. */
  files: readonly WatchFile[]
  /** The one effective series every pending selected row shares. */
  seriesId: number
  onClose: () => void
  /** Sends one reprocess season entry per captured candidate. */
  onSubmit: (rows: ReprocessImportRow[]) => void
  busy?: boolean
  returnFocusRef?: RefObject<HTMLElement | null>
}

function rowsFor(files: readonly WatchFile[], seasonNumber: number): ReprocessImportRow[] {
  return files.flatMap((file) =>
    file.candidate ? [{ id: file.candidate.id, season_number: seasonNumber }] : [],
  )
}

/**
 * Mirror-only season picker for bulk Set season. Seasons come from the synced
 * series mirror; season 0 reads as Specials.
 */
export function BulkSetSeasonDialog({
  open,
  files,
  seriesId,
  onClose,
  onSubmit,
  busy = false,
  returnFocusRef,
}: BulkSetSeasonDialogProps) {
  const seasons = useMatchSeriesSeasons(seriesId, open)
  const items = seasons.data?.items ?? []

  const pick = (seasonNumber: number) => {
    if (busy) return
    onSubmit(rowsFor(files, seasonNumber))
  }

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title="Set season"
      description="Pick the season for every selected source of this series. Setting a season clears any pinned episode override and reprocesses the selected rows."
      size="lg"
      returnFocusRef={returnFocusRef}
      footer={
        <div className="flex justify-end">
          <Button type="button" variant="secondary" onClick={onClose}>
            Cancel
          </Button>
        </div>
      }
    >
      <div className="space-y-3">
        {seasons.isPending && (
          <div data-testid="set-season-loading">
            <Spinner label="Loading seasons" />
          </div>
        )}
        {seasons.isError && <Alert>{seasons.error.message}</Alert>}
        {!seasons.isPending && !seasons.isError && items.length === 0 && (
          <p data-testid="set-season-empty" className="text-sm text-zinc-400">
            No seasons in the synced library for this series.
          </p>
        )}
        {!seasons.isPending && !seasons.isError && items.length > 0 && (
          <ul aria-label="Seasons" className="space-y-2">
            {items.map((season) => {
              const label = season.season_number === 0 ? 'Specials' : `Season ${season.season_number}`
              const count = `${season.episode_count} ${
                season.episode_count === 1 ? 'episode' : 'episodes'
              }`
              return (
                <li key={season.season_number}>
                  <button
                    type="button"
                    data-testid={`set-season-option-${season.season_number}`}
                    onClick={() => pick(season.season_number)}
                    disabled={busy}
                    className="flex w-full items-center justify-between gap-3 rounded-lg border border-ink-700 bg-ink-950/60 px-4 py-2.5 text-left text-sm text-zinc-200 hover:border-accent-500 hover:bg-ink-800 disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-accent-400"
                  >
                    <span>{label}</span>
                    <span className="text-xs text-zinc-500">{count}</span>
                  </button>
                </li>
              )
            })}
          </ul>
        )}
      </div>
    </Drawer>
  )
}
