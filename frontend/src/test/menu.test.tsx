import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { Menu, type MenuItem } from '../components/Menu'

function makeItems(onSelect = vi.fn()): MenuItem[] {
  return [
    { id: 'rename', label: 'Rename', onSelect: () => onSelect('rename') },
    { id: 'remove', label: 'Remove', destructive: true, onSelect: () => onSelect('remove') },
  ]
}

function openWithClick(user: ReturnType<typeof userEvent.setup>, label = 'More actions') {
  const trigger = screen.getByRole('button', { name: label })
  return user.click(trigger).then(() => trigger)
}

function rectAt(top: number, left = 40, width = 32, height = 24): DOMRect {
  return {
    top,
    bottom: top + height,
    left,
    right: left + width,
    width,
    height,
    x: left,
    y: top,
    toJSON: () => ({}),
  } as DOMRect
}

function sizeMenu(menu: HTMLElement, width: number, height: number) {
  Object.defineProperty(menu, 'offsetWidth', { configurable: true, value: width })
  Object.defineProperty(menu, 'scrollHeight', { configurable: true, value: height })
}

/** Render the shell's content-column marker at `[left, right]` (0 wide = unmeasured). */
function boundaryAt(left: number, right: number, top = 0, bottom = 420): HTMLElement {
  const view = render(<div data-testid="menu-boundary" data-menu-boundary />)
  const boundary = view.getByTestId('menu-boundary')
  boundary.getBoundingClientRect = () => rectAt(top, left, right - left, bottom - top)
  return boundary
}

/** Shadow the (unimplemented in jsdom) natural height for every element. */
function stubScrollHeight(height: number): () => void {
  Object.defineProperty(HTMLElement.prototype, 'scrollHeight', {
    configurable: true,
    get: () => height,
  })
  return () => {
    Reflect.deleteProperty(HTMLElement.prototype, 'scrollHeight')
  }
}

/** Count focus() calls on menu items, so scroll churn is observable. */
function spyMenuFocus(): { calls: () => number; restore: () => void } {
  const original = HTMLElement.prototype.focus
  let calls = 0
  HTMLElement.prototype.focus = function (this: HTMLElement) {
    if (this.closest('[role="menu"]')) calls += 1
    original.call(this)
  }
  return {
    calls: () => calls,
    restore: () => {
      HTMLElement.prototype.focus = original
    },
  }
}

