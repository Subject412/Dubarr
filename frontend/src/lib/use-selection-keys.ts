import { useCallback, useMemo } from 'react'
import type { KeyboardEvent as ReactKeyboardEvent, MouseEvent as ReactMouseEvent } from 'react'
import type { RowSelection } from './use-row-selection'

/**
 * Keyboard wiring for a selection list container and its row checkboxes.
 *
 * Spread `containerProps` on the wrapper that holds the list (focusable or
 * containing the row checkboxes), and `checkboxProps(id)` on each row
 * checkbox. Space / Shift+Space act on the focused row; Ctrl/Cmd+A selects the
 * visible rows while focus is inside the list but not in a form control;
 * Escape clears the selection only while selection is non-empty, so an outer
 * Drawer still closes when there is nothing to clear. No arrow-key navigation.
 * Mouse clicks route modifiers through the same selection without calling
 * preventDefault: the checkbox is controlled by selection state, and React
 * restores the DOM checked property from that prop after the click.
 */
export type SelectionKeysOptions = {
  selection: RowSelection
  visibleIds: readonly number[]
}

export type SelectionContainerProps = {
  onKeyDown: (event: ReactKeyboardEvent<HTMLElement>) => void
}

export type SelectionCheckboxProps = {
  checked: boolean
  onChange: () => void
  onClick: (event: ReactMouseEvent<HTMLInputElement>) => void
  onKeyDown: (event: ReactKeyboardEvent<HTMLInputElement>) => void
}

export type SelectionKeys = {
  containerProps: SelectionContainerProps
  checkboxProps(id: number): SelectionCheckboxProps
}

const NON_TYPING_INPUT_TYPES = new Set([
  'checkbox',
  'radio',
  'button',
  'submit',
  'reset',
  'image',
])

function hasContentEditable(target: Element): boolean {
  const host = target.closest('[contenteditable]')
  if (!host) return false
  const value = host.getAttribute('contenteditable')
  return value !== null && value.toLowerCase() !== 'false'
}

/** True in a text-entry control; checkboxes/radios/buttons are not typing controls. */
function isTypingControl(target: EventTarget | null): boolean {
  if (!(target instanceof Element)) return false
  if (target.tagName === 'TEXTAREA' || target.tagName === 'SELECT') return true
  if (target.tagName === 'INPUT') {
    const type = (target as HTMLInputElement).type.toLowerCase()
    return !NON_TYPING_INPUT_TYPES.has(type)
  }
  return hasContentEditable(target)
}

export function useSelectionKeys({
  selection,
  visibleIds,
}: SelectionKeysOptions): SelectionKeys {
  const onContainerKeyDown = useCallback(
    (event: ReactKeyboardEvent<HTMLElement>) => {
      const target = event.target
      if (!(target instanceof Node) || !event.currentTarget.contains(target)) return

      const mod = event.ctrlKey || event.metaKey
      if (mod && event.key.toLowerCase() === 'a') {
        if (isTypingControl(target)) return
        event.preventDefault()
        selection.setVisible(visibleIds, true)
        return
      }

      if (event.key === 'Escape') {
        if (event.repeat) return
        if (isTypingControl(target)) return
        if (selection.selected.size > 0) {
          event.preventDefault()
          event.stopPropagation()
          selection.clear()
        }
      }
    },
    [selection, visibleIds],
  )

  const checkboxProps = useCallback(
    (id: number): SelectionCheckboxProps => ({
      checked: selection.has(id),
      onChange: () => {},
      onClick: (event: ReactMouseEvent<HTMLInputElement>) => {
        selection.click(id, visibleIds, {
          shiftKey: event.shiftKey,
          ctrlKey: event.ctrlKey,
          metaKey: event.metaKey,
        })
      },
      onKeyDown: (event: ReactKeyboardEvent<HTMLInputElement>) => {
        if (event.key !== ' ') return
        // Prevent the native Space-triggered click so it cannot toggle twice.
        event.preventDefault()
        if (event.repeat) return
        if (event.shiftKey) selection.click(id, visibleIds, { shiftKey: true })
        else selection.click(id, visibleIds)
      },
    }),
    [selection, visibleIds],
  )

  const containerProps = useMemo<SelectionContainerProps>(
    () => ({ onKeyDown: onContainerKeyDown }),
    [onContainerKeyDown],
  )

  return useMemo(
    () => ({ containerProps, checkboxProps }),
    [containerProps, checkboxProps],
  )
}
