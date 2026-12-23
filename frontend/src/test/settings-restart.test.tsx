import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SettingsEnvelope } from '../lib/api'
import { RESTART_REQUEST_TIMEOUT_MS } from '../lib/restart-flow'
import { SettingsPage } from '../pages/Settings'
import { waitForRestart } from '../lib/restart-poll'
import {
  newlyPendingRestart,
  restartRequiredLabels,
} from '../lib/settings-restart'
import { healthResponse, isMethod, jsonResponse, renderWithProviders } from './helpers'

type PollOptions = {
  health: () => Promise<{ status: 'ok' | 'degraded' }>
  refreshSettings: () => Promise<{ restart_required?: string[] }>
}

const restartPoll = vi.hoisted(() => ({
  override: null as
    | null
    | ((options: PollOptions) => Promise<'restarted' | 'timeout'>),
}))

vi.mock('../lib/restart-poll', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../lib/restart-poll')>()
  return {
    ...actual,
    waitForRestart: (options: Parameters<typeof actual.waitForRestart>[0]) =>
      restartPoll.override
        ? restartPoll.override(options)
        : actual.waitForRestart(options),
  }
})

function baseSettings(): Record<string, unknown> {
  return {
    'storage.paths': { watch_dir: '/watch', vault_dir: '/vault', work_dir: '/work' },
    'watch.options': {
      scan_interval_sec: 10,
      stability_check_interval_sec: 4,
      process_mode: 'manual',
    },
    'target.tag_filter': {
      required_filename_tags: [],
      tag_match_mode: 'ANY',
      tag_case_sensitive: false,
      excluded_filename_tags: [],
      enforce_tag_filter: true,
    },
  }
}

type MockBackend = {
  settings: Record<string, unknown>
  pending: string[]
  restartCalls: number
  healthCalls: number
  settingsGetCalls: number
}

type MockBackendOptions = {
  settings?: () => Record<string, unknown>
  pending?: string[]
  onSave?: (
    next: Record<string, unknown>,
    before: Record<string, unknown>,
  ) => string[]
  onRestart?: (backend: MockBackend) => Response | Promise<Response>
  onHealth?: (backend: MockBackend) => Response | Promise<Response>
  onSettingsGet?: (
    backend: MockBackend,
  ) => Response | Promise<Response> | void
}

function mockBackend(options: MockBackendOptions = {}): MockBackend {
  const backend: MockBackend = {
    settings: options.settings ? options.settings() : baseSettings(),
    pending: [...(options.pending ?? [])],
    restartCalls: 0,
    healthCalls: 0,
    settingsGetCalls: 0,
  }
  const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input)
    if (url === '/api/settings' && isMethod(init, 'GET')) {
      backend.settingsGetCalls += 1
      if (options.onSettingsGet) {
        const response = await options.onSettingsGet(backend)
        if (response) return response
      }
      return jsonResponse({
        settings: backend.settings,
        restart_required: backend.pending,
      })
    }
    if (url === '/api/settings' && isMethod(init, 'PUT')) {
      const body = JSON.parse(String(init?.body)) as {
        settings: Record<string, unknown>
      }
      const before = backend.settings
      const next = { ...before, ...body.settings }
      backend.settings = next
      if (options.onSave) backend.pending = options.onSave(next, before)
      return jsonResponse({
        settings: backend.settings,
        restart_required: backend.pending,
      })
    }
    if (url === '/api/system/restart' && isMethod(init, 'POST')) {
      backend.restartCalls += 1
      if (options.onRestart) return options.onRestart(backend)
      return jsonResponse({ restarting: true }, 202)
    }
    if (url === '/api/health') {
      backend.healthCalls += 1
      if (options.onHealth) return options.onHealth(backend)
      return jsonResponse(healthResponse())
    }
    if (url === '/api/settings/arr') {
      return jsonResponse({ instances: [] })
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return backend
}

async function changeWatchFolder(
  user: ReturnType<typeof userEvent.setup>,
  value: string,
) {
  const watch = screen.getByLabelText('Watch folder')
  await user.clear(watch)
  await user.type(watch, value)
  await user.click(screen.getByLabelText('Save Storage paths'))
}

afterEach(() => {
  restartPoll.override = null
  vi.unstubAllGlobals()
})

