import { useCallback, useEffect, useRef, useState, type RefObject } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import {
  api,
  type ImportIdentifyCandidate,
  type ImportIdentifyResponse,
  type WatchFile,
} from '../../lib/api'
import { expectWatchFilesAutoMatch, queryKeys } from '../../lib/hooks'
import {
  canMatch,
  identifyCandidateKey,
  identifyCandidateLabel,
  pickCoordinates,
  sourceMediaHeading,
  type IdentifyMatchSelection,
} from '../../lib/library-import-identify'
import { Drawer } from '../Drawer'
import { Button, Select, Spinner } from '../ui'
import { IdentifyFailure, IdentifyResult } from './IdentifyResult'

/** The one sentence a row outside the match gate says, named by the plan. */
const SKIPPED_SENTENCE = 'This row is not waiting for a match.'

/** How many lookups run at once; each is one arr call, so the pool stays small. */
const CONCURRENCY = 2

type Lookup =
  | { status: 'idle' }
  | { status: 'loading' }
  | { status: 'ok'; result: ImportIdentifyResponse }
  | { status: 'failed'; error: Error }
  | { status: 'skipped' }

type RowState = {
  lookup: Lookup
  /** The arr kind this row's last lookup used; empty string is Auto. */
  kind: string
  pickingId: number | null
  pickError: Error | null
  /** The candidate the operator picked, keyed by coordinates; null until picked. */
  matched: IdentifyMatchSelection | null
}

/** Rows are captured by the page; only a row with a candidate has an id. */
function rowKey(file: WatchFile): number | null {
  return file.candidate ? file.candidate.id : null
}

const idleRow = (): RowState => ({
  lookup: { status: 'idle' },
  kind: '',
  pickingId: null,
  pickError: null,
  matched: null,
})

const loadingRow = (kind: string): RowState => ({
  lookup: { status: 'loading' },
  kind,
  pickingId: null,
  pickError: null,
  matched: null,
})

const skippedRow = (kind: string): RowState => ({
  lookup: { status: 'skipped' },
  kind,
  pickingId: null,
  pickError: null,
  matched: null,
})

/**
 * Bulk Identify (#537): opening waits for an explicit arr scope and Start
 * before any read-only lookup runs. Each captured row is looked up once per
 * run (concurrency 2), and a per-row pick is the only write. Closing aborts
 * the pool and discards results, because nothing here writes until a
 * candidate button is clicked.
 */
