import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useEffect } from 'react'
import { useLocation, useNavigationType } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  SETTINGS_HIGHLIGHT_CLASS,
  SETTINGS_HIGHLIGHT_MS,
  SETTINGS_SEARCH_ENTRIES,
  settingsFieldTargetId,
  settingsSearchTargetId,
} from '../lib/settings-search'
import { settingsSectionId } from '../lib/settings-sections'
import { SettingsPage } from '../pages/Settings'
import { isMethod, jsonResponse, renderWithProviders } from './helpers'

const SETTINGS = {
  'storage.paths': {
    watch_dir: '/watch',
    vault_dir: '/vault',
    work_dir: '/work',
  },
  'languages.policy': {
    source_languages: ['pl', 'en', 'org'],
    target_languages: ['pl', 'org'],
    reference_languages: ['en', 'org'],
    original_language_from_arr: true,
  },
  'target.tag_filter': {
    required_filename_tags: ['[ArcA310]'],
    tag_match_mode: 'ANY',
    tag_case_sensitive: false,
    excluded_filename_tags: [],
    enforce_tag_filter: true,
  },
  'sync.defaults': {
    max_offset_sec: 180,
    checkpoint_positions_pct: [10, 25],
    checkpoint_window_sec: 150,
    preview_positions_pct: [10],
  },
  'security.options': {
    allow_force_tag_override: false,
  },
  'mux.options': { output_mode: 'replace' },
  'watch.options': { scan_interval_sec: 10, stability_check_interval_sec: 4 },
  'arr.radarr.options': { poll_interval_sec: 300, hide_unmonitored_movies: true },
  'arr.sonarr.options': { poll_interval_sec: 300, hide_unmonitored_episodes: true },
}