describe('Menu', () => {
  it('renders nothing at all when it has no items', () => {
    render(<Menu label="More actions" items={[]} />)

    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })

  it('wires the trigger ARIA and opens on click with the first item focused', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} />)

    const trigger = screen.getByRole('button', { name: 'More actions' })
    expect(trigger).toHaveAttribute('aria-haspopup', 'menu')
    expect(trigger).toHaveAttribute('aria-expanded', 'false')

    await user.click(trigger)

    const menu = screen.getByRole('menu', { name: 'More actions' })
    expect(trigger).toHaveAttribute('aria-expanded', 'true')
    expect(menu).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveAttribute('tabindex', '0')
    expect(screen.getByRole('menuitem', { name: 'Remove' })).toHaveAttribute('tabindex', '-1')
  })

  it('gives destructive items the danger color and normal items the neutral color', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} />)
    await openWithClick(user)

    const rename = screen.getByRole('menuitem', { name: 'Rename' })
    const remove = screen.getByRole('menuitem', { name: 'Remove' })
    expect(rename).toHaveClass('text-zinc-300')
    expect(rename).not.toHaveClass('text-danger')
    expect(remove).toHaveClass('text-danger')
    expect(remove).not.toHaveClass('text-zinc-300')
    expect(remove).toHaveClass('hover:opacity-80')
  })

  it('opens on Enter and on Space, focusing the first item', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} />)
    const trigger = screen.getByRole('button', { name: 'More actions' })

    trigger.focus()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()

    await user.keyboard(' ')
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()
  })

  it('opens on ArrowDown at the first item and on ArrowUp at the last', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} />)
    const trigger = screen.getByRole('button', { name: 'More actions' })

    trigger.focus()
    await user.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()

    await user.keyboard('{Escape}')
    await user.keyboard('{ArrowUp}')
    expect(screen.getByRole('menuitem', { name: 'Remove' })).toHaveFocus()
  })

  it('moves with ArrowDown/ArrowUp, wrapping at both ends', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} />)
    await openWithClick(user)

    await user.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Remove' })).toHaveFocus()

    await user.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()

    await user.keyboard('{ArrowUp}')
    expect(screen.getByRole('menuitem', { name: 'Remove' })).toHaveFocus()

    await user.keyboard('{ArrowUp}')
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()
  })

  it('moves to the first and last item with Home and End', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} />)
    await openWithClick(user)

    await user.keyboard('{End}')
    expect(screen.getByRole('menuitem', { name: 'Remove' })).toHaveFocus()

    await user.keyboard('{Home}')
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()
  })

  it('closes on Escape, returns focus to the trigger and does not bubble', async () => {
    const user = userEvent.setup()
    const parentKeyDown = vi.fn()
    render(
      <div onKeyDown={parentKeyDown}>
        <Menu label="More actions" items={makeItems()} />
      </div>,
    )
    const trigger = await openWithClick(user)

    await user.keyboard('{Escape}')

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
    expect(parentKeyDown).not.toHaveBeenCalled()
  })

  it('closes on Tab without swallowing the browser focus move', async () => {
    const user = userEvent.setup()
    render(
      <>
        <Menu label="More actions" items={makeItems()} />
        <button type="button">after</button>
      </>,
    )
    await openWithClick(user)

    await user.tab()

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'after' })).toHaveFocus()
  })

  it('closes when the open trigger is clicked again', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} />)
    const trigger = await openWithClick(user)
    expect(screen.getByRole('menu', { name: 'More actions' })).toBeInTheDocument()

    await user.click(trigger)

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
  })

  it('closes and detaches when the item list empties while open', async () => {
    const user = userEvent.setup()
    const { rerender } = render(<Menu label="More actions" items={makeItems()} portal />)
    await openWithClick(user)
    expect(screen.getByRole('menu')).toBeInTheDocument()

    rerender(<Menu label="More actions" items={[]} portal />)

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'More actions' })).not.toBeInTheDocument()

    // A later non-empty list starts closed instead of remounting at the old anchor.
    rerender(<Menu label="More actions" items={makeItems()} portal />)
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'More actions' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )
  })

  it('closes on an outside pointerdown without focusing the trigger', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} />)
    const trigger = await openWithClick(user)

    fireEvent.pointerDown(document.body)

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger).not.toHaveFocus()
  })

  it('leaves focus on a sentinel after an outside pointerdown', async () => {
    const user = userEvent.setup()
    render(
      <>
        <Menu label="More actions" items={makeItems()} />
        <input aria-label="sentinel" />
      </>,
    )
    const trigger = await openWithClick(user)
    const sentinel = screen.getByLabelText('sentinel')

    // pointerdown closes; the browser's default focus move then lands on the hit element.
    fireEvent.pointerDown(sentinel)
    sentinel.focus()

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(sentinel).toHaveFocus()
    expect(trigger).not.toHaveFocus()
  })

  it('skips disabled items when moving and when activating', async () => {
    const user = userEvent.setup()
    const onSelect = vi.fn()
    const items: MenuItem[] = [
      { id: 'a', label: 'Alpha', onSelect: () => onSelect('a') },
      { id: 'b', label: 'Beta', disabled: true, onSelect: () => onSelect('b') },
      { id: 'c', label: 'Gamma', onSelect: () => onSelect('c') },
    ]
    render(<Menu label="More actions" items={items} />)
    const trigger = screen.getByRole('button', { name: 'More actions' })

    trigger.focus()
    await user.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Alpha' })).toHaveFocus()

    await user.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Gamma' })).toHaveFocus()

    screen.getByRole('menuitem', { name: 'Beta' }).click()
    expect(onSelect).not.toHaveBeenCalled()
    expect(screen.getByRole('menu')).toBeInTheDocument()
  })

  it('focuses the trigger before calling onSelect, then closes', async () => {
    const user = userEvent.setup()
    const trigger = { current: null as HTMLElement | null }
    const onSelect = vi.fn(() => {
      expect(document.activeElement).toBe(trigger.current)
    })
    render(
      <Menu
        label="More actions"
        items={[
          {
            id: 'remove',
            label: 'Remove',
            destructive: true,
            onSelect,
          },
        ]}
      />,
    )
    const button = screen.getByRole('button', { name: 'More actions' })
    trigger.current = button

    await user.click(button)
    await user.click(screen.getByRole('menuitem', { name: 'Remove' }))

    expect(onSelect).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(document.activeElement).toBe(button)
  })

  it('activates an item with Enter and with Space', async () => {
    const user = userEvent.setup()
    const onSelect = vi.fn()
    render(<Menu label="More actions" items={makeItems(onSelect)} />)

    await openWithClick(user)
    await user.keyboard('{Enter}')
    expect(onSelect).toHaveBeenLastCalledWith('rename')

    await openWithClick(user)
    await user.keyboard('{ArrowDown}{Enter}')
    expect(onSelect).toHaveBeenLastCalledWith('remove')

    await openWithClick(user)
    await user.keyboard(' ')
    expect(onSelect).toHaveBeenLastCalledWith('rename')
  })

  it('renders an optional leading icon and a hover title', async () => {
    const user = userEvent.setup()
    render(
      <Menu
        label="More actions"
        items={[
          {
            id: 'edit',
            label: 'Edit',
            icon: <span data-testid="edit-icon">i</span>,
            title: 'Edit this item',
            onSelect: vi.fn(),
          },
        ]}
      />,
    )
    await openWithClick(user)

    const item = screen.getByRole('menuitem', { name: 'Edit' })
    expect(item).toHaveAttribute('title', 'Edit this item')
    expect(screen.getByTestId('edit-icon')).toBeInTheDocument()
  })

  it('portals its popover to the document body by default', async () => {
    const user = userEvent.setup()
    const { container } = render(<Menu label="More actions" items={makeItems()} />)

    await openWithClick(user)

    const menu = screen.getByRole('menu', { name: 'More actions' })
    expect(container.contains(menu)).toBe(false)
    expect(menu.parentElement).toBe(document.body)
    expect(menu).toHaveStyle({ position: 'fixed' })
    expect(menu.className).toContain('fixed')
    expect(menu.className).toContain('z-[55]')
  })

  it('keeps the inline popover available through an explicit portal={false}', async () => {
    const user = userEvent.setup()
    const { container } = render(<Menu label="More actions" items={makeItems()} portal={false} />)

    await openWithClick(user)

    const menu = screen.getByRole('menu', { name: 'More actions' })
    expect(container.contains(menu)).toBe(true)
    expect(menu).toHaveClass('absolute')
    expect(menu.style.position).toBe('')
  })

  it('can render into a portal outside the surrounding scroll container', async () => {
    const user = userEvent.setup()
    const { container } = render(
      <div data-testid="scroller" style={{ overflow: 'hidden' }}>
        <Menu label="More actions" items={makeItems()} portal />
      </div>,
    )

    await openWithClick(user)

    const menu = screen.getByRole('menu', { name: 'More actions' })
    expect(container.contains(menu)).toBe(false)
    expect(menu.parentElement).toBe(document.body)
    expect(menu).toHaveStyle({ position: 'fixed' })

    // Keyboard behaviour is unchanged by the portal.
    await user.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Remove' })).toHaveFocus()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })

  it('continues from the trigger when Tab closes a portalled menu', async () => {
    const user = userEvent.setup()
    render(
      <>
        <Menu label="More actions" items={makeItems()} portal />
        <button type="button">after</button>
      </>,
    )
    const trigger = await openWithClick(user)
    expect(screen.getByRole('menuitem', { name: 'Rename' })).toHaveFocus()

    await user.tab()

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'after' })).toHaveFocus()
    expect(trigger).not.toHaveFocus()
  })

  it('closes a portalled menu on an outside pointerdown but not inside it', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} portal />)
    await openWithClick(user)

    const menu = screen.getByRole('menu', { name: 'More actions' })
    fireEvent.pointerDown(menu)
    expect(screen.getByRole('menu')).toBeInTheDocument()

    fireEvent.pointerDown(document.body)
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })

  it('re-anchors a portalled menu on scroll', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} portal />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(100, 700)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)
    await user.keyboard('{ArrowDown}')
    const active = screen.getByRole('menuitem', { name: 'Remove' })
    expect(active).toHaveFocus()
    const focusSpy = spyMenuFocus()

    try {
      fireEvent.scroll(window)
      // bottom = 124, gap 4; right = 1024 - 732.
      expect(menu).toHaveStyle({ top: '128px', right: '292px' })
      expect(active).toHaveFocus()

      trigger.getBoundingClientRect = () => rectAt(40, 700)
      fireEvent.scroll(window)
      expect(menu).toHaveStyle({ top: '68px' })
      expect(active).toHaveFocus()
    } finally {
      focusSpy.restore()
    }

    // Re-measuring must not re-run the focus effect (which could scroll the item).
    expect(focusSpy.calls()).toBe(0)
  })

  it('flips a portalled menu above the trigger near the viewport bottom', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} portal />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(680)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)

    fireEvent.resize(window)

    // Only 52px below, 668px above: flip, bottom = 768 - 680 + 4.
    expect(menu).toHaveStyle({ bottom: '92px' })
    expect(menu.style.top).toBe('')
  })

  it('caps a portalled menu to the space it has', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} portal />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(400)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 700)

    fireEvent.resize(window)

    // 332px below, 388px above; neither fits, so flip and cap at 388.
    expect(menu).toHaveStyle({ bottom: '372px', maxHeight: '388px' })
  })

  it('flips a start-aligned portalled menu to end alignment near the right edge', async () => {
    const user = userEvent.setup()
    render(<Menu label="More actions" items={makeItems()} portal align="start" />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(100, 900)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)

    fireEvent.resize(window)

    // Start at 900 would overflow the 1024 viewport; end is at 932 - 224 = 708,
    // emitted as right = 1024 - 708 - 224 = 92.
    expect(menu).toHaveStyle({ right: '92px' })
    expect(menu.style.left).toBe('')
  })

  it('flips an end-aligned menu to start alignment at the content boundary (#464)', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('innerWidth', 1600)
    vi.stubGlobal('innerHeight', 420)
    boundaryAt(240, 1600)
    render(<Menu label="More actions" items={makeItems()} portal />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(100, 250)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)
    fireEvent.resize(window)

    // End preferred left = 282 - 224 = 58 crosses the boundary at 248, so the
    // menu flips to start alignment at the trigger's left edge, inside the column.
    expect(menu).toHaveStyle({ left: '250px' })
    expect(menu.style.right).toBe('')
  })

  it('clamps an end-aligned menu inside the viewport when neither side fits', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('innerWidth', 320)
    vi.stubGlobal('innerHeight', 768)
    render(<Menu label="More actions" items={makeItems()} portal />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(100, 100)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)
    fireEvent.resize(window)

    // Neither end (negative left) nor start (324 > 312) fits: clamp to left 8,
    // emitted as right = 320 - 8 - 224 = 88. The menu is not wider than the safe area.
    expect(menu).toHaveStyle({ right: '88px' })
    expect(menu.style.left).toBe('')
    expect(menu.style.maxWidth).toBe('')
  })

  it('caps width and clamps an oversized menu in a narrow boundary without oscillating', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('innerWidth', 1024)
    vi.stubGlobal('innerHeight', 768)
    boundaryAt(240, 400)
    render(<Menu label="More actions" items={makeItems()} portal align="start" />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(100, 300)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)
    fireEvent.resize(window)

    // Safe width is 400 - 8 - (240 + 8) = 144; the 224px menu caps to it and clamps
    // to the boundary's left safe edge (248).
    expect(menu).toHaveStyle({ maxWidth: '144px', left: '248px' })
    expect(menu.style.right).toBe('')

    fireEvent.scroll(window)
    fireEvent.resize(window)
    expect(menu).toHaveStyle({ maxWidth: '144px', left: '248px' })
    expect(menu.style.right).toBe('')
  })

  it('flips above using the content boundary top and bottom when measured', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('innerWidth', 1600)
    vi.stubGlobal('innerHeight', 768)
    boundaryAt(240, 1600, 48, 420)
    render(<Menu label="More actions" items={makeItems()} portal />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(300, 250, 32, 24)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 200)
    fireEvent.resize(window)

    // Boundary bottom 420 leaves 84px below; boundary top 48 leaves 240px above.
    expect(menu).toHaveStyle({ bottom: '472px' })
    expect(menu.style.top).toBe('')
    expect(menu.style.maxHeight).toBe('')
  })

  it('clamps a start-aligned menu to the content boundary (#464)', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('innerWidth', 1600)
    vi.stubGlobal('innerHeight', 420)
    boundaryAt(240, 1600)
    render(<Menu label="More actions" items={makeItems()} portal align="start" />)
    const trigger = screen.getByRole('button', { name: 'More actions' })
    trigger.getBoundingClientRect = () => rectAt(100, 200)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)
    fireEvent.resize(window)

    // The trigger sits under the column edge; the popover resolves to 240 + 8.
    expect(menu).toHaveStyle({ left: '248px' })
  })

  it('falls back to the viewport for a zero-width boundary (#464)', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('innerWidth', 1600)
    vi.stubGlobal('innerHeight', 420)
    boundaryAt(0, 0)
    const first = render(<Menu label="More actions" items={makeItems()} portal />)
    const endTrigger = screen.getByRole('button', { name: 'More actions' })
    endTrigger.getBoundingClientRect = () => rectAt(100, 250)

    await user.click(endTrigger)
    let menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)
    fireEvent.resize(window)

    // No boundary: the viewport clamp, exactly as before the change.
    expect(menu).toHaveStyle({ right: '1318px' })

    first.unmount()
    render(<Menu label="More actions" items={makeItems()} portal align="start" />)
    const startTrigger = screen.getByRole('button', { name: 'More actions' })
    startTrigger.getBoundingClientRect = () => rectAt(100, 100)
    await user.click(startTrigger)
    menu = screen.getByRole('menu', { name: 'More actions' })
    sizeMenu(menu, 224, 120)
    fireEvent.resize(window)

    expect(menu).toHaveStyle({ left: '100px' })
  })

  it('portals to the root, above the nav layer (#464)', async () => {
    const user = userEvent.setup()
    render(
      <>
        <aside aria-label="nav layer" className="z-30" />
        <Menu label="More actions" items={makeItems()} portal />
      </>,
    )
    await openWithClick(user)

    const menu = screen.getByRole('menu', { name: 'More actions' })
    expect(menu.parentElement).toBe(document.body)
    expect(menu.className).toContain('fixed')
    expect(menu.className).toContain('z-[55]')
    expect(screen.getByRole('complementary', { name: 'nav layer' }).className).toContain('z-30')
  })

  it('still closes with Escape when every item is disabled', async () => {
    const user = userEvent.setup()
    render(
      <Menu
        label="More actions"
        items={[
          { id: 'a', label: 'Alpha', disabled: true, onSelect: vi.fn() },
          { id: 'b', label: 'Beta', disabled: true, onSelect: vi.fn() },
        ]}
      />,
    )
    const trigger = screen.getByRole('button', { name: 'More actions' })

    await user.click(trigger)
    expect(screen.getByRole('menu', { name: 'More actions' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Alpha' })).toBeDisabled()

    await user.keyboard('{Escape}')

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
  })

  it('closes on Tab when every item is disabled', async () => {
    const user = userEvent.setup()
    render(
      <>
        <Menu
          label="More actions"
          items={[{ id: 'a', label: 'Alpha', disabled: true, onSelect: vi.fn() }]}
        />
        <button type="button">after</button>
      </>,
    )
    const trigger = screen.getByRole('button', { name: 'More actions' })

    await user.click(trigger)
    expect(screen.getByRole('menu', { name: 'More actions' })).toBeInTheDocument()

    await user.tab()

    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'after' })).toHaveFocus()
    expect(trigger).not.toHaveFocus()
  })

  it('flips and caps immediately from the size measured on mount', async () => {
    const user = userEvent.setup()
    const restore = stubScrollHeight(400)
    try {
      render(<Menu label="More actions" items={makeItems()} portal />)
      const trigger = screen.getByRole('button', { name: 'More actions' })
      // 132px below, 588px above: flip with no scroll or resize.
      trigger.getBoundingClientRect = () => rectAt(600)

      await user.click(trigger)

      const menu = screen.getByRole('menu', { name: 'More actions' })
      expect(menu).toHaveStyle({ bottom: '172px' })
      expect(menu.style.top).toBe('')
      expect(menu.style.maxHeight).toBe('')
    } finally {
      restore()
    }
  })

  it('positions before focusing when ArrowUp opens a tall menu at the bottom edge', async () => {
    const user = userEvent.setup()
    const restore = stubScrollHeight(400)
    const originalFocus = HTMLElement.prototype.focus
    const geometryAtFocus: string[] = []
    HTMLElement.prototype.focus = function (this: HTMLElement) {
      const menu = this.closest('[role="menu"]')
      if (menu instanceof HTMLElement) {
        geometryAtFocus.push(`${menu.style.top}/${menu.style.bottom}/${menu.style.maxHeight}`)
      }
      originalFocus.call(this)
    }
    try {
      render(<Menu label="More actions" items={makeItems()} portal />)
      const trigger = screen.getByRole('button', { name: 'More actions' })
      trigger.getBoundingClientRect = () => rectAt(600)
      trigger.focus()

      await user.keyboard('{ArrowUp}')

      // The last item is focused only once the popover is already above the
      // trigger: 132px below, 588px above, natural 400px.
      expect(geometryAtFocus).toHaveLength(1)
      expect(geometryAtFocus[0]).toBe('/172px/')
      expect(screen.getByRole('menuitem', { name: 'Remove' })).toHaveFocus()
      expect(screen.getByRole('menu', { name: 'More actions' })).toHaveStyle({ bottom: '172px' })
    } finally {
      HTMLElement.prototype.focus = originalFocus
      restore()
    }
  })

  it('keeps the cap tracking the available space while the page scrolls', async () => {
    const user = userEvent.setup()
    const restore = stubScrollHeight(600)
    const focusSpy = spyMenuFocus()
    try {
      render(<Menu label="More actions" items={makeItems()} portal />)
      const trigger = screen.getByRole('button', { name: 'More actions' })
      trigger.getBoundingClientRect = () => rectAt(300)

      await user.click(trigger)
      const menu = screen.getByRole('menu', { name: 'More actions' })
      // 432px below, 288px above, natural 600px: stay below and cap at 432.
      expect(menu).toHaveStyle({ top: '328px', maxHeight: '432px' })
      await user.keyboard('{ArrowDown}')
      const active = screen.getByRole('menuitem', { name: 'Remove' })
      expect(active).toHaveFocus()
      const focusCalls = focusSpy.calls()

      trigger.getBoundingClientRect = () => rectAt(200)
      fireEvent.scroll(window)
      // 532px below: the cap tracks the space instead of dropping to the
      // clamped height and oscillating.
      expect(menu).toHaveStyle({ top: '228px', maxHeight: '532px' })
      expect(active).toHaveFocus()

      // The capped popover scrolling itself must not re-anchor it.
      trigger.getBoundingClientRect = () => rectAt(100)
      fireEvent.scroll(menu)
      expect(menu).toHaveStyle({ top: '228px', maxHeight: '532px' })
      expect(active).toHaveFocus()

      fireEvent.scroll(window)
      // 632px below now fits the natural 600px: the cap goes away once.
      expect(menu).toHaveStyle({ top: '128px' })
      expect(menu.style.maxHeight).toBe('')
      expect(active).toHaveFocus()

      // Re-measuring must not re-run the focus effect (which could scroll the item).
      expect(focusSpy.calls()).toBe(focusCalls)
    } finally {
      focusSpy.restore()
      restore()
    }
  })
})