export function BulkIdentifyDrawer({
  open,
  files,
  onClose,
  returnFocusRef,
}: {
  open: boolean
  /**
   * The selection captured when the action was clicked. A later selection
   * change never re-scopes the run; rows that left still answer for themselves.
   */
  files: readonly WatchFile[]
  onClose: () => void
  returnFocusRef?: RefObject<HTMLElement | null>
}) {
  const queryClient = useQueryClient()
  const [rows, setRows] = useState<Record<number, RowState>>({})
  // The mirror the async pool and a restart read; state alone is one render behind.
  const rowsRef = useRef<Record<number, RowState>>({})
  const [scope, setScope] = useState<string | null>(null)
  const [started, setStarted] = useState(false)
  const abortRef = useRef<AbortController | null>(null)

  const commit = useCallback((next: Record<number, RowState>) => {
    rowsRef.current = next
    setRows(next)
  }, [])

  const updateRow = useCallback((id: number, patch: Partial<RowState>) => {
    const current = rowsRef.current
    commit({ ...current, [id]: { ...current[id], ...patch } })
  }, [commit])

  const lookup = useCallback(
    async (id: number, rowKind: string, signal: AbortSignal) => {
      updateRow(id, { lookup: { status: 'loading' }, kind: rowKind, pickError: null })
      try {
        const result = await api.identifyImportItem(id, {
          kind: rowKind === '' ? undefined : rowKind,
          signal,
        })
        // A closed drawer (or a superseded run) must not write a stale answer.
        if (signal.aborted) return
        expectWatchFilesAutoMatch(queryClient)
        updateRow(id, { lookup: { status: 'ok', result } })
      } catch (error) {
        if (signal.aborted) return
        expectWatchFilesAutoMatch(queryClient)
        updateRow(id, { lookup: { status: 'failed', error: error as Error } })
      }
    },
    [updateRow, queryClient],
  )

  /** Two workers over one queue: each awaits one lookup before taking the next id. */
  const runPool = useCallback(
    async (ids: number[], runKind: string, signal: AbortSignal) => {
      let index = 0
      const worker = async () => {
        while (index < ids.length && !signal.aborted) {
          const id = ids[index]
          index += 1
          await lookup(id, runKind, signal)
        }
      }
      await Promise.all(Array.from({ length: CONCURRENCY }, worker))
    },
    [lookup],
  )

  const startRun = useCallback(
    (runKind: string) => {
      abortRef.current?.abort()
      const controller = new AbortController()
      abortRef.current = controller
      const seeded: Record<number, RowState> = {}
      const eligible: number[] = []
      for (const file of files) {
        const id = rowKey(file)
        if (id === null) continue
        const prior = rowsRef.current[id]
        // A row already matched by hand is done; a kind change never unpicks it.
        if (prior?.matched) {
          seeded[id] = prior
          continue
        }
        if (!canMatch(file.candidate)) {
          seeded[id] = skippedRow(runKind)
          continue
        }
        seeded[id] = loadingRow(runKind)
        eligible.push(id)
      }
      commit(seeded)
      void runPool(eligible, runKind, controller.signal)
    },
    [files, commit, runPool],
  )

  // Opening is idle: every candidate row waits un-looked-up until the operator
  // chooses a scope and clicks Start. Closing aborts whatever is in flight; a
  // result never lands in a closed drawer.
  // oxlint-disable react/set-state-in-effect -- opening resets the drawer to idle
  useEffect(() => {
    if (!open) return
    setScope(null)
    setStarted(false)
    const seeded: Record<number, RowState> = {}
    for (const file of files) {
      const id = rowKey(file)
      if (id === null) continue
      seeded[id] = idleRow()
    }
    commit(seeded)
    return () => {
      abortRef.current?.abort()
      abortRef.current = null
    }
  }, [open, files, commit])
  // oxlint-enable react/set-state-in-effect

  const retry = (id: number) => {
    const controller = abortRef.current
    if (!controller || controller.signal.aborted) return
    void lookup(id, rowsRef.current[id]?.kind ?? scope ?? '', controller.signal)
  }

  const chooseKind = (id: number, chosen: string) => {
    const controller = abortRef.current
    if (!controller || controller.signal.aborted) return
    void lookup(id, chosen, controller.signal)
  }

  const changeScope = (next: string) => {
    setScope(next)
    if (!started) return
    // The operator is narrowing the libraries deliberately: re-run the rows that
    // are still waiting, preserving rows already matched by hand.
    startRun(next)
  }

  const startLookup = () => {
    if (scope === null) return
    setStarted(true)
    startRun(scope)
  }

  const pick = async (id: number, candidate: ImportIdentifyCandidate) => {
    updateRow(id, { pickingId: candidate.library_cache_id, pickError: null })
    try {
      await api.matchImportItem(id, candidate.library_cache_id, pickCoordinates(candidate))
      expectWatchFilesAutoMatch(queryClient)
      updateRow(id, {
        matched: {
          key: identifyCandidateKey(candidate),
          label: identifyCandidateLabel(candidate),
        },
        pickingId: null,
      })
      await queryClient.invalidateQueries({ queryKey: queryKeys.watchFiles })
    } catch (error) {
      updateRow(id, { pickingId: null, pickError: error as Error })
    }
  }

  const ordered = files.flatMap((file) => {
    const id = rowKey(file)
    const row = id === null ? undefined : rows[id]
    return id !== null && row !== undefined && file.candidate ? [{ id, file, row }] : []
  })
  const settled = ordered.filter(
    ({ row }) => row.lookup.status !== 'idle' && row.lookup.status !== 'loading',
  ).length

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title="Identify sources"
      description="Look up each selected source in the arr and pick the library item it should match. Looking up writes nothing: a row changes only when you click a candidate."
      size="xl"
      returnFocusRef={returnFocusRef}
      footer={
        <p data-testid="bulk-identify-summary" role="status" className="text-xs text-zinc-500">
          {settled} of {ordered.length} looked up.
        </p>
      }
    >
      <div className="space-y-3">
        <div className="flex max-w-sm items-center gap-2">
          <Select
            aria-label="Arr library"
            value={scope ?? 'unset'}
            onChange={(event) => changeScope(event.target.value)}
          >
            <option value="unset" disabled>
              Choose a library scope
            </option>
            <option value="">Auto (both libraries)</option>
            <option value="radarr">Radarr</option>
            <option value="sonarr">Sonarr</option>
          </Select>
          <Button
            className="shrink-0"
            size="sm"
            disabled={scope === null}
            onClick={startLookup}
          >
            Start lookup
          </Button>
        </div>

        {/* The generated list may be long; the drawer's body scrolls, not each row. */}
        <ul aria-label="Identify results" className="space-y-3">
          {ordered.map(({ id, file, row }) => (
            <li
              key={id}
              data-testid={`bulk-identify-row-${id}`}
              className="rounded-lg border border-ink-800 bg-ink-950/40 px-4 py-3"
            >
              <div className="flex flex-wrap items-baseline justify-between gap-2">
                <p className="truncate text-sm font-medium text-zinc-200">
                  {file.candidate ? sourceMediaHeading(file.candidate, file.filename) : file.filename}
                </p>
                <p className="min-w-0 truncate font-mono text-[11px] text-zinc-500">
                  {file.filename}
                </p>
              </div>

              {row.matched !== null && (
                <p
                  role="status"
                  data-testid={`bulk-identify-matched-${id}`}
                  className="mt-2 text-xs text-emerald-300"
                >
                  Match set — {row.matched.label}
                </p>
              )}

              {row.lookup.status === 'idle' && (
                <p className="mt-2 text-xs text-zinc-400">Not looked up yet.</p>
              )}

              {row.lookup.status === 'loading' && (
                <div className="mt-2 flex items-center gap-2 text-xs text-zinc-400">
                  <Spinner label="Looking up the source" /> Looking up…
                </div>
              )}

              {row.lookup.status === 'skipped' && (
                <p className="mt-2 text-xs text-amber-300/90">{SKIPPED_SENTENCE}</p>
              )}

              {row.lookup.status === 'failed' && (
                <>
                  <IdentifyFailure
                    error={row.lookup.error}
                    identifyingKind={row.kind === '' ? undefined : row.kind}
                    onChooseKind={(chosen) => chooseKind(id, chosen)}
                  />
                  <div className="mt-2">
                    <Button variant="secondary" size="sm" onClick={() => retry(id)}>
                      Retry
                    </Button>
                  </div>
                </>
              )}

              {row.lookup.status === 'ok' && (
                <IdentifyResult
                  result={row.lookup.result}
                  pickingId={row.pickingId}
                  onPick={(candidate) => void pick(id, candidate)}
                  pickError={row.pickError}
                  matched={row.matched}
                />
              )}
            </li>
          ))}
        </ul>
      </div>
    </Drawer>
  )
}
