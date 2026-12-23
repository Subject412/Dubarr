import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState, type ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { Disclosure } from '../components/ui'

function Harness({
  initialOpen = false,
  count,
  label = 'filters',
  header,
}: {
  initialOpen?: boolean
  count?: number
  label?: string
  header?: ReactNode
}) {
  const [open, setOpen] = useState(initialOpen)
  return (
    <Disclosure
      open={open}
      onOpenChange={setOpen}
      label={label}
      count={count}
      header={header}
      testIds={{ toggle: 'test-toggle', panel: 'test-panel', badge: 'test-badge' }}
    >
      <input aria-label="Title" />
      <button type="button">Apply</button>
    </Disclosure>
  )
}

describe('Disclosure (#550)', () => {
  it('starts collapsed with the panel mounted but hidden from roles', () => {
    render(<Harness header={<button type="button">Select all</button>} />)

    const panel = screen.getByTestId('test-panel')
    expect(panel).toBeInTheDocument()
    expect(panel).toHaveAttribute('hidden')
    expect(panel).not.toBeVisible()

    expect(screen.queryByRole('textbox', { name: 'Title' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Apply' })).not.toBeInTheDocument()
  })

  it('wires aria-expanded and aria-controls to the live panel id', () => {
    render(<Harness />)

    const toggle = screen.getByTestId('test-toggle')
    const panel = screen.getByTestId('test-panel')
    expect(toggle).toHaveAttribute('type', 'button')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toggle).toHaveAttribute('aria-controls', panel.id)
    expect(panel.id).not.toBe('')
    expect(document.getElementById(panel.id)).toBe(panel)

    expect(toggle.querySelector('svg')).toHaveAttribute('aria-hidden', 'true')
  })

  it('toggles on click and via Enter and Space, keeping aria-expanded in sync', async () => {
    const user = userEvent.setup()
    render(<Harness />)

    const toggle = screen.getByRole('button', { name: 'Show filters' })
    await user.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('button', { name: 'Apply' })).toBeInTheDocument()
    expect(screen.getByTestId('test-panel')).not.toHaveAttribute('hidden')

    toggle.focus()
    await user.keyboard('{Enter}')
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('button', { name: 'Apply' })).not.toBeInTheDocument()

    await user.keyboard(' ')
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('button', { name: 'Apply' })).toBeInTheDocument()
  })

  it('changes accessible name between Show and Hide and includes the count only while collapsed', async () => {
    const user = userEvent.setup()
    render(<Harness count={2} />)

    const toggle = screen.getByTestId('test-toggle')
    expect(toggle).toHaveAccessibleName('Show filters, 2 active')

    await user.click(toggle)
    expect(toggle).toHaveAccessibleName('Hide filters')

    await user.click(toggle)
    expect(toggle).toHaveAccessibleName('Show filters, 2 active')
  })

  it('omits the count from the name when it is zero', () => {
    render(<Harness count={0} />)

    expect(screen.getByTestId('test-toggle')).toHaveAccessibleName('Show filters')
  })

  it('shows the aria-hidden badge only when collapsed with a positive count', async () => {
    const user = userEvent.setup()
    const { rerender } = render(<Harness count={2} />)

    const badge = screen.getByTestId('test-badge')
    expect(badge).toHaveTextContent('2')
    expect(badge).toHaveAttribute('aria-hidden', 'true')

    await user.click(screen.getByTestId('test-toggle'))
    expect(screen.queryByTestId('test-badge')).not.toBeInTheDocument()

    await user.click(screen.getByTestId('test-toggle'))
    expect(screen.getByTestId('test-badge')).toBeInTheDocument()

    rerender(<Harness count={0} />)
    expect(screen.queryByTestId('test-badge')).not.toBeInTheDocument()
  })

  it('keeps the header slot visible while the panel is hidden', () => {
    render(<Harness header={<button type="button">Select all</button>} />)

    expect(screen.getByTestId('test-panel')).toHaveAttribute('hidden')
    expect(screen.getByRole('button', { name: 'Select all' })).toBeVisible()
  })

  it('uses the supplied noun in the accessible name', async () => {
    const user = userEvent.setup()
    render(<Harness label="mux source filters" count={1} />)

    const toggle = screen.getByTestId('test-toggle')
    expect(toggle).toHaveAccessibleName('Show mux source filters, 1 active')

    await user.click(toggle)
    expect(toggle).toHaveAccessibleName('Hide mux source filters')
  })
})
