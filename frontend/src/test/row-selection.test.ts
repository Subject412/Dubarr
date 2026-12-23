import { act, renderHook } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import {
  pruneSelection,
  rangeIds,
  removeSelection,
  selectionClick,
  setVisibleSelection,
  useRowSelection,
  type SelectionState,
} from '../lib/use-row-selection'

const sorted = (ids: ReadonlySet<number>) => [...ids].sort((a, b) => a - b)

const state = (ids: number[], anchorId: number | null = null): SelectionState => ({
  selected: new Set(ids),
  anchorId,
})

describe('rangeIds', () => {
  it('returns the inclusive visible-order range regardless of click direction', () => {
    expect(rangeIds([10, 20, 30, 40, 50], 20, 40)).toEqual([20, 30, 40])
    expect(rangeIds([10, 20, 30, 40, 50], 40, 20)).toEqual([20, 30, 40])
    // Range follows visible order, not numeric id order.
    expect(rangeIds([10, 30, 20, 40], 30, 20)).toEqual([30, 20])
    expect(rangeIds([10, 20], 99, 20)).toBeNull()
    expect(rangeIds([10, 20], 20, 99)).toBeNull()
  })
})

describe('selectionClick', () => {
  it('plain click toggles one row and leaves every other row alone', () => {
    const added = selectionClick(state([2, 4], 4), 3, [1, 2, 3, 4])
    expect(sorted(added.selected)).toEqual([2, 3, 4])
    expect(added.anchorId).toBe(3)

    const removed = selectionClick(state([2, 4], 2), 2, [1, 2, 3, 4])
    expect(sorted(removed.selected)).toEqual([4])
    expect(removed.anchorId).toBe(2)
  })

  it('Ctrl and Cmd click match plain click and keep other rows selected', () => {
    const ctrlAdded = selectionClick(state([1], 1), 3, [1, 2, 3], { ctrlKey: true })
    expect(sorted(ctrlAdded.selected)).toEqual([1, 3])
    expect(ctrlAdded.anchorId).toBe(3)

    const ctrlRemoved = selectionClick(state([1, 3], 3), 3, [1, 2, 3], { ctrlKey: true })
    expect(sorted(ctrlRemoved.selected)).toEqual([1])
    expect(ctrlRemoved.anchorId).toBe(3)

    const metaRemoved = selectionClick(state([1, 3], 1), 3, [1, 2, 3], { metaKey: true })
    expect(sorted(metaRemoved.selected)).toEqual([1])
    expect(metaRemoved.anchorId).toBe(3)
  })

  it('Shift click applies the clicked row new state across the inclusive range without moving the anchor', () => {
    // Clicked row is unselected, so the range is added; already-selected rows outside stay.
    const added = selectionClick(state([2, 5], 2), 4, [1, 2, 3, 4, 5], { shiftKey: true })
    expect(sorted(added.selected)).toEqual([2, 3, 4, 5])
    expect(added.anchorId).toBe(2)

    // Reverse direction follows visible order.
    const reverse = selectionClick(state([1, 4], 4), 2, [1, 2, 3, 4, 5], { shiftKey: true })
    expect(sorted(reverse.selected)).toEqual([1, 2, 3, 4])
    expect(reverse.anchorId).toBe(4)

    // Clicked row is selected, so the range is removed; rows outside stay.
    const removed = selectionClick(state([1, 2, 3, 4], 4), 2, [1, 2, 3, 4, 5], { shiftKey: true })
    expect(sorted(removed.selected)).toEqual([1])
    expect(removed.anchorId).toBe(4)
  })

  it('Shift range follows the current visible order under sort or filter', () => {
    const next = selectionClick(state([4], 4), 2, [1, 4, 2, 7], { shiftKey: true })
    expect(sorted(next.selected)).toEqual([2, 4])
    expect(next.anchorId).toBe(4)
  })

  it('Shift click falls back to a plain toggle and a new anchor for a null, invisible, or unselected anchor', () => {
    const nullAnchor = selectionClick(state([1], null), 3, [1, 2, 3], { shiftKey: true })
    expect(sorted(nullAnchor.selected)).toEqual([1, 3])
    expect(nullAnchor.anchorId).toBe(3)

    // Anchor row is no longer visible (filtered out): do not range-select the 4.
    const invisibleAnchor = selectionClick(state([1, 2], 2), 3, [1, 4, 3], {
      shiftKey: true,
    })
    expect(sorted(invisibleAnchor.selected)).toEqual([1, 2, 3])
    expect(invisibleAnchor.anchorId).toBe(3)

    // Anchor row is visible but unselected (a previous plain click deselected it).
    const unselectedAnchor = selectionClick(state([1], 2), 3, [1, 2, 3], { shiftKey: true })
    expect(sorted(unselectedAnchor.selected)).toEqual([1, 3])
    expect(unselectedAnchor.anchorId).toBe(3)

    // Fallback still toggles a selected clicked row off.
    const fallbackOff = selectionClick(state([1, 2], null), 2, [1, 2, 3], { shiftKey: true })
    expect(sorted(fallbackOff.selected)).toEqual([1])
    expect(fallbackOff.anchorId).toBe(2)

    // Clicked row itself missing from the visible list also falls back.
    const invisibleClicked = selectionClick(state([1], 1), 9, [1, 2, 3], { shiftKey: true })
    expect(sorted(invisibleClicked.selected)).toEqual([1, 9])
    expect(invisibleClicked.anchorId).toBe(9)
  })
})

