import { act, fireEvent, render, renderHook, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RestartDialog } from '../components/RestartDialog'
import { useRestartFlow } from '../components/useRestartFlow'
import { api, type SettingsEnvelope } from '../lib/api'
import { RESTART_REQUEST_TIMEOUT_MS, requestRestart } from '../lib/restart-flow'
import { healthResponse } from './helpers'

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

function emptyRefresh() {
  return vi.fn(async (): Promise<SettingsEnvelope> => ({
    settings: {},
    restart_required: [],
  }))
}

afterEach(() => {
  restartPoll.override = null
  vi.useRealTimers()
})

describe('requestRestart helper', () => {
  it('reports sent when the restart POST acknowledges', async () => {
    const restart = vi.fn(async () => ({ restarting: true }))
    await expect(requestRestart(restart)).resolves.toBe('sent')
    expect(restart).toHaveBeenCalledTimes(1)
  })

  it('reports timeout when the acknowledgement hangs', async () => {
    vi.useFakeTimers()
    try {
      const pending = requestRestart(() => new Promise(() => {}))
      await vi.advanceTimersByTimeAsync(RESTART_REQUEST_TIMEOUT_MS)
      await expect(pending).resolves.toBe('timeout')
    } finally {
      vi.useRealTimers()
    }
  })

  it('rethrows a POST rejection so the caller can show the server message', async () => {
    await expect(
      requestRestart(async () => {
        throw new Error('network down')
      }),
    ).rejects.toThrow('network down')
  })

  it('defaults to api.restart', async () => {
    const restart = vi
      .spyOn(api, 'restart')
      .mockResolvedValue({ restarting: true })
    await expect(requestRestart()).resolves.toBe('sent')
    expect(restart).toHaveBeenCalledTimes(1)
  })
})