describe('restart-required helpers', () => {
  it('labels pending keys from the settings registry and humanises unknown keys', () => {
    expect(
      restartRequiredLabels([
        'storage.paths.watch_dir',
        'storage.paths.vault_dir',
        'storage.paths.work_dir',
      ]),
    ).toEqual(['Watch folder', 'Audio Vault', 'Temp folder'])
    expect(restartRequiredLabels(['foo.bar_baz'])).toEqual(['Foo bar baz'])
  })

  it('reports a newly pending key or a changed pending value only', () => {
    const envelope = (
      watch_dir: string,
      vault_dir: string,
      restart_required: string[],
    ): SettingsEnvelope => ({
      settings: {
        'storage.paths': {
          watch_dir,
          vault_dir,
          work_dir: '/work',
          output_dir: '',
        },
      },
      restart_required,
    })
    const first = envelope('/new', '/vault', ['storage.paths.watch_dir'])
    expect(newlyPendingRestart(undefined, first)).toEqual(['storage.paths.watch_dir'])
    expect(
      newlyPendingRestart(first, envelope('/new', '/vault', ['storage.paths.watch_dir'])),
    ).toEqual([])
    expect(
      newlyPendingRestart(first, envelope('/newer', '/vault', ['storage.paths.watch_dir'])),
    ).toEqual(['storage.paths.watch_dir'])
    expect(
      newlyPendingRestart(
        first,
        envelope('/new', '/vault2', [
          'storage.paths.watch_dir',
          'storage.paths.vault_dir',
        ]),
      ),
    ).toEqual(['storage.paths.vault_dir'])
  })
})

describe('waitForRestart helper', () => {
  it('times out deterministically when health never answers', async () => {
    let time = 0
    const calls: number[] = []
    const result = await waitForRestart({
      health: async () => {
        calls.push(time)
        throw new Error('connection refused')
      },
      refreshSettings: async () => ({ settings: {}, restart_required: [] }),
      firstDelayMs: 500,
      intervalMs: 1000,
      timeoutMs: 3000,
      now: () => time,
      sleep: async (ms) => {
        time += ms
      },
    })
    expect(result).toBe('timeout')
    expect(calls.length).toBeGreaterThan(0)
    expect(calls.length).toBeLessThanOrEqual(3)
  })

  it('times out at the deadline when health never resolves', async () => {
    vi.useFakeTimers()
    try {
      const result = waitForRestart({
        health: () => new Promise<{ status: 'ok' }>(() => {}),
        refreshSettings: async () => ({ settings: {}, restart_required: [] }),
        firstDelayMs: 500,
        intervalMs: 1000,
        timeoutMs: 3000,
      })
      await vi.advanceTimersByTimeAsync(3000)
      await expect(result).resolves.toBe('timeout')
    } finally {
      vi.useRealTimers()
    }
  })

  it('times out at the deadline when refreshSettings never resolves', async () => {
    vi.useFakeTimers()
    try {
      const result = waitForRestart({
        health: async () => ({ status: 'ok' }),
        refreshSettings: () =>
          new Promise<SettingsEnvelope>(() => {}),
        firstDelayMs: 500,
        intervalMs: 1000,
        timeoutMs: 3000,
      })
      await vi.advanceTimersByTimeAsync(3000)
      await expect(result).resolves.toBe('timeout')
    } finally {
      vi.useRealTimers()
    }
  })

  it('retries health failures and keeps checking until pending clears', async () => {
    let time = 0
    let healthCalls = 0
    let settingsCalls = 0
    const result = await waitForRestart({
      health: async () => {
        healthCalls += 1
        if (healthCalls === 1) throw new Error('not back yet')
        return { status: 'ok' }
      },
      refreshSettings: async () => {
        settingsCalls += 1
        return {
          settings: {},
          restart_required:
            settingsCalls === 1 ? ['storage.paths.watch_dir'] : [],
        }
      },
      firstDelayMs: 500,
      intervalMs: 1000,
      timeoutMs: 10_000,
      now: () => time,
      sleep: async (ms) => {
        time += ms
      },
    })
    expect(result).toBe('restarted')
    expect(healthCalls).toBeGreaterThanOrEqual(2)
    expect(settingsCalls).toBe(2)
  })

  it('waits past an old process that briefly answers healthy but still reports pending', async () => {
    let time = 0
    let settingsCalls = 0
    const result = await waitForRestart({
      health: async () => ({ status: 'ok' }),
      refreshSettings: async () => {
        settingsCalls += 1
        return {
          settings: {},
          restart_required:
            settingsCalls === 1 ? ['storage.paths.watch_dir'] : [],
        }
      },
      firstDelayMs: 500,
      intervalMs: 1000,
      timeoutMs: 10_000,
      now: () => time,
      sleep: async (ms) => {
        time += ms
      },
    })
    expect(result).toBe('restarted')
    expect(settingsCalls).toBe(2)
  })
})