describe('pure selection transitions', () => {
  it('setVisibleSelection unions or removes only visible ids and leaves the anchor alone', () => {
    const checked = setVisibleSelection(state([9], 9), [1, 2, 3], true)
    expect(sorted(checked.selected)).toEqual([1, 2, 3, 9])
    expect(checked.anchorId).toBe(9)

    const unchecked = setVisibleSelection(state([1, 2, 3, 9], 9), [2, 3], false)
    expect(sorted(unchecked.selected)).toEqual([1, 9])
    expect(unchecked.anchorId).toBe(9)
  })

  it('removeSelection removes only acted-on ids and clears an anchor that was removed', () => {
    const next = removeSelection(state([1, 2, 3], 2), [2, 4])
    expect(sorted(next.selected)).toEqual([1, 3])
    expect(next.anchorId).toBeNull()

    const kept = removeSelection(state([1, 2], 1), [9])
    expect(sorted(kept.selected)).toEqual([1, 2])
    expect(kept.anchorId).toBe(1)
  })

  it('pruneSelection drops ids gone from the listing and clears an anchor that vanished', () => {
    const keptAnchor = pruneSelection(state([1, 2, 3], 3), new Set([1, 3]))
    expect(sorted(keptAnchor.selected)).toEqual([1, 3])
    expect(keptAnchor.anchorId).toBe(3)

    const goneAnchor = pruneSelection(state([1, 2, 3], 2), new Set([1, 3]))
    expect(sorted(goneAnchor.selected)).toEqual([1, 3])
    expect(goneAnchor.anchorId).toBeNull()
  })
})

