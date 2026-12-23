import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { SettingsEnvelope } from '../lib/api'
import { RESTART_REQUEST_TIMEOUT_MS } from '../lib/restart-flow'
import { SystemPage } from '../pages/System'
import { healthResponse, isMethod, jsonResponse, renderWithProviders } from './helpers'

type PollOptions = {
  health: () => Promise<{ status: 'ok' | 'degraded' }>
  refreshSettings: () => Promise<SettingsEnvelope>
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

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

type MockBackend = {
  pending: string[]
  restartCalls: number
  healthCalls: number
  settingsGetCalls: number
}

type MockBackendOptions = {
  pending?: string[]
  onRestart?: (backend: MockBackend) => Response | Promise<Response>
  onHealth?: (backend: MockBackend) => Response | Promise<Response>
  onSettingsGet?: (
    backend: MockBackend,
  ) => Response | Promise<Response> | void
}

function mockBackend(options: MockBackendOptions = {}): MockBackend {
  const backend: MockBackend = {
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
        settings: {},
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
    return jsonResponse({ error: 'unexpected' }, 404)
  })
  vi.stubGlobal('fetch', fetchMock)
  return backend
}

async function openPrompt(
  user: ReturnType<typeof userEvent.setup>,
): Promise<HTMLElement> {
  const restartButton = await screen.findByRole('button', { name: 'Restart Dubarr' })
  await user.click(restartButton)
  return screen.findByRole('dialog')
}

