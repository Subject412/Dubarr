import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ThemeSelector } from '../components/ThemeSelector'
import { ThemeProvider } from '../lib/ThemeProvider'
import {
  THEME_FAMILY_STORAGE_KEY,
  THEME_STORAGE_KEY,
} from '../lib/theme'
import { renderWithProviders } from './helpers'

function renderSelector(onNavigate?: () => void) {
  return renderWithProviders(
    <ThemeProvider>
      <ThemeSelector onNavigate={onNavigate} />
    </ThemeProvider>,
  )
}

beforeEach(() => {
  localStorage.clear()
  for (const attribute of ['data-theme', 'data-theme-family', 'data-backdrop', 'data-motion']) {
    document.documentElement.removeAttribute(attribute)
  }
  document.documentElement.style.colorScheme = ''
})

describe('ThemeSelector', () => {
  it('shows labelled Theme and Color mode selects with their hints, defaults and link', () => {
    renderSelector()

    const family = screen.getByLabelText('Theme')
    expect(family).toHaveValue('hifi')
    expect(within(family).getByRole('option', { name: 'Hi-Fi' })).toBeInTheDocument()
    expect(within(family).getByRole('option', { name: 'Nocturne' })).toBeInTheDocument()
    expect(within(family).getByRole('option', { name: 'The Ledger' })).toBeInTheDocument()
    expect(screen.getByText('Each theme has light and dark variants.')).toBeInTheDocument()

    const mode = screen.getByLabelText('Color mode')
    expect(mode).toHaveValue('light')
    expect(within(mode).getByRole('option', { name: 'Light' })).toBeInTheDocument()
    expect(within(mode).getByRole('option', { name: 'Dark' })).toBeInTheDocument()
    expect(within(mode).getByRole('option', { name: 'System' })).toBeInTheDocument()
    expect(
      screen.getByText('System will use your OS Theme to set Light or Dark mode.'),
    ).toBeInTheDocument()

    const link = screen.getByRole('link', { name: 'Appearance settings' })
    expect(link).toHaveAttribute('href', '/settings?section=general')
    expect(screen.queryByText(/current theme/i)).not.toBeInTheDocument()
  })

  it('applies family and color mode live and persists both', async () => {
    const user = userEvent.setup()
    renderSelector()

    await user.selectOptions(screen.getByLabelText('Theme'), 'ledger')
    expect(localStorage.getItem(THEME_FAMILY_STORAGE_KEY)).toBe('ledger')
    expect(document.documentElement.dataset.themeFamily).toBe('ledger')
    expect(screen.getByLabelText('Theme')).toHaveValue('ledger')

    await user.selectOptions(screen.getByLabelText('Color mode'), 'dark')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('dark')
    expect(document.documentElement.dataset.theme).toBe('dark')
    expect(document.documentElement.style.colorScheme).toBe('dark')
    expect(document.querySelector('meta[name="theme-color"]')).toHaveAttribute('content', '#171513')

    await user.selectOptions(screen.getByLabelText('Color mode'), 'system')
    expect(screen.getByLabelText('Color mode')).toHaveValue('system')
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe('system')
  })

  it('closes the surface that owns it through onNavigate when the link is clicked', async () => {
    const user = userEvent.setup()
    const onNavigate = vi.fn()
    renderSelector(onNavigate)

    await user.click(screen.getByRole('link', { name: 'Appearance settings' }))
    expect(onNavigate).toHaveBeenCalledTimes(1)
  })
})