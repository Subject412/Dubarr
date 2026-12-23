import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { describe, expect, it, vi } from 'vitest'
import { PageHeader } from '../components/ui'

function toolbarOf(container: HTMLElement): Element | undefined {
  return container.firstElementChild?.children[1] ?? undefined
}

function rectAt(top: number, left: number, width: number, height: number): DOMRect {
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

describe('PageHeader', () => {
  it('renders the title and description with no right cluster when nothing else is given', () => {
    const { container, rerender } = render(
      <PageHeader title="Library" description="Everything Dubarr owns." />,
    )

    expect(screen.getByRole('heading', { level: 1, name: 'Library' })).toBeInTheDocument()
    expect(screen.getByText('Everything Dubarr owns.')).toBeInTheDocument()
    // Two-child outer frame: breadcrumb nav + toolbar row.
    expect(container.firstElementChild?.children).toHaveLength(2)
    // Title block only inside the toolbar: no empty right-cluster wrapper.
    expect(toolbarOf(container)?.children).toHaveLength(1)

    // A conditionally hidden slot (`cond && <Control/>`) is absent, not a wrapper.
    rerender(<PageHeader title="Library" description="Everything Dubarr owns." mode={false} />)
    expect(container.firstElementChild?.children).toHaveLength(2)
    expect(toolbarOf(container)?.children).toHaveLength(1)
  })

  it('renders a description node, not only a string', () => {
    render(
      <PageHeader
        title="Library"
        description={
          <span data-testid="rich-description">
            Mirrored <strong>read-only</strong>
          </span>
        }
      />,
    )

    expect(screen.getByTestId('rich-description')).toBeInTheDocument()
  })

  it('renders a status pill next to the title, neutral by default', () => {
    const { container } = render(<PageHeader title="Mux Queue" status={{ label: '3 waiting' }} />)

    const badge = screen.getByText('3 waiting')
    expect(badge).toHaveAttribute('data-tone', 'neutral')
    // The pill sits beside the heading, not in the right cluster.
    const heading = screen.getByRole('heading', { level: 1 })
    expect(heading.parentElement?.contains(badge)).toBe(true)
    expect(toolbarOf(container)?.children).toHaveLength(1)
  })

  it('applies the requested status tone', () => {
    render(<PageHeader title="Mux Queue" status={{ label: '2 failed', tone: 'danger' }} />)

    expect(screen.getByText('2 failed')).toHaveAttribute('data-tone', 'danger')
  })

  it('renders mode, primaryAction and the menu in that order', () => {
    render(
      <PageHeader
        title="Mux Queue"
        mode={<span data-testid="mode">Auto-mux</span>}
        primaryAction={<button type="button">Refresh</button>}
        menu={{
          label: 'More actions',
          items: [{ id: 'export', label: 'Export', onSelect: vi.fn() }],
        }}
      />,
    )

    const mode = screen.getByTestId('mode')
    const primary = screen.getByRole('button', { name: 'Refresh' })
    const trigger = screen.getByRole('button', { name: 'More actions' })
    const cluster = mode.parentElement

    expect(cluster).toBe(primary.parentElement)
    expect(cluster).toBe(trigger.parentElement?.parentElement)
    expect(Array.from(cluster!.children)).toEqual([mode, primary, trigger.parentElement])
  })

  it('renders exactly one wrapper for a single optional slot', () => {
    const { container, rerender } = render(
      <PageHeader title="System" primaryAction={<button type="button">Recheck</button>} />,
    )
    const toolbar = toolbarOf(container)
    expect(toolbar?.children).toHaveLength(2)

    rerender(<PageHeader title="System" mode={<span data-testid="mode">Auto</span>} />)
    expect(screen.getByTestId('mode').parentElement).toBe(toolbarOf(container)?.children[1])
  })

  it('renders no menu trigger and no cluster for an empty menu', () => {
    const { container } = render(
      <PageHeader title="Logs" menu={{ label: 'More actions', items: [] }} />,
    )

    expect(screen.queryByRole('button', { name: 'More actions' })).not.toBeInTheDocument()
    expect(toolbarOf(container)?.children).toHaveLength(1)
  })

  it('renders a single-segment breadcrumb with the title when no breadcrumb props are given', () => {
    render(<PageHeader title="Settings" />)

    const nav = screen.getByRole('navigation', { name: 'Breadcrumb' })
    const current = nav.querySelector('[aria-current="page"]')
    expect(current).toHaveTextContent('Settings')
    expect(within(nav).queryByRole('link')).toBeNull()
  })

  it('renders section and parent segments with the h1 title as the active page', () => {
    render(
      <MemoryRouter>
        <PageHeader title="Library" section="Media" />
      </MemoryRouter>,
    )

    const nav = screen.getByRole('navigation', { name: 'Breadcrumb' })
    expect(nav).toHaveTextContent(/Media\s*·\s*Library/)
    expect(within(nav).getByText('Media').closest('a')).toBeNull()
    expect(nav.querySelector('[aria-current="page"]')).toHaveTextContent('Library')
  })

  it('renders a parent breadcrumb link and a distinct breadcrumb page label', () => {
    render(
      <MemoryRouter>
        <PageHeader
          title="Smerfy"
          section="Media"
          parent={{ label: 'Sonarr', to: '/library/sonarr' }}
          breadcrumbPage="Smerfy · S01E01"
        />
      </MemoryRouter>,
    )

    const nav = screen.getByRole('navigation', { name: 'Breadcrumb' })
    const parentLink = within(nav).getByRole('link', { name: 'Sonarr' })
    expect(parentLink).toHaveAttribute('href', '/library/sonarr')
    expect(nav.querySelector('[aria-current="page"]')).toHaveTextContent('Smerfy · S01E01')
    expect(screen.getByRole('heading', { level: 1, name: 'Smerfy' })).toBeInTheDocument()
  })

  it('portals its menu and flips it inside the content boundary', async () => {
    const user = userEvent.setup()
    vi.stubGlobal('innerWidth', 1600)
    vi.stubGlobal('innerHeight', 420)
    render(
      <div data-testid="menu-boundary" data-menu-boundary>
        <PageHeader
          title="Library"
          menu={{
            label: 'More vault actions',
            items: [{ id: 'organise', label: 'Organise vault', onSelect: vi.fn() }],
          }}
        />
      </div>,
    )
    const boundary = screen.getByTestId('menu-boundary')
    boundary.getBoundingClientRect = () => rectAt(0, 240, 1360, 420)
    const trigger = screen.getByRole('button', { name: 'More vault actions' })
    trigger.getBoundingClientRect = () => rectAt(100, 250, 32, 24)

    await user.click(trigger)
    const menu = screen.getByRole('menu', { name: 'More vault actions' })
    Object.defineProperty(menu, 'offsetWidth', { configurable: true, value: 224 })
    Object.defineProperty(menu, 'scrollHeight', { configurable: true, value: 120 })
    fireEvent.resize(window)

    expect(menu.parentElement).toBe(document.body)
    expect(menu.className).toContain('fixed')
    expect(menu.className).toContain('z-[55]')
    // Default end alignment would cross the column's left edge (248), so it
    // flips to start alignment at the trigger's left edge inside the column.
    expect(menu).toHaveStyle({ left: '250px' })
    expect(menu.style.right).toBe('')
  })

  it('drives the menu from the keyboard', async () => {
    const user = userEvent.setup()
    const onSelect = vi.fn()
    render(
      <PageHeader
        title="Logs"
        menu={{
          label: 'More actions',
          items: [{ id: 'download', label: 'Download log', onSelect }],
        }}
      />,
    )
    const trigger = screen.getByRole('button', { name: 'More actions' })

    trigger.focus()
    await user.keyboard('{Enter}')
    expect(screen.getByRole('menu', { name: 'More actions' })).toBeInTheDocument()
    expect(screen.getByRole('menuitem', { name: 'Download log' })).toHaveFocus()

    await user.keyboard('{Enter}')
    expect(onSelect).toHaveBeenCalledTimes(1)
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger).toHaveFocus()
  })
})