function mockFetch() {
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url.includes('/api/auth/me')) {
      return jsonResponse({ id: 1, username: 'admin', is_admin: true })
    }
    if (url.endsWith('/api/settings/arr') && isMethod(init, 'GET')) {
      return jsonResponse({ instances: [] })
    }
    if (url.includes('/api/settings') && !url.includes('/api/settings/arr') && isMethod(init, 'GET')) {
      return jsonResponse({ settings: SETTINGS, restart_required: [] })
    }
    if (url.includes('/api/settings') && isMethod(init, 'PUT')) {
      return jsonResponse({ settings: SETTINGS, restart_required: [] })
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const navigationTypes: string[] = []

function NavigationTypeProbe() {
  const navigationType = useNavigationType()
  useEffect(() => {
    if (navigationTypes[navigationTypes.length - 1] !== navigationType) {
      navigationTypes.push(navigationType)
    }
  }, [navigationType])
  return null
}

function LocationProbe() {
  const location = useLocation()
  return (
    <div data-testid="settings-location" hidden>
      {location.pathname + location.search}
    </div>
  )
}

function renderSettings(route = '/settings') {
  return renderWithProviders(
    <>
      <NavigationTypeProbe />
      <SettingsPage />
      <LocationProbe />
    </>,
    { route },
  )
}

function searchBox(): HTMLElement {
  return screen.getByRole('combobox', { name: 'Search settings' })
}

function suggestionOptions(): HTMLElement[] {
  return within(screen.getByRole('listbox')).getAllByRole('option')
}

function locationText(): string {
  return screen.getByTestId('settings-location').textContent ?? ''
}

describe('settings search UI', () => {
  beforeEach(() => {
    navigationTypes.length = 0
    Element.prototype.scrollIntoView = vi.fn()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('renders a search box after the page header and resolves every entry', async () => {
    mockFetch()
    renderSettings()
    await screen.findByRole('heading', { name: 'Storage paths' })

    const input = searchBox()
    expect(input).toHaveAttribute('aria-autocomplete', 'list')
    expect(input).toHaveAttribute('aria-expanded', 'false')
    expect(input).toHaveAttribute('aria-controls')

    for (const entry of SETTINGS_SEARCH_ENTRIES) {
      const targetId = settingsSearchTargetId(entry)
      const fallbackId = settingsSectionId(entry.section)
      const node = document.getElementById(targetId) ?? document.getElementById(fallbackId)
      expect(node, `${entry.id} -> ${targetId} or ${fallbackId}`).not.toBeNull()
    }

    const settingIds = Array.from(document.querySelectorAll('[id^="setting-"]')).map(
      (node) => node.id,
    )
    expect(new Set(settingIds).size).toBe(settingIds.length)
  })

  it('suggests labeled fields and sections with section/group context', async () => {
    const user = userEvent.setup()
    mockFetch()
    renderSettings()
    await screen.findByRole('heading', { name: 'Storage paths' })

    const input = searchBox()
    await user.type(input, 'base url')
    expect(input).toHaveAttribute('aria-expanded', 'true')

    const baseOptions = suggestionOptions()
    expect(baseOptions).toHaveLength(2)
    expect(baseOptions[0]).toHaveTextContent('Base URL')
    expect(baseOptions[0]).toHaveTextContent('Radarr')
    expect(baseOptions[1]).toHaveTextContent('Base URL')
    expect(baseOptions[1]).toHaveTextContent('Sonarr')

    await user.clear(input)
    await user.type(input, 'polling')
    const hideOption = within(screen.getByRole('listbox')).getByRole('option', {
      name: /Hide unmonitored movies/,
    })
    expect(hideOption).toHaveTextContent('Radarr · Polling & visibility')

    await user.clear(input)
    await user.type(input, 'opus')
    expect(
      within(screen.getByRole('listbox')).getByRole('option', {
        name: /Compress reference-only tracks/,
      }),
    ).toBeInTheDocument()

    await user.clear(input)
    await user.type(input, 'Storage paths')
    const sectionOption = suggestionOptions().find(
      (option) => within(option).queryByText('Storage paths') !== null,
    )
    expect(sectionOption).toBeDefined()
    expect(sectionOption).toHaveTextContent('Storage paths · Storage & paths')
  })

  it('closes on an empty query and reports no results without selectable options', async () => {
    const user = userEvent.setup()
    mockFetch()
    renderSettings()
    await screen.findByRole('heading', { name: 'Storage paths' })

    const input = searchBox()
    await user.type(input, 'zzzzzz')
    expect(within(screen.getByRole('listbox')).queryAllByRole('option')).toHaveLength(0)
    expect(screen.getByRole('status')).toHaveTextContent('No matching settings')

    await user.clear(input)
    expect(input).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('navigates with the keyboard, replaces history, scrolls and times out the highlight', async () => {
    const user = userEvent.setup()
    mockFetch()
    renderSettings()
    await screen.findByRole('heading', { name: 'Storage paths' })

    const input = searchBox()
    await user.type(input, 'base url')
    const options = suggestionOptions()
    expect(options).toHaveLength(2)
    expect(input).toHaveAttribute('aria-activedescendant', options[0].id)

    await user.keyboard('{ArrowDown}')
    expect(options[1]).toHaveAttribute('aria-selected', 'true')
    expect(input).toHaveAttribute('aria-activedescendant', options[1].id)
    await user.keyboard('{ArrowUp}')
    expect(options[0]).toHaveAttribute('aria-selected', 'true')
    await user.keyboard('{End}')
    expect(options[1]).toHaveAttribute('aria-selected', 'true')
    await user.keyboard('{Home}')
    expect(options[0]).toHaveAttribute('aria-selected', 'true')

    expect(navigationTypes).toEqual(['POP'])
    vi.useFakeTimers()
    try {
      fireEvent.keyDown(input, { key: 'Enter' })

      expect(locationText()).toBe('/settings?section=arr.radarr&setting=arr.radarr.base_url')
      expect(navigationTypes).toEqual(['POP', 'REPLACE'])
      expect(screen.queryByRole('listbox')).toBeNull()
      expect(input).toHaveValue('')

      const target = document.getElementById('setting-arr-radarr-base-url')
      expect(target).not.toBeNull()
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
      const scroll = Element.prototype.scrollIntoView as ReturnType<typeof vi.fn>
      expect(scroll.mock.instances).toContain(target)
      expect(scroll).toHaveBeenCalledWith({ block: 'center', behavior: 'smooth' })

      act(() => {
        vi.advanceTimersByTime(2000)
      })
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
      act(() => {
        vi.advanceTimersByTime(SETTINGS_HIGHLIGHT_MS - 2000)
      })
      expect(target).not.toHaveClass(SETTINGS_HIGHLIGHT_CLASS)

      // Re-selecting the same entry still scrolls and glows it again.
      scroll.mockClear()
      fireEvent.change(input, { target: { value: 'base url' } })
      fireEvent.keyDown(input, { key: 'Enter' })
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
      expect(scroll).toHaveBeenCalledWith({ block: 'center', behavior: 'smooth' })
      act(() => {
        vi.advanceTimersByTime(3000)
      })
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)

      // Rapid re-selection clears the prior timer rather than expiring early.
      scroll.mockClear()
      fireEvent.change(input, { target: { value: 'base url' } })
      fireEvent.keyDown(input, { key: 'Enter' })
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
      act(() => {
        vi.advanceTimersByTime(2000)
      })
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
      act(() => {
        vi.advanceTimersByTime(SETTINGS_HIGHLIGHT_MS - 2000)
      })
      expect(target).not.toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    } finally {
      vi.useRealTimers()
    }
  })

  it('highlights a section card when a section suggestion is chosen', async () => {
    const user = userEvent.setup()
    mockFetch()
    renderSettings()
    await screen.findByRole('heading', { name: 'Storage paths' })

    const input = searchBox()
    await user.type(input, 'Mux options')
    const option = suggestionOptions().find((candidate) =>
      within(candidate).queryByText('Mux options'),
    )
    expect(option).toBeDefined()
    await user.click(option as HTMLElement)

    await waitFor(() => {
      expect(locationText()).toBe('/settings?section=mux.options')
    })
    const card = document.getElementById(settingsSectionId('mux.options'))
    expect(card).not.toBeNull()
    expect(card).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({
      block: 'start',
      behavior: 'smooth',
    })
  })

  it('closes the list on Escape, Tab and an outside pointerdown', async () => {
    const user = userEvent.setup()
    mockFetch()
    renderSettings()
    await screen.findByRole('heading', { name: 'Storage paths' })

    const input = searchBox()
    await user.type(input, 'base url')
    expect(screen.getByRole('listbox')).toBeInTheDocument()
    await user.keyboard('{Escape}')
    expect(screen.queryByRole('listbox')).toBeNull()
    expect(input).toHaveAttribute('aria-expanded', 'false')

    await user.click(input)
    expect(screen.getByRole('listbox')).toBeInTheDocument()
    await user.tab()
    expect(screen.queryByRole('listbox')).toBeNull()

    await user.click(input)
    expect(screen.getByRole('listbox')).toBeInTheDocument()
    fireEvent.pointerDown(document.body)
    expect(screen.queryByRole('listbox')).toBeNull()
  })

  it('deep-links a field through a legacy section alias and highlights it on load', async () => {
    mockFetch()
    renderSettings('/settings?section=storage&setting=storage.paths.watch_dir')
    await screen.findByRole('heading', { name: 'Storage paths' })

    const target = document.getElementById(settingsFieldTargetId('storage.paths.watch_dir'))
    expect(target).not.toBeNull()
    await waitFor(() => {
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    })
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({
      block: 'center',
      behavior: 'smooth',
    })
    expect(locationText()).toBe('/settings?section=storage&setting=storage.paths.watch_dir')
  })

  it('ignores unknown or mismatched setting deep links', async () => {
    mockFetch()
    renderSettings('/settings?section=storage.paths&setting=arr.radarr.base_url')
    await screen.findByRole('heading', { name: 'Storage paths' })

    const card = document.getElementById(settingsSectionId('storage.paths'))
    await waitFor(() => {
      expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({
        block: 'start',
      })
    })
    expect(card).not.toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    expect(document.getElementById('setting-arr-radarr-base-url')).not.toHaveClass(
      SETTINGS_HIGHLIGHT_CLASS,
    )
  })

  it('ignores an unknown setting deep link', async () => {
    mockFetch()
    renderSettings('/settings?section=storage.paths&setting=no.such.setting')
    await screen.findByRole('heading', { name: 'Storage paths' })

    await waitFor(() => {
      expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({ block: 'start' })
    })
    expect(document.querySelectorAll(`.${SETTINGS_HIGHLIGHT_CLASS}`)).toHaveLength(0)
    expect(locationText()).toBe('/settings?section=storage.paths&setting=no.such.setting')
  })

  it('falls back to the section card when a conditional field is absent', async () => {
    mockFetch()
    renderSettings('/settings?section=mux.options&setting=storage.paths.output_dir')
    await screen.findByRole('heading', { name: 'Mux options' })

    expect(document.getElementById('setting-storage-paths-output-dir')).toBeNull()
    const card = document.getElementById(settingsSectionId('mux.options'))
    await waitFor(() => {
      expect(card).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    })
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({
      block: 'start',
      behavior: 'smooth',
    })
  })

  it('targets the always-rendered piecewise block for its knob entries', async () => {
    mockFetch()
    renderSettings('/settings?section=sync.strategy&setting=sync.strategy.piecewise.step_sec')
    await screen.findByRole('heading', { name: 'Matching techniques' })

    const target = document.getElementById(settingsFieldTargetId('sync.strategy.piecewise'))
    expect(target).not.toBeNull()
    await waitFor(() => {
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    })
  })

  it('keeps a dirty draft intact when choosing a suggestion', async () => {
    const user = userEvent.setup()
    mockFetch()
    renderSettings()
    await screen.findByRole('heading', { name: 'Storage paths' })

    const watch = screen.getByLabelText('Watch folder')
    await user.clear(watch)
    await user.type(watch, '/draft/watch')

    const input = searchBox()
    await user.type(input, 'output mode')
    await user.click(within(screen.getByRole('listbox')).getByRole('option', { name: /Output mode/ }))

    await waitFor(() => {
      expect(locationText()).toBe('/settings?section=mux.options&setting=mux.options.output_mode')
    })
    const watchAfter = await screen.findByLabelText('Watch folder')
    expect(watchAfter).toBe(watch)
    expect(watchAfter).toHaveValue('/draft/watch')
  })

  it('suggests General appearance settings without repeating the qualifier and highlights targets', async () => {
    const user = userEvent.setup()
    mockFetch()
    renderSettings()
    await screen.findByRole('heading', { name: 'Storage paths' })

    const input = searchBox()
    await user.type(input, 'theme')
    const themeOption = within(screen.getByRole('listbox')).getByRole('option', {
      name: /Theme/,
    })
    expect(themeOption).toHaveTextContent('General')
    expect(themeOption).not.toHaveTextContent('General · General')

    await user.clear(input)
    await user.type(input, 'reset appearance')
    const resetOption = within(screen.getByRole('listbox')).getByRole('option', {
      name: /Reset appearance/,
    })
    expect(resetOption).toHaveTextContent('General')
    await user.click(resetOption)

    await waitFor(() => {
      expect(locationText()).toBe('/settings?section=general&setting=general.reset')
    })
    const resetTarget = document.getElementById('setting-general-reset')
    expect(resetTarget).not.toBeNull()
    expect(resetTarget).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({
      block: 'center',
      behavior: 'smooth',
    })

    await user.clear(input)
    await user.type(input, 'General')
    const generalSectionOption = suggestionOptions().find(
      (option) => within(option).queryAllByText('General').length > 0,
    )
    expect(generalSectionOption).toBeDefined()
    expect(generalSectionOption).toHaveTextContent('General')
    expect(generalSectionOption).not.toHaveTextContent('General · General')
    await user.click(generalSectionOption as HTMLElement)

    await waitFor(() => {
      expect(locationText()).toBe('/settings?section=general')
    })
    const generalCard = document.getElementById(settingsSectionId('general'))
    expect(generalCard).not.toBeNull()
    expect(generalCard).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
  })

  it('uses instant scrolling and still highlights with reduced motion', async () => {
    vi.stubGlobal(
      'matchMedia',
      vi.fn().mockReturnValue({ matches: true, addEventListener: vi.fn(), removeEventListener: vi.fn() }),
    )
    mockFetch()
    renderSettings('/settings?section=storage.paths&setting=storage.paths.vault_dir')
    await screen.findByRole('heading', { name: 'Storage paths' })

    const target = document.getElementById('setting-storage-paths-vault-dir')
    await waitFor(() => {
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    })
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({
      block: 'center',
      behavior: 'auto',
    })

    // The static glow (animation: none) is kept by the same JS timer: still
    // present past 2 s and cleared at SETTINGS_HIGHLIGHT_MS.
    const input = searchBox()
    const scroll = Element.prototype.scrollIntoView as ReturnType<typeof vi.fn>
    scroll.mockClear()
    vi.useFakeTimers()
    try {
      fireEvent.change(input, { target: { value: 'audio vault' } })
      fireEvent.keyDown(input, { key: 'Enter' })
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
      expect(scroll).toHaveBeenCalledWith({ block: 'center', behavior: 'auto' })
      act(() => {
        vi.advanceTimersByTime(2000)
      })
      expect(target).toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
      act(() => {
        vi.advanceTimersByTime(SETTINGS_HIGHLIGHT_MS - 2000)
      })
      expect(target).not.toHaveClass(SETTINGS_HIGHLIGHT_CLASS)
    } finally {
      vi.useRealTimers()
    }
  })
})