describe('useRestartFlow hook', () => {
  it('opens the prompt and freezes pending labels when request is called', () => {
    const refreshSettings = emptyRefresh()
    const { result, rerender } = renderHook(
      ({ pendingKeys }: { pendingKeys: string[] }) =>
        useRestartFlow({ pendingKeys, refreshSettings }),
      { initialProps: { pendingKeys: ['storage.paths.watch_dir'] } },
    )

    expect(result.current.phase).toBe('closed')
    expect(result.current.labels).toEqual([])

    act(() => {
      result.current.request()
    })
    expect(result.current.phase).toBe('prompt')
    expect(result.current.labels).toEqual(['Watch folder'])
    expect(result.current.error).toBe('')

    rerender({
      pendingKeys: ['storage.paths.watch_dir', 'storage.paths.vault_dir'],
    })
    expect(result.current.labels).toEqual(['Watch folder'])
  })

  it('uses an empty label list for a generic prompt with no pending keys', () => {
    const refreshSettings = emptyRefresh()
    const { result } = renderHook(() =>
      useRestartFlow({ pendingKeys: [], refreshSettings }),
    )

    act(() => {
      result.current.request()
    })
    expect(result.current.phase).toBe('prompt')
    expect(result.current.labels).toEqual([])
  })

  it('freezes explicit keys from request over the pendingKeys prop', () => {
    const refreshSettings = emptyRefresh()
    const { result, rerender } = renderHook(
      ({ pendingKeys }: { pendingKeys: string[] }) =>
        useRestartFlow({ pendingKeys, refreshSettings }),
      { initialProps: { pendingKeys: ['storage.paths.watch_dir'] } },
    )

    act(() => {
      result.current.request(['storage.paths.vault_dir'])
    })
    expect(result.current.phase).toBe('prompt')
    expect(result.current.labels).toEqual(['Audio Vault'])

    rerender({ pendingKeys: ['storage.paths.watch_dir', 'storage.paths.vault_dir'] })
    expect(result.current.labels).toEqual(['Audio Vault'])
  })

  it('treats empty explicit keys as a generic prompt', () => {
    const refreshSettings = emptyRefresh()
    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
      }),
    )

    act(() => {
      result.current.request([])
    })
    expect(result.current.phase).toBe('prompt')
    expect(result.current.labels).toEqual([])
  })

  it('ignores request while a prompt, restart or error is already active', async () => {
    const refreshSettings = emptyRefresh()
    const restartDeferred = deferred<{ restarting: boolean }>()
    const restart = vi.spyOn(api, 'restart').mockReturnValue(restartDeferred.promise)
    restartPoll.override = async () => 'timeout'

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
      }),
    )

    act(() => {
      result.current.request(['storage.paths.watch_dir'])
    })
    act(() => {
      result.current.request(['storage.paths.vault_dir'])
    })
    expect(result.current.phase).toBe('prompt')
    expect(result.current.labels).toEqual(['Watch folder'])

    let startPromise!: Promise<void>
    act(() => {
      startPromise = result.current.start()
    })
    expect(result.current.phase).toBe('restarting')
    act(() => {
      result.current.request(['storage.paths.vault_dir'])
    })
    expect(result.current.phase).toBe('restarting')
    expect(result.current.labels).toEqual(['Watch folder'])
    await act(async () => {
      restartDeferred.resolve({ restarting: true })
      await startPromise
    })
    expect(result.current.phase).toBe('timeout')

    restart.mockRejectedValue(new Error('network down'))
    act(() => {
      result.current.close()
    })
    act(() => {
      result.current.request(['storage.paths.watch_dir'])
    })
    await act(async () => {
      await result.current.start()
    })
    expect(result.current.phase).toBe('error')
    act(() => {
      result.current.request(['storage.paths.vault_dir'])
    })
    expect(result.current.phase).toBe('error')
    expect(result.current.labels).toEqual(['Watch folder'])
  })

  it('starts directly from closed with explicit keys frozen and no prompt', async () => {
    const refreshSettings = emptyRefresh()
    const onRestarted = vi.fn()
    const restart = vi
      .spyOn(api, 'restart')
      .mockResolvedValue({ restarting: true })
    vi.spyOn(api, 'health').mockResolvedValue(healthResponse())
    restartPoll.override = async () => 'restarted'

    const { result, rerender } = renderHook(
      ({ pendingKeys }: { pendingKeys: string[] }) =>
        useRestartFlow({ pendingKeys, refreshSettings, onRestarted }),
      { initialProps: { pendingKeys: [] as string[] } },
    )

    let startPromise!: Promise<void>
    act(() => {
      startPromise = result.current.start(['storage.paths.watch_dir'])
    })
    expect(result.current.phase).toBe('restarting')
    expect(result.current.labels).toEqual(['Watch folder'])
    rerender({ pendingKeys: ['storage.paths.vault_dir'] })
    expect(result.current.labels).toEqual(['Watch folder'])

    await act(async () => {
      await startPromise
    })
    expect(restart).toHaveBeenCalledTimes(1)
    expect(result.current.phase).toBe('closed')
    expect(result.current.labels).toEqual([])
    expect(onRestarted).toHaveBeenCalledTimes(1)
  })

  it('keeps frozen direct-start labels through timeout and retries without re-POSTing', async () => {
    const refreshSettings = emptyRefresh()
    const onRestarted = vi.fn()
    const restart = vi
      .spyOn(api, 'restart')
      .mockResolvedValue({ restarting: true })
    vi.spyOn(api, 'health').mockResolvedValue(healthResponse())
    let attempts = 0
    restartPoll.override = async () => {
      attempts += 1
      return attempts === 1 ? 'timeout' : 'restarted'
    }

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
        onRestarted,
      }),
    )

    await act(async () => {
      await result.current.start(['storage.paths.vault_dir'])
    })
    expect(result.current.phase).toBe('timeout')
    expect(result.current.labels).toEqual(['Audio Vault'])

    await act(async () => {
      await result.current.retry()
    })
    expect(result.current.phase).toBe('closed')
    expect(result.current.labels).toEqual([])
    expect(restart).toHaveBeenCalledTimes(1)
    expect(onRestarted).toHaveBeenCalledTimes(1)
  })

  it('starts a restart, polls until healthy, clears labels and calls onRestarted', async () => {
    const refreshSettings = emptyRefresh()
    const onRestarted = vi.fn()
    const restart = vi
      .spyOn(api, 'restart')
      .mockResolvedValue({ restarting: true })
    const health = vi
      .spyOn(api, 'health')
      .mockResolvedValue(healthResponse())
    const poll = deferred<'restarted' | 'timeout'>()
    let pollOptions: PollOptions | undefined
    restartPoll.override = (options) => {
      pollOptions = options
      return poll.promise
    }

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
        onRestarted,
      }),
    )

    act(() => {
      result.current.request()
    })
    let startPromise!: Promise<void>
    act(() => {
      startPromise = result.current.start()
    })
    await waitFor(() => expect(pollOptions).toBeDefined())
    expect(result.current.phase).toBe('restarting')

    await pollOptions!.health()
    await pollOptions!.refreshSettings()
    expect(health).toHaveBeenCalledTimes(1)
    expect(refreshSettings).toHaveBeenCalledTimes(1)

    await act(async () => {
      poll.resolve('restarted')
      await startPromise
    })
    expect(restart).toHaveBeenCalledTimes(1)
    expect(result.current.phase).toBe('closed')
    expect(result.current.labels).toEqual([])
    expect(result.current.error).toBe('')
    expect(onRestarted).toHaveBeenCalledTimes(1)
  })

  it('moves to timeout when the POST acknowledgement exceeds the bound', async () => {
    vi.useFakeTimers()
    try {
      const refreshSettings = emptyRefresh()
      const onRestarted = vi.fn()
      const restart = vi
        .spyOn(api, 'restart')
        .mockImplementation(() => new Promise(() => {}))
      restartPoll.override = async () => 'restarted'

      const { result } = renderHook(() =>
        useRestartFlow({
          pendingKeys: ['storage.paths.watch_dir'],
          refreshSettings,
          onRestarted,
        }),
      )
      act(() => {
        result.current.request()
      })
      let startPromise!: Promise<void>
      act(() => {
        startPromise = result.current.start()
      })
      expect(result.current.phase).toBe('restarting')

      await act(async () => {
        await vi.advanceTimersByTimeAsync(RESTART_REQUEST_TIMEOUT_MS)
        await startPromise
      })
      expect(result.current.phase).toBe('timeout')
      expect(result.current.labels).toEqual(['Watch folder'])
      expect(restart).toHaveBeenCalledTimes(1)
      expect(onRestarted).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
    }
  })

  it('shows the error message and keeps labels when the POST rejects', async () => {
    const refreshSettings = emptyRefresh()
    const onRestarted = vi.fn()
    vi.spyOn(api, 'restart').mockRejectedValue(new Error('network down'))
    restartPoll.override = async () => 'restarted'

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
        onRestarted,
      }),
    )
    act(() => {
      result.current.request()
    })
    await act(async () => {
      await result.current.start()
    })
    expect(result.current.phase).toBe('error')
    expect(result.current.error).toBe('network down')
    expect(result.current.labels).toEqual(['Watch folder'])
    expect(onRestarted).not.toHaveBeenCalled()
  })

  it('shows the error message when the post-restart wait rejects', async () => {
    const refreshSettings = emptyRefresh()
    vi.spyOn(api, 'restart').mockResolvedValue({ restarting: true })
    vi.spyOn(api, 'health').mockResolvedValue(healthResponse())
    restartPoll.override = async () => {
      throw new Error('poll failed')
    }

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
      }),
    )
    act(() => {
      result.current.request()
    })
    await act(async () => {
      await result.current.start()
    })
    expect(result.current.phase).toBe('error')
    expect(result.current.error).toBe('poll failed')
    expect(result.current.labels).toEqual(['Watch folder'])
  })

  it('retry waits again without re-POSTing and recovers on restarted', async () => {
    const refreshSettings = emptyRefresh()
    const onRestarted = vi.fn()
    const restart = vi
      .spyOn(api, 'restart')
      .mockResolvedValue({ restarting: true })
    vi.spyOn(api, 'health').mockResolvedValue(healthResponse())
    let attempts = 0
    restartPoll.override = async () => {
      attempts += 1
      return attempts === 1 ? 'timeout' : 'restarted'
    }

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
        onRestarted,
      }),
    )
    act(() => {
      result.current.request()
    })
    await act(async () => {
      await result.current.start()
    })
    expect(result.current.phase).toBe('timeout')
    expect(result.current.labels).toEqual(['Watch folder'])

    await act(async () => {
      await result.current.retry()
    })
    expect(result.current.phase).toBe('closed')
    expect(result.current.labels).toEqual([])
    expect(restart).toHaveBeenCalledTimes(1)
    expect(onRestarted).toHaveBeenCalledTimes(1)
  })

  it('shows the error when a retry wait rejects without re-POSTing', async () => {
    const refreshSettings = emptyRefresh()
    const restart = vi
      .spyOn(api, 'restart')
      .mockResolvedValue({ restarting: true })
    vi.spyOn(api, 'health').mockResolvedValue(healthResponse())
    let attempts = 0
    restartPoll.override = async () => {
      attempts += 1
      if (attempts === 1) return 'timeout'
      throw new Error('retry failed')
    }

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
      }),
    )
    act(() => {
      result.current.request()
    })
    await act(async () => {
      await result.current.start()
    })
    await act(async () => {
      await result.current.retry()
    })
    expect(result.current.phase).toBe('error')
    expect(result.current.error).toBe('retry failed')
    expect(restart).toHaveBeenCalledTimes(1)
  })

  it('ignores a second start while a restart is in flight', async () => {
    const refreshSettings = emptyRefresh()
    const restartDeferred = deferred<{ restarting: boolean }>()
    const restart = vi
      .spyOn(api, 'restart')
      .mockReturnValue(restartDeferred.promise)
    restartPoll.override = async () => 'restarted'

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
      }),
    )
    act(() => {
      result.current.request()
    })
    let first!: Promise<void>
    let second!: Promise<void>
    act(() => {
      first = result.current.start()
      second = result.current.start()
    })
    expect(restart).toHaveBeenCalledTimes(1)
    await act(async () => {
      restartDeferred.resolve({ restarting: true })
      await first
      await second
    })
    expect(result.current.phase).toBe('closed')
  })

  it('allows close outside restarting but ignores it while restarting', async () => {
    const refreshSettings = emptyRefresh()
    const restartDeferred = deferred<{ restarting: boolean }>()
    vi.spyOn(api, 'restart').mockReturnValue(restartDeferred.promise)
    restartPoll.override = async () => 'timeout'

    const { result } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
      }),
    )
    act(() => {
      result.current.request()
    })
    expect(result.current.phase).toBe('prompt')
    act(() => {
      result.current.close()
    })
    expect(result.current.phase).toBe('closed')

    act(() => {
      result.current.request()
    })
    let startPromise!: Promise<void>
    act(() => {
      startPromise = result.current.start()
    })
    expect(result.current.phase).toBe('restarting')
    act(() => {
      result.current.close()
    })
    expect(result.current.phase).toBe('restarting')

    await act(async () => {
      restartDeferred.resolve({ restarting: true })
      await startPromise
    })
    expect(result.current.phase).toBe('timeout')
    act(() => {
      result.current.close()
    })
    expect(result.current.phase).toBe('closed')
  })

  it('does not update or call onRestarted after unmount mid-flow', async () => {
    const refreshSettings = emptyRefresh()
    const onRestarted = vi.fn()
    const restartDeferred = deferred<{ restarting: boolean }>()
    vi.spyOn(api, 'restart').mockReturnValue(restartDeferred.promise)
    const poll = vi.fn(async () => 'restarted' as const)
    restartPoll.override = poll

    const { result, unmount } = renderHook(() =>
      useRestartFlow({
        pendingKeys: ['storage.paths.watch_dir'],
        refreshSettings,
        onRestarted,
      }),
    )
    act(() => {
      result.current.request()
    })
    let startPromise!: Promise<void>
    act(() => {
      startPromise = result.current.start()
    })
    unmount()
    await act(async () => {
      restartDeferred.resolve({ restarting: true })
      await startPromise
    })
    expect(poll).not.toHaveBeenCalled()
    expect(onRestarted).not.toHaveBeenCalled()
  })
})