describe('useRowSelection', () => {
  it('starts empty and supports click, setVisible, clear and has', () => {
    const { result } = renderHook(() => useRowSelection())
    expect(result.current.selected.size).toBe(0)
    expect(result.current.anchorId).toBeNull()

    act(() => result.current.click(1, [1, 2, 3]))
    expect(result.current.has(1)).toBe(true)
    expect(sorted(result.current.selected)).toEqual([1])

    act(() => result.current.setVisible([1, 2, 3], true))
    expect(sorted(result.current.selected)).toEqual([1, 2, 3])

    act(() => result.current.setVisible([2], false))
    expect(sorted(result.current.selected)).toEqual([1, 3])

    act(() => result.current.clear())
    expect(result.current.selected.size).toBe(0)
    expect(result.current.anchorId).toBeNull()
    expect(result.current.has(1)).toBe(false)
  })

  it('chains plain, ctrl, shift and filter-fallback clicks with the anchor rules', () => {
    const { result } = renderHook(() => useRowSelection())

    act(() => result.current.click(2, [1, 2, 3, 4]))
    expect(sorted(result.current.selected)).toEqual([2])
    expect(result.current.anchorId).toBe(2)

    act(() => result.current.click(4, [1, 2, 3, 4], { ctrlKey: true }))
    expect(sorted(result.current.selected)).toEqual([2, 4])
    expect(result.current.anchorId).toBe(4)

    act(() => result.current.click(1, [1, 2, 3, 4], { shiftKey: true }))
    expect(sorted(result.current.selected)).toEqual([1, 2, 3, 4])
    expect(result.current.anchorId).toBe(4)

    // Plain click deselects the anchor row and keeps it as the anchor.
    act(() => result.current.click(4, [1, 2, 3, 4]))
    expect(sorted(result.current.selected)).toEqual([1, 2, 3])
    expect(result.current.anchorId).toBe(4)

    // The anchor is still visible but unselected, so Shift+click falls back and re-anchors.
    act(() => result.current.click(2, [1, 2, 3, 4], { shiftKey: true }))
    expect(sorted(result.current.selected)).toEqual([1, 3])
    expect(result.current.anchorId).toBe(2)

    // Filter hides the anchor row 2: Shift+click falls back again and re-anchors.
    act(() => result.current.click(4, [1, 3, 4], { shiftKey: true }))
    expect(sorted(result.current.selected)).toEqual([1, 3, 4])
    expect(result.current.anchorId).toBe(4)
  })

  it('counts visible selected rows in visible order and reports hidden selected rows', () => {
    const { result } = renderHook(() => useRowSelection())
    act(() => result.current.setVisible([1, 2, 3, 4, 5], true))

    expect(result.current.visibleSelected([5, 1, 2])).toEqual([5, 1, 2])
    expect(result.current.hiddenCount([5, 1, 2])).toBe(2)

    act(() => result.current.setVisible([1, 2], false))
    expect(sorted(result.current.selected)).toEqual([3, 4, 5])
    expect(result.current.visibleSelected([1, 2, 3])).toEqual([3])
    expect(result.current.hiddenCount([1, 2, 3])).toBe(2)

    act(() => result.current.setVisible([6, 7], true))
    expect(sorted(result.current.selected)).toEqual([3, 4, 5, 6, 7])

    act(() => result.current.remove([3, 7]))
    expect(sorted(result.current.selected)).toEqual([4, 5, 6])

    act(() => result.current.prune(new Set([4, 6])))
    expect(sorted(result.current.selected)).toEqual([4, 6])
    expect(result.current.anchorId).toBeNull()
  })

  it('keeps hidden selected rows through header select-all and only clears acted-on remove ids', () => {
    const { result } = renderHook(() => useRowSelection())
    act(() => result.current.click(7, [1, 2, 3, 7]))
    act(() => result.current.click(1, [1, 2, 3], { ctrlKey: true }))
    expect(sorted(result.current.selected)).toEqual([1, 7])

    // Header select-all checked affects only visible rows; hidden 7 stays.
    act(() => result.current.setVisible([1, 2, 3], true))
    expect(sorted(result.current.selected)).toEqual([1, 2, 3, 7])
    expect(result.current.hiddenCount([1, 2, 3])).toBe(1)

    // Header select-all unchecked removes only visible rows; hidden 7 stays.
    act(() => result.current.setVisible([1, 2, 3], false))
    expect(sorted(result.current.selected)).toEqual([7])

    // An action on visible rows clears those rows only; hidden stays.
    act(() => result.current.setVisible([1, 2, 3], true))
    act(() => result.current.remove([1, 2]))
    expect(sorted(result.current.selected)).toEqual([3, 7])
    expect(result.current.visibleSelected([1, 2, 3])).toEqual([3])
    expect(result.current.hiddenCount([1, 2, 3])).toBe(1)
  })
})
