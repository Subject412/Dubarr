import { useEffect, useRef, useState } from 'react'
import { api, type SettingsEnvelope } from '../lib/api'
import { waitForRestart } from '../lib/restart-poll'
import { requestRestart } from '../lib/restart-flow'
import { restartRequiredLabels } from '../lib/settings-restart'
import type { RestartDialogPhase } from './RestartDialog'

export type UseRestartFlowOptions = {
  /** Keys the settings envelope currently reports as restart-required. */
  pendingKeys: readonly string[]
  /** Refetch GET /api/settings into the query cache and return the envelope. */
  refreshSettings: () => Promise<SettingsEnvelope>
  /** Runs after the new process answers healthy with no pending keys. */
  onRestarted?: () => void
}

export type RestartFlow = {
  phase: RestartDialogPhase
  /** Human labels for the pending keys snapshotted when the dialog opened. */
  labels: string[]
  error: string
  /** Open the confirmation dialog with the supplied or pending keys frozen. */
  request: (keys?: readonly string[]) => void
  /** POST the restart and wait for the new process to answer healthy. */
  start: (keys?: readonly string[]) => Promise<void>
  /** Re-await the restart without re-POSTing after a timeout. */
  retry: () => Promise<void>
  /** Dismiss the dialog unless a restart is in flight. */
  close: () => void
}

/**
 * Owns the restart confirmation/progress state machine. The caller supplies
 * the current pending keys and a settings refresher; the hook snapshots the
 * keys on `request`, bounds the POST with `requestRestart`, and polls
 * `waitForRestart` until the new process is healthy with nothing pending.
 */
export function useRestartFlow({
  pendingKeys,
  refreshSettings,
  onRestarted,
}: UseRestartFlowOptions): RestartFlow {
  const [phase, setPhaseState] = useState<RestartDialogPhase>('closed')
  const phaseRef = useRef<RestartDialogPhase>('closed')
  const [frozenKeys, setFrozenKeys] = useState<string[]>([])
  const [error, setError] = useState('')
  const inFlightRef = useRef(false)
  const mountedRef = useRef(true)
  const refreshSettingsRef = useRef(refreshSettings)
  const onRestartedRef = useRef(onRestarted)

  const setPhase = (next: RestartDialogPhase) => {
    phaseRef.current = next
    setPhaseState(next)
  }

  useEffect(() => {
    refreshSettingsRef.current = refreshSettings
    onRestartedRef.current = onRestarted
  })

  useEffect(() => {
    mountedRef.current = true
    return () => {
      mountedRef.current = false
    }
  }, [])

  const request = (keys?: readonly string[]) => {
    if (phaseRef.current !== 'closed') return
    setFrozenKeys([...(keys ?? pendingKeys)])
    setError('')
    setPhase('prompt')
  }

  const waitForBack = async () => {
    const outcome = await waitForRestart({
      health: () => api.health(),
      refreshSettings: () => refreshSettingsRef.current(),
    })
    if (!mountedRef.current) return
    if (outcome === 'restarted') {
      setError('')
      setFrozenKeys([])
      setPhase('closed')
      onRestartedRef.current?.()
    } else {
      setPhase('timeout')
    }
  }

  const start = async (keys?: readonly string[]) => {
    if (inFlightRef.current) return
    inFlightRef.current = true
    if (keys !== undefined) setFrozenKeys([...keys])
    setError('')
    setPhase('restarting')
    try {
      const outcome = await requestRestart()
      if (!mountedRef.current) return
      if (outcome === 'timeout') {
        setPhase('timeout')
        return
      }
      await waitForBack()
    } catch (err) {
      if (!mountedRef.current) return
      setError(err instanceof Error ? err.message : 'could not restart Dubarr')
      setPhase('error')
    } finally {
      inFlightRef.current = false
    }
  }

  const retry = async () => {
    if (inFlightRef.current) return
    inFlightRef.current = true
    setError('')
    setPhase('restarting')
    try {
      await waitForBack()
    } catch (err) {
      if (!mountedRef.current) return
      setError(err instanceof Error ? err.message : 'could not restart Dubarr')
      setPhase('error')
    } finally {
      inFlightRef.current = false
    }
  }

  const close = () => {
    if (phaseRef.current === 'restarting') return
    setPhase('closed')
  }

  return {
    phase,
    labels: restartRequiredLabels(frozenKeys),
    error,
    request,
    start,
    retry,
    close,
  }
}