describe('RestartDialog prompt copy', () => {
  function renderDialog(labels: string[]) {
    const onLater = vi.fn()
    const onRestartNow = vi.fn()
    render(
      <RestartDialog
        phase="prompt"
        labels={labels}
        onLater={onLater}
        onRestartNow={onRestartNow}
        onRetry={vi.fn()}
        onReload={vi.fn()}
        onClose={vi.fn()}
      />,
    )
    return { onLater, onRestartNow }
  }

  it('keeps the pending-settings copy and default Later focus when labels exist', () => {
    renderDialog(['Watch folder', 'Audio Vault'])
    const dialog = screen.getByRole('dialog')
    expect(
      within(dialog).getByRole('heading', { name: 'Restart required' }),
    ).toBeInTheDocument()
    expect(
      within(dialog).getByText('These settings take effect after Dubarr restarts:'),
    ).toBeInTheDocument()
    expect(within(dialog).getByText('Watch folder')).toBeInTheDocument()
    expect(within(dialog).getByText('Audio Vault')).toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Later' })).toHaveFocus()
  })

  it('uses generic restart copy when there are no pending labels', () => {
    renderDialog([])
    const dialog = screen.getByRole('dialog')
    expect(
      within(dialog).getByRole('heading', { name: 'Restart Dubarr' }),
    ).toBeInTheDocument()
    expect(
      within(dialog).getByText(/Active sync jobs must finish or be cancelled first/i),
    ).toBeInTheDocument()
    expect(
      within(dialog).queryByText(/saved setting requires a restart/i),
    ).not.toBeInTheDocument()
    expect(within(dialog).getByRole('button', { name: 'Later' })).toHaveFocus()
    expect(within(dialog).getByRole('button', { name: 'Restart now' })).toBeInTheDocument()
  })

  it('still ignores Enter on Restart now and confirms on Space', () => {
    const { onRestartNow } = renderDialog([])
    const button = screen.getByRole('button', { name: 'Restart now' })
    button.focus()
    fireEvent.keyDown(button, { key: 'Enter' })
    expect(onRestartNow).not.toHaveBeenCalled()
    fireEvent.keyDown(button, { key: ' ' })
    expect(onRestartNow).toHaveBeenCalledTimes(1)
  })
})
