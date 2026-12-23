import { createEvent, fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { useRowSelection } from '../lib/use-row-selection'
import { useSelectionKeys } from '../lib/use-selection-keys'

type HarnessProps = {
  visibleIds: readonly number[]
}

function Harness({ visibleIds }: HarnessProps) {
  const selection = useRowSelection()
  const keys = useSelectionKeys({ selection, visibleIds })
  return (
    <div>
      <input aria-label="Outside filter" />
      <div data-testid="list" tabIndex={0} {...keys.containerProps}>
        <input aria-label="Filter inside" />
        {visibleIds.map((id) => (
          <label key={id}>
            <input
              type="checkbox"
              aria-label={`Select row ${id}`}
              {...keys.checkboxProps(id)}
            />
            <span>Row {id}</span>
          </label>
        ))}
        <textarea aria-label="Notes inside" />
        <select aria-label="Mode inside" defaultValue="a">
          <option value="a">A</option>
        </select>
        <div data-testid="editable" contentEditable suppressContentEditableWarning>
          editable
        </div>
      </div>
      <button type="button">Outside button</button>
      <output data-testid="selected">
        {[...selection.selected].sort((a, b) => a - b).join(',')}
      </output>
      <output data-testid="anchor">{selection.anchorId ?? 'none'}</output>
      <output data-testid="visible-selected">
        {selection.visibleSelected(visibleIds).join(',')}
      </output>
      <output data-testid="hidden-count">{selection.hiddenCount(visibleIds)}</output>
    </div>
  )
}

const rowBox = (id: number) => screen.getByRole('checkbox', { name: `Select row ${id}` })
const selected = () => screen.getByTestId('selected').textContent
const anchor = () => screen.getByTestId('anchor').textContent
const visibleSelected = () => screen.getByTestId('visible-selected').textContent
const hiddenCount = () => screen.getByTestId('hidden-count').textContent

const pressKey = (
  target: Element,
  init: {
    key: string
    ctrlKey?: boolean
    metaKey?: boolean
    shiftKey?: boolean
    repeat?: boolean
  },
) => {
  const event = createEvent.keyDown(target, init)
  fireEvent(target, event)
  return event
}

describe('useSelectionKeys', () => {
  it('Space on a focused row checkbox toggles that row and sets the anchor', async () => {
    const user = userEvent.setup()
    render(<Harness visibleIds={[1, 2, 3]} />)
    const row2 = rowBox(2)
    row2.focus()

    await user.keyboard(' ')
    expect(row2).toBeChecked()
    expect(selected()).toBe('2')
    expect(anchor()).toBe('2')

    await user.keyboard(' ')
    expect(row2).not.toBeChecked()
    expect(selected()).toBe('')
    expect(anchor()).toBe('2')
  })

  it('Shift+Space extends the inclusive range from the anchor without moving it', () => {
    render(<Harness visibleIds={[1, 2, 3, 4]} />)
    pressKey(rowBox(1), { key: ' ' })
    expect(selected()).toBe('1')

    const extend = pressKey(rowBox(4), { key: ' ', shiftKey: true })
    expect(extend.defaultPrevented).toBe(true)
    expect(selected()).toBe('1,2,3,4')
    expect(anchor()).toBe('1')

    // Shift+Space on a selected row applies its new state (deselect) to the range.
    pressKey(rowBox(2), { key: ' ', shiftKey: true })
    expect(selected()).toBe('3,4')
    expect(anchor()).toBe('1')
  })

  it('routes row checkbox click modifiers to the shared selection and keeps the controlled checkbox in sync', () => {
    render(<Harness visibleIds={[1, 2, 3, 4]} />)

    fireEvent.click(rowBox(1))
    expect(selected()).toBe('1')
    expect(anchor()).toBe('1')
    expect(rowBox(1)).toBeChecked()

    fireEvent.click(rowBox(3), { ctrlKey: true })
    expect(selected()).toBe('1,3')
    expect(anchor()).toBe('3')
    expect(rowBox(1)).toBeChecked()
    expect(rowBox(3)).toBeChecked()

    fireEvent.click(rowBox(2), { shiftKey: true })
    expect(selected()).toBe('1,2,3')
    expect(anchor()).toBe('3')
    expect(rowBox(2)).toBeChecked()

    fireEvent.click(rowBox(1), { metaKey: true })
    expect(selected()).toBe('2,3')
    expect(anchor()).toBe('1')
    expect(rowBox(1)).not.toBeChecked()
    expect(rowBox(2)).toBeChecked()
    expect(rowBox(3)).toBeChecked()
  })

  it('Ctrl+A selects only visible rows when focus is in the list container', () => {
    const { rerender } = render(<Harness visibleIds={[1, 2, 3, 4]} />)
    fireEvent.click(rowBox(4))
    expect(selected()).toBe('4')

    // Row 4 is now hidden by the filter.
    rerender(<Harness visibleIds={[1, 2, 3]} />)
    const list = screen.getByTestId('list')
    list.focus()
    const event = pressKey(list, { key: 'a', ctrlKey: true })

    expect(event.defaultPrevented).toBe(true)
    expect(selected()).toBe('1,2,3,4')
    expect(visibleSelected()).toBe('1,2,3')
    expect(hiddenCount()).toBe('1')
  })

  it('Cmd+A selects visible rows and keeps hidden selections', () => {
    const { rerender } = render(<Harness visibleIds={[1, 2, 3, 4]} />)
    fireEvent.click(rowBox(4))
    rerender(<Harness visibleIds={[1, 2, 3]} />)
    const list = screen.getByTestId('list')
    list.focus()

    const event = pressKey(list, { key: 'A', metaKey: true })
    expect(event.defaultPrevented).toBe(true)
    expect(selected()).toBe('1,2,3,4')
    expect(hiddenCount()).toBe('1')
  })

  it('Ctrl+A works while a row checkbox has focus', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    const box = rowBox(2)
    box.focus()
    const event = pressKey(box, { key: 'a', ctrlKey: true })
    expect(event.defaultPrevented).toBe(true)
    expect(selected()).toBe('1,2,3')
  })

  it('ignores Ctrl/Cmd+A while typing in inputs, textareas, selects or contenteditable', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    const targets: HTMLElement[] = [
      screen.getByLabelText('Filter inside'),
      screen.getByLabelText('Notes inside'),
      screen.getByLabelText('Mode inside'),
      screen.getByTestId('editable'),
    ]
    for (const target of targets) {
      target.focus()
      const event = pressKey(target, { key: 'a', ctrlKey: true })
      expect(event.defaultPrevented).toBe(false)
      expect(selected()).toBe('')
      const metaEvent = pressKey(target, { key: 'a', metaKey: true })
      expect(metaEvent.defaultPrevented).toBe(false)
      expect(selected()).toBe('')
    }
  })

  it('ignores Ctrl/Cmd+A outside the list container', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    const outside = screen.getByText('Outside button')
    outside.focus()
    const event = pressKey(outside, { key: 'a', ctrlKey: true })
    expect(event.defaultPrevented).toBe(false)
    expect(selected()).toBe('')
  })

  it('Escape clears selection inside the list and blocks the drawer close while non-empty', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    fireEvent.click(rowBox(2))
    expect(selected()).toBe('2')

    const documentListener = vi.fn()
    document.addEventListener('keydown', documentListener)
    try {
      // A focused row checkbox is not a typing control.
      const event = pressKey(rowBox(2), { key: 'Escape' })
      expect(event.defaultPrevented).toBe(true)
      expect(selected()).toBe('')
      expect(anchor()).toBe('none')
      expect(documentListener).not.toHaveBeenCalled()
    } finally {
      document.removeEventListener('keydown', documentListener)
    }
  })

  it('Escape with an empty selection lets the event bubble so a drawer can close', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    const list = screen.getByTestId('list')
    list.focus()
    const documentListener = vi.fn()
    document.addEventListener('keydown', documentListener)
    try {
      const event = pressKey(list, { key: 'Escape' })
      expect(event.defaultPrevented).toBe(false)
      expect(documentListener).toHaveBeenCalledTimes(1)
    } finally {
      document.removeEventListener('keydown', documentListener)
    }
  })

  it('ignores Escape while typing even when a selection exists', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    fireEvent.click(rowBox(1))
    expect(selected()).toBe('1')
    const filter = screen.getByLabelText('Filter inside')
    filter.focus()
    const event = pressKey(filter, { key: 'Escape' })
    expect(event.defaultPrevented).toBe(false)
    expect(selected()).toBe('1')
  })

  it('does not add arrow-key row navigation', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    fireEvent.click(rowBox(1))
    const box = rowBox(1)
    box.focus()
    const down = pressKey(box, { key: 'ArrowDown' })
    const up = pressKey(box, { key: 'ArrowUp' })
    expect(down.defaultPrevented).toBe(false)
    expect(up.defaultPrevented).toBe(false)
    expect(selected()).toBe('1')
    expect(anchor()).toBe('1')
  })

  it('ignores repeated Space keydown so holding Space toggles once', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    const row2 = rowBox(2)
    row2.focus()

    const first = pressKey(row2, { key: ' ' })
    expect(first.defaultPrevented).toBe(true)
    expect(row2).toBeChecked()
    expect(selected()).toBe('2')

    const repeat = pressKey(row2, { key: ' ', repeat: true })
    expect(repeat.defaultPrevented).toBe(true)
    expect(row2).toBeChecked()
    expect(selected()).toBe('2')
  })

  it('ignores repeated Shift+Space keydown so holding it does not flip the range', () => {
    render(<Harness visibleIds={[1, 2, 3, 4]} />)
    pressKey(rowBox(1), { key: ' ' })
    expect(selected()).toBe('1')

    const extend = pressKey(rowBox(4), { key: ' ', shiftKey: true })
    expect(extend.defaultPrevented).toBe(true)
    expect(selected()).toBe('1,2,3,4')

    const repeat = pressKey(rowBox(4), { key: ' ', shiftKey: true, repeat: true })
    expect(repeat.defaultPrevented).toBe(true)
    expect(selected()).toBe('1,2,3,4')
    expect(anchor()).toBe('1')
  })

  it('ignores repeated Escape keydown while a non-repeat Escape still clears', () => {
    render(<Harness visibleIds={[1, 2, 3]} />)
    fireEvent.click(rowBox(2))
    expect(selected()).toBe('2')
    const box = rowBox(2)
    box.focus()

    const repeat = pressKey(box, { key: 'Escape', repeat: true })
    expect(repeat.defaultPrevented).toBe(false)
    expect(selected()).toBe('2')
    expect(anchor()).toBe('2')

    const clear = pressKey(box, { key: 'Escape' })
    expect(clear.defaultPrevented).toBe(true)
    expect(selected()).toBe('')
    expect(anchor()).toBe('none')
  })
})
