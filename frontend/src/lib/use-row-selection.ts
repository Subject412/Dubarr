import { useCallback, useMemo, useState } from 'react'

/**
 * The ephemeral row selection the checkbox lists share (#537).
 *
 * The set holds candidate ids / job ids / episode numbers only: a watch-folder
 * file the scanner has not recorded has no id and is never selectable. The
 * selection is page state, not URL state — a reload clears it, while the
 * filters survive because they live in the URL. Selecting "all filtered" is a
 * union, so a manual pick hidden by a later filter is kept rather than silently
 * dropped; actions and counts use only the visible selected rows, and the page
 * is what tells the operator how many selected rows the filter hides.
 *
 * Clicks follow spreadsheet semantics: plain / Ctrl / Cmd toggles one row and
 * moves the anchor there; Shift applies the clicked row's new state across the
 * inclusive range in the current visible order without moving the anchor. A
 * missing, hidden or unselected anchor falls back to a plain toggle.
 */
export type SelectionClickMods = {
  shiftKey?: boolean
  ctrlKey?: boolean
  metaKey?: boolean
}

export type SelectionState = {
  selected: ReadonlySet<number>
  anchorId: number | null
}

export type RowSelection = {
  /** All selected ids, including rows hidden by the current filters. */
  selected: ReadonlySet<number>
  anchorId: number | null
  /** Visible selected ids, in the order of visibleIds. */
  visibleSelected(visibleIds: readonly number[]): number[]
  /** Number of selected ids not present in visibleIds. */
  hiddenCount(visibleIds: readonly number[]): number
  /**
   * Plain / Ctrl / Cmd click: toggle id, keep every other selected row, set
   * anchor=id. Shift click: apply clicked row's NEW state (!has(id)) across the
   * inclusive range anchor..id in visibleIds order, without moving the anchor;
   * if anchor is null, not in visibleIds, or not selected, behave as a plain
   * toggle and set anchor=id.
   */
  click(id: number, visibleIds: readonly number[], mods?: SelectionClickMods): void
  /** Header select-all: checked=true unions visible ids; false removes visible ids. */
  setVisible(visibleIds: readonly number[], checked: boolean): void
  /** Remove acted-on ids only; hidden selected ids remain selected. */
  remove(ids: Iterable<number>): void
  clear(): void
  /** Remove selected ids no longer present in the listing (never on filter change). */
  prune(existingIds: ReadonlySet<number>): void
  has(id: number): boolean
}

/** The inclusive range between anchorId and clickedId in visible order, or null when either is hidden. */
export function rangeIds(
  visibleIds: readonly number[],
  anchorId: number,
  clickedId: number,
): number[] | null {
  const anchorIndex = visibleIds.indexOf(anchorId)
  const clickedIndex = visibleIds.indexOf(clickedId)
  if (anchorIndex < 0 || clickedIndex < 0) return null
  const start = Math.min(anchorIndex, clickedIndex)
  const end = Math.max(anchorIndex, clickedIndex)
  return visibleIds.slice(start, end + 1)
}

export function selectionClick(
  state: SelectionState,
  id: number,
  visibleIds: readonly number[],
  mods: SelectionClickMods = {},
): SelectionState {
  const { selected, anchorId } = state
  if (mods.shiftKey && anchorId !== null && selected.has(anchorId)) {
    const range = rangeIds(visibleIds, anchorId, id)
    if (range) {
      const select = !selected.has(id)
      const next = new Set(selected)
      for (const rangeId of range) {
        if (select) next.add(rangeId)
        else next.delete(rangeId)
      }
      return { selected: next, anchorId }
    }
  }
  const next = new Set(selected)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  return { selected: next, anchorId: id }
}

export function setVisibleSelection(
  state: SelectionState,
  visibleIds: readonly number[],
  checked: boolean,
): SelectionState {
  const next = new Set(state.selected)
  let changed = false
  if (checked) {
    for (const id of visibleIds) {
      if (!next.has(id)) {
        next.add(id)
        changed = true
      }
    }
  } else {
    for (const id of visibleIds) {
      if (next.delete(id)) changed = true
    }
  }
  if (!changed) return state
  return { selected: next, anchorId: state.anchorId }
}

export function removeSelection(
  state: SelectionState,
  ids: Iterable<number>,
): SelectionState {
  const next = new Set(state.selected)
  let changed = false
  let anchorRemoved = false
  for (const id of ids) {
    if (next.delete(id)) changed = true
    if (id === state.anchorId) anchorRemoved = true
  }
  const anchorId = anchorRemoved ? null : state.anchorId
  if (!changed && anchorId === state.anchorId) return state
  return { selected: next, anchorId }
}

export function pruneSelection(
  state: SelectionState,
  existingIds: ReadonlySet<number>,
): SelectionState {
  const next = new Set<number>()
  for (const id of state.selected) {
    if (existingIds.has(id)) next.add(id)
  }
  const anchorId =
    state.anchorId !== null && existingIds.has(state.anchorId) ? state.anchorId : null
  if (next.size === state.selected.size && anchorId === state.anchorId) return state
  return { selected: next, anchorId }
}

export function useRowSelection(): RowSelection {
  const [state, setState] = useState<SelectionState>(() => ({
    selected: new Set<number>(),
    anchorId: null,
  }))

  const click = useCallback(
    (id: number, visibleIds: readonly number[], mods?: SelectionClickMods) => {
      setState((current) => selectionClick(current, id, visibleIds, mods))
    },
    [],
  )

  const setVisible = useCallback((visibleIds: readonly number[], checked: boolean) => {
    setState((current) => setVisibleSelection(current, visibleIds, checked))
  }, [])

  const remove = useCallback((ids: Iterable<number>) => {
    setState((current) => removeSelection(current, ids))
  }, [])

  const prune = useCallback((existingIds: ReadonlySet<number>) => {
    setState((current) => pruneSelection(current, existingIds))
  }, [])

  const clear = useCallback(() => {
    setState((current) =>
      current.selected.size === 0 && current.anchorId === null
        ? current
        : { selected: new Set<number>(), anchorId: null },
    )
  }, [])

  const has = useCallback((id: number) => state.selected.has(id), [state.selected])

  const visibleSelected = useCallback(
    (visibleIds: readonly number[]) => visibleIds.filter((id) => state.selected.has(id)),
    [state.selected],
  )

  const hiddenCount = useCallback(
    (visibleIds: readonly number[]) => {
      const visible = new Set(visibleIds)
      let count = 0
      for (const id of state.selected) if (!visible.has(id)) count++
      return count
    },
    [state.selected],
  )

  return useMemo(
    () => ({
      selected: state.selected,
      anchorId: state.anchorId,
      click,
      visibleSelected,
      hiddenCount,
      setVisible,
      remove,
      prune,
      clear,
      has,
    }),
    [
      state.selected,
      state.anchorId,
      click,
      visibleSelected,
      hiddenCount,
      setVisible,
      remove,
      prune,
      clear,
      has,
    ],
  )
}
