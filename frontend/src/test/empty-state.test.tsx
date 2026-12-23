import { render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { EmptyState } from '../components/ui'

describe('EmptyState', () => {
  it('renders a full-width teal-outline box with title, hint, action and test id', () => {
    render(
      <EmptyState
        testId="vault-empty"
        title="Vault is empty"
        hint="Import a title to get started."
        action={<button type="button">Open Library Import</button>}
        className="mt-4"
      />,
    )

    const root = screen.getByTestId('vault-empty')
    expect(root).toHaveClass('rounded-lg')
    expect(root).toHaveClass('border')
    expect(root).toHaveClass('border-accent-500/50')
    expect(root).toHaveClass('bg-ink-900/40')
    expect(root).toHaveClass('px-6')
    expect(root).toHaveClass('py-10')
    expect(root).toHaveClass('text-center')
    expect(root).toHaveClass('mt-4')

    expect(within(root).getByText('Vault is empty').tagName).toBe('P')
    expect(within(root).getByText('Import a title to get started.').tagName).toBe('P')
    const button = within(root).getByRole('button', { name: 'Open Library Import' })
    expect(button.parentElement).toHaveClass('mt-4')
    expect(button.parentElement).toHaveClass('flex')
    expect(button.parentElement).toHaveClass('justify-center')
  })

  it('omits hint and action wrappers when those slots are absent', () => {
    render(<EmptyState testId="bare-empty" title="Nothing here" />)

    const root = screen.getByTestId('bare-empty')
    expect(root.children).toHaveLength(1)
    expect(within(root).getByText('Nothing here').tagName).toBe('P')
  })

  it('renders ReactNode title and hint content inside the box', () => {
    render(
      <EmptyState
        testId="rich-empty"
        title={<span data-testid="rich-title">No matches</span>}
        hint={<span data-testid="rich-hint">Try a different search.</span>}
      />,
    )

    const root = screen.getByTestId('rich-empty')
    expect(within(root).getByTestId('rich-title')).toBeInTheDocument()
    expect(within(root).getByTestId('rich-hint')).toBeInTheDocument()
  })
})