afterEach(() => {
  restartPoll.override = null
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('System restart control', () => {
  it('always shows Restart Dubarr with no pending keys and opens a generic confirmation', async () => {
    const user = userEvent.setup()
    const backend = mockBackend()
    renderWithProviders(<SystemPage />, { route: '/system' })

    expect(await screen.findByText('ok')).toBeInTheDocument()
    expect(screen.queryByText(/Restart required to apply/)).not.toBeInTheDocument()

    const dialog = await openPrompt(user)
    expect(
      within(dialog).getByRole('heading', { name: 'Restart Dubarr' }),
    ).toBeInTheDocument()
    expect(within(dialog).getByText(/Active sync jobs must finish/i)).toBeInTheDocument()
    expect(within(dialog).queryByText('Watch folder')).not.toBeInTheDocument()
    const later = within(dialog).getByRole('button', { name: 'Later' })
    expect(later).toHaveFocus()

    await user.click(later)
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(backend.restartCalls).toBe(0)
  })

  it('lists pending restart-required settings in the card and dialog', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir', 'storage.paths.vault_dir'],
    })
    renderWithProviders(<SystemPage />, { route: '/system' })

    expect(await screen.findByText('Restart required to apply:')).toBeInTheDocument()
    expect(screen.getByText('Watch folder')).toBeInTheDocument()
    expect(screen.getByText('Audio Vault')).toBeInTheDocument()

    const dialog = await openPrompt(user)
    expect(
      within(dialog).getByRole('heading', { name: 'Restart required' }),
    ).toBeInTheDocument()
    expect(within(dialog).getByText('Watch folder')).toBeInTheDocument()
    expect(within(dialog).getByText('Audio Vault')).toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: 'Later' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByText('Watch folder')).toBeInTheDocument()
    expect(backend.restartCalls).toBe(0)
  })

  it('Restart now shows Restarting…, polls health, refreshes settings, closes and refreshes health', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: (state) => {
        state.pending = []
        return jsonResponse({ restarting: true }, 202)
      },
    })
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('Restarting…')).toBeInTheDocument()
    await waitFor(
      () => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
      },
      { timeout: 3000 },
    )
    expect(backend.restartCalls).toBe(1)
    expect(backend.healthCalls).toBeGreaterThanOrEqual(2)
    expect(backend.settingsGetCalls).toBeGreaterThanOrEqual(2)
    expect(screen.queryByText('Restart required to apply:')).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restart Dubarr' })).toBeEnabled()
  })

  it('shows a 409 refusal in the dialog and keeps the pending card', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: () =>
        jsonResponse(
          {
            error:
              'cannot restart while a sync job is active; finish or cancel it first',
          },
          409,
        ),
    })
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(
      await screen.findByText(
        'cannot restart while a sync job is active; finish or cancel it first',
      ),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByText('Watch folder')).toBeInTheDocument()
    expect(backend.restartCalls).toBe(1)
  })

  it('shows the error with Close when the restart POST rejects', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: () => Promise.reject(new Error('network down')),
    })
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('network down')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByText('Watch folder')).toBeInTheDocument()
    expect(backend.restartCalls).toBe(1)
  })

  it('shows Retry/Reload when the restart POST hangs past the timeout', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: () => new Promise<Response>(() => {}),
    })
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)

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

  it('shows Retry/Reload on poll timeout and Retry recovers without re-POSTing', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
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
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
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
    expect(screen.queryByText('Restart required to apply:')).not.toBeInTheDocument()
  })

  it('shows the error with Close when the post-restart wait rejects', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: () => jsonResponse({ restarting: true }, 202),
    })
    restartPoll.override = () => Promise.reject(new Error('poll failed'))
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('poll failed')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Close' })).toBeInTheDocument()
    expect(backend.restartCalls).toBe(1)
  })

  it('shows the error with Close when a timeout Retry wait rejects', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: () => jsonResponse({ restarting: true }, 202),
    })
    let attempts = 0
    restartPoll.override = async () => {
      attempts += 1
      if (attempts === 1) return 'timeout'
      throw new Error('retry failed')
    }
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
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
      pending: ['storage.paths.watch_dir'],
      onRestart: () => jsonResponse({ restarting: true }, 202),
      onSettingsGet: (state) => {
        if (state.restartCalls > 0 && state.settingsGetCalls >= 3) {
          state.pending = []
        }
        return undefined
      },
    })
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('Restarting…')).toBeInTheDocument()
    await waitFor(
      () => {
        expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
      },
      { timeout: 4000 },
    )
    // Initial GET + the refresh that still reported pending + the clear.
    expect(backend.settingsGetCalls).toBeGreaterThanOrEqual(3)
    expect(backend.healthCalls).toBeGreaterThanOrEqual(2)
  })

  it('keeps Restart Dubarr usable when the settings fetch fails', async () => {
    const user = userEvent.setup()
    const backend = mockBackend({
      onSettingsGet: (state) =>
        state.settingsGetCalls === 1
          ? jsonResponse({ error: 'settings unavailable' }, 500)
          : undefined,
    })
    restartPoll.override = async (options) => {
      await options.health()
      const envelope = await options.refreshSettings()
      return envelope.restart_required.length === 0 ? 'restarted' : 'timeout'
    }
    renderWithProviders(<SystemPage />, { route: '/system' })

    expect(await screen.findByText('ok')).toBeInTheDocument()
    const dialog = await openPrompt(user)
    expect(
      within(dialog).getByRole('heading', { name: 'Restart Dubarr' }),
    ).toBeInTheDocument()
    expect(within(dialog).queryByText('Watch folder')).not.toBeInTheDocument()

    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(backend.restartCalls).toBe(1)
  })

  it('disables the page restart button while restarting and does not re-POST', async () => {
    const user = userEvent.setup()
    const post = deferred<Response>()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: () => post.promise,
    })
    restartPoll.override = async () => 'restarted'
    renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))

    expect(await screen.findByText('Restarting…')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Restart Dubarr' })).toBeDisabled()
    post.resolve(jsonResponse({ restarting: true }, 202))
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(backend.restartCalls).toBe(1)
  })

  it('stops polling without updates after unmount mid-restart', async () => {
    const user = userEvent.setup()
    const post = deferred<Response>()
    const backend = mockBackend({
      pending: ['storage.paths.watch_dir'],
      onRestart: () => post.promise,
    })
    const view = renderWithProviders(<SystemPage />, { route: '/system' })
    await screen.findByText('Watch folder')

    const dialog = await openPrompt(user)
    await user.click(within(dialog).getByRole('button', { name: 'Restart now' }))
    expect(await screen.findByText('Restarting…')).toBeInTheDocument()
    const healthCallsBeforeUnmount = backend.healthCalls

    view.unmount()
    await act(async () => {
      post.resolve(jsonResponse({ restarting: true }, 202))
      await Promise.resolve()
    })
    expect(backend.restartCalls).toBe(1)
    expect(backend.healthCalls).toBe(healthCallsBeforeUnmount)
  })
})