describe('Settings restart-required flow', () => {
  it('shows the persistent banner on load with pending keys and no popout', async () => {
    mockBackend({ pending: ['storage.paths.watch_dir'] })
    renderWithProviders(<SettingsPage />, { route: '/settings' })

    expect(
      await screen.findByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restart' })).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('shows the persistent banner on a legacy section alias URL without a popout', async () => {
    mockBackend({ pending: ['storage.paths.watch_dir'] })
    renderWithProviders(<SettingsPage />, { route: '/settings?section=storage' })

    expect(
      await screen.findByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restart' })).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Restart from the System page' }),
    ).toHaveAttribute('href', '/system')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('opens the popout when a save creates pending work and Later leaves the banner', async () => {
    const user = userEvent.setup()
    mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')

    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByRole('heading', { name: 'Restart required' }),
    ).toBeInTheDocument()
    expect(within(dialog).getByText('Watch folder')).toBeInTheDocument()
    const later = within(dialog).getByRole('button', { name: 'Later' })
    expect(later).toHaveFocus()

    await user.click(later)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(
      screen.getByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()
  })

  it('keeps the banner across a remount/refetch without opening a popout', async () => {
    const backend = mockBackend({ pending: ['storage.paths.watch_dir'] })
    const first = renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()
    first.unmount()

    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(backend.settingsGetCalls).toBeGreaterThanOrEqual(2)
  })

  it('does not open the popout for an unrelated live save while pending', async () => {
    const user = userEvent.setup()
    mockBackend({
      pending: ['storage.paths.watch_dir'],
      onSave: () => ['storage.paths.watch_dir'],
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })

    expect(
      await screen.findByRole('heading', { name: 'Watch options' }),
    ).toBeInTheDocument()
    const interval = screen.getByLabelText('Scan interval (s)')
    await user.clear(interval)
    await user.type(interval, '30')
    await user.click(screen.getByLabelText('Save Watch options'))

    expect(await screen.findByText('saved')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(
      screen.getByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()
  })

  it('opens the popout when an already-pending value changes', async () => {
    const user = userEvent.setup()
    mockBackend({
      pending: ['storage.paths.watch_dir'],
      onSave: () => ['storage.paths.watch_dir'],
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Watch folder')).toBeInTheDocument()
  })

  it('opens the popout when a save adds a new pending key', async () => {
    const user = userEvent.setup()
    mockBackend({
      pending: ['storage.paths.watch_dir'],
      onSave: () => ['storage.paths.watch_dir', 'storage.paths.vault_dir'],
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    const vault = screen.getByLabelText('Audio Vault')
    await user.clear(vault)
    await user.type(vault, '/new/vault')
    await user.click(screen.getByLabelText('Save Storage paths'))

    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByText('Watch folder')).toBeInTheDocument()
    expect(within(dialog).getByText('Audio Vault')).toBeInTheDocument()
  })

  it('clears the banner when a save reverts the pending value', async () => {
    const user = userEvent.setup()
    mockBackend({
      settings: () => ({
        ...baseSettings(),
        'storage.paths': {
          watch_dir: '/new/watch',
          vault_dir: '/vault',
          work_dir: '/work',
        },
      }),
      pending: ['storage.paths.watch_dir'],
      onSave: () => [],
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/watch')

    await waitFor(() => {
      expect(
        screen.queryByText('Restart required to apply: Watch folder.'),
      ).not.toBeInTheDocument()
    })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('shows nothing when a save has no pending keys', async () => {
    const user = userEvent.setup()
    mockBackend({ onSave: () => [] })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')

    expect(await screen.findByText('saved')).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.queryByText(/Restart required/)).not.toBeInTheDocument()
  })

  it('Restart now shows Restarting…, polls health, refreshes settings and closes', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
      onRestart: (state) => {
        state.pending = []
        return jsonResponse({ restarting: true }, 202)
      },
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('Restarting…')).toBeInTheDocument()
    await waitFor(
      () => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
      },
      { timeout: 3000 },
    )
    expect(backend.restartCalls).toBe(1)
    expect(backend.healthCalls).toBeGreaterThanOrEqual(1)
    expect(backend.settingsGetCalls).toBeGreaterThanOrEqual(2)
    expect(screen.queryByText(/Restart required/)).not.toBeInTheDocument()
  })

  it('shows a 409 refusal in the dialog and keeps the banner', async () => {
    const user = userEvent.setup()
    mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
      onRestart: () =>
        jsonResponse(
          {
            error:
              'cannot restart while a sync job is active; finish or cancel it first',
          },
          409,
        ),
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(
      await screen.findByText(
        'cannot restart while a sync job is active; finish or cancel it first',
      ),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(
      screen.getByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()
  })

  it('shows Retry/Reload on timeout and Retry recovers without re-POSTing', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
    })
    let attempts = 0
    restartPoll.override = async (options) => {
      attempts += 1
      if (attempts === 1) return 'timeout'
      backend.pending = []
      await options.health()
      await options.refreshSettings()
      return 'restarted'
    }
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(
      await screen.findByText(
        "Couldn't reconnect to Dubarr. Reload the page or check the server logs.",
      ),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reload' })).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(backend.restartCalls).toBe(1)
  })

  it('banner Restart runs the same restart flow', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: (state) => {
        state.pending = []
        return jsonResponse({ restarting: true }, 202)
      },
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Restart' }))
    expect(await screen.findByText('Restarting…')).toBeInTheDocument()
    await waitFor(
      () => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
      },
      { timeout: 3000 },
    )
    expect(backend.restartCalls).toBe(1)
    expect(screen.queryByText(/Restart required/)).not.toBeInTheDocument()
  })

  it('shows Retry/Reload when the restart POST hangs past the timeout', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
      onRestart: () => new Promise<Response>(() => {}),
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')
    const dialog = await screen.findByRole('dialog')

    vi.useFakeTimers()
    try {
      fireEvent.click(within(dialog).getByRole('button', { name: 'Restart now' }))
      expect(screen.getByText('Restarting…')).toBeInTheDocument()
      await act(async () => {
        await vi.advanceTimersByTimeAsync(RESTART_REQUEST_TIMEOUT_MS)
      })
      expect(
        screen.getByText(
          "Couldn't reconnect to Dubarr. Reload the page or check the server logs.",
        ),
      ).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Retry' })).toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Reload' })).toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
    expect(backend.restartCalls).toBe(1)
  })

  it('shows the error with Close when the restart POST rejects', async () => {
    const user = userEvent.setup()
    mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
      onRestart: () => Promise.reject(new Error('network down')),
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('network down')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(
      screen.getByText('Restart required to apply: Watch folder.'),
    ).toBeInTheDocument()
  })

  it('shows the error with Close when the post-restart wait rejects', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
      onRestart: () => jsonResponse({ restarting: true }, 202),
    })
    restartPoll.override = () => Promise.reject(new Error('poll failed'))
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('poll failed')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument()
    expect(backend.restartCalls).toBe(1)
  })

  it('shows the error with Close when a timeout Retry wait rejects', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
      onRestart: () => jsonResponse({ restarting: true }, 202),
    })
    let attempts = 0
    restartPoll.override = async () => {
      attempts += 1
      if (attempts === 1) return 'timeout'
      throw new Error('retry failed')
    }
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(
      await screen.findByText(
        "Couldn't reconnect to Dubarr. Reload the page or check the server logs.",
      ),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByText('retry failed')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument()
    expect(backend.restartCalls).toBe(1)
  })

  it('waits past an old process answering health while pending is still set', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      onSave: () => ['storage.paths.watch_dir'],
      onRestart: () => jsonResponse({ restarting: true }, 202),
      onSettingsGet: (state) => {
        if (state.restartCalls > 0 && state.settingsGetCalls >= 3) {
          state.pending = []
        }
        return undefined
      },
    })
    renderWithProviders(<SettingsPage />, { route: '/settings' })
    expect(
      await screen.findByRole('heading', { name: 'Storage paths' }),
    ).toBeInTheDocument()

    await changeWatchFolder(user, '/new/watch')
    const dialog = await screen.findByRole('dialog')
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('Restarting…')).toBeInTheDocument()
    await waitFor(
      () => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
      },
      { timeout: 4000 },
    )
    // Initial GET + the first refresh that still reported pending + the clear.
    expect(backend.settingsGetCalls).toBeGreaterThanOrEqual(3)
    expect(backend.healthCalls).toBeGreaterThanOrEqual(2)
  })
})
