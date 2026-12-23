import { act, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SyncBench } from '../components/SyncBench'
import type { LiveProgress, MuxQueueItem, PreviewManifest, SyncJob, SyncReport } from '../lib/api'
import { MuxQueuePage } from '../pages/MuxQueue'
import { SyncPage } from '../pages/Sync'
import { jsonResponse, renderWithProviders } from './helpers'

function makeReport(overrides: Partial<SyncReport> = {}): SyncReport {
  return {
    verdict: 'ok',
    offsets_ms: [120],
    qualities: [0.92],
    max_drift_ms: 2,
    classification: 'stable',
    checkpoints: [
      {
        position_pct: 50,
        slice_start_sec: 60,
        slice_len_sec: 3,
        offset_ms: 120,
        correlation_quality: 0.92,
      },
    ],
    sync_method: 'correlation',
    ...overrides,
  }
}

function makeJob(overrides: Partial<SyncJob> = {}): SyncJob {
  return {
    id: 5,
    status: 'running',
    vault_track_id: 11,
    target_library_cache_id: 7,
    target_video_path: '/media/Shrek (2001).mkv',
    target_lang_iso2: 'pl',
    target_language_name: 'Polish',
    media_title: 'Shrek',
    media_year: 2001,
    media_type: 'movie',
    calculated_offset_ms: 120,
    report: undefined,
    created_at: '2026-12-23T17:00:00Z',
    updated_at: '2026-12-23T17:00:00Z',
    ...overrides,
  }
}

/** List + detail mock; detail answers the sequence, repeating the last sample. */
function syncFetch(sequence: SyncJob[]) {
  let detailCalls = 0
  return vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url.split('?')[0].endsWith('/api/sync/jobs')) {
      return jsonResponse({ items: [sequence[0]], total: 1 })
    }
    if (url.endsWith(`/api/sync/jobs/${sequence[0].id}`)) {
      const next = sequence[Math.min(detailCalls, sequence.length - 1)]
      detailCalls += 1
      return jsonResponse(next)
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
}

async function settle(ms = 0) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms)
  })
}

function queueItem(overrides: Partial<MuxQueueItem> = {}): MuxQueueItem {
  return {
    id: 7,
    state: 'ready_for_review',
    media_title: 'Minions and Monsters',
    media_year: 2026,
    media_type: 'movie',
    target_filename: 'Minions and Monsters (2026).mkv',
    target_path: '/media/Movies/Minions and Monsters (2026).mkv',
    source_filename: '',
    arr_instance_id: 0,
    arr_instance_name: '',
    root_folder: '',
    language: 'pl',
    language_name: 'Polish',
    calculated_offset_ms: 120,
    verdict: 'ok',
    precision_ms: 10,
    state_reason: 'Analysis is ready.',
    can_start: true,
    can_dismiss: false,
    can_hint: false,
    can_cancel: false,
    anchor_film_time_ms: 0,
    hint_count: 0,
    requested: false,
    updated_at: '2026-12-23T17:00:05Z',
    ...overrides,
  }
}

const manifest: PreviewManifest = {
  schema_version: 1,
  job_id: 13,
  scene: 0,
  window_start_ms: 0,
  window_len_ms: 60_000,
  film_duration_ms: 60_000,
  scenes: [{ start_ms: 0, score: 10 }],
  video: { url: '/api/sync/jobs/13/preview/0/video.mp4' },
  target_tracks: [],
  source_tracks: [],
  source_lead_ms: 0,
  source_len_ms: 60_000,
  engine_offset_ms: 0,
  checkpoints: [],
}

const benchJob = queueItem({
  id: 13,
  state: 'needs_review',
  can_start: false,
  can_hint: true,
  can_cancel: true,
  state_reason: 'Needs a hint.',
})

function benchFetch(answer: { status?: number; body: unknown }) {
  return vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input)
    if (url.includes('/api/sync/jobs/13/preview')) {
      return jsonResponse(answer.body, answer.status ?? 202)
    }
    if (url.endsWith('/api/sync/jobs/13/hints')) {
      return jsonResponse({ items: [] })
    }
    return jsonResponse({ error: 'unexpected' }, 404)
  })
}

describe('Sync Studio job detail live progress', () => {
  it('renders progress label/percent and ticks elapsed every second while running', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:10Z'))
    const running = makeJob({
      status: 'running',
      updated_at: '2026-12-23T17:00:05Z',
      progress: {
        phase: 'analyzing',
        label: 'Checkpoint 2 of 6',
        percent: 42.5,
        done: 2,
        total: 6,
      },
    })
    vi.stubGlobal('fetch', syncFetch([running]))
    const { client, unmount } = renderWithProviders(<SyncPage />, { route: '/sync?job=5' })
    try {
      await settle()
      await settle()
      const bar = screen.getByTestId('sync-job-progress')
      expect(bar).toHaveAttribute('role', 'progressbar')
      expect(bar).toHaveAttribute('aria-valuenow', '42')
      expect(bar).toHaveTextContent('Checkpoint 2 of 6')
      expect(bar).toHaveTextContent('42%')
      expect(screen.getByTestId('sync-job-elapsed')).toHaveTextContent('0:05')

      await settle(1_000)
      expect(screen.getByTestId('sync-job-elapsed')).toHaveTextContent('0:06')
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })

  it('advances within a phase, resets on a phase change, and caps active percent at 99', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:10Z'))
    const base = {
      status: 'running',
      updated_at: '2026-12-23T17:00:05Z',
    }
    const sequence = [
      makeJob({
        ...base,
        progress: {
          phase: 'analyzing',
          label: 'Checkpoint 2 of 6',
          percent: 42.5,
          done: 2,
          total: 6,
        },
      }),
      makeJob({
        ...base,
        progress: {
          phase: 'analyzing',
          label: 'Checkpoint 3 of 6',
          percent: 55.5,
          done: 3,
          total: 6,
        },
      }),
      makeJob({
        ...base,
        progress: { phase: 'muxing', label: 'Muxing', percent: 10 },
      }),
      makeJob({
        ...base,
        progress: { phase: 'muxing', label: 'Muxing', percent: 100 },
      }),
    ]
    vi.stubGlobal('fetch', syncFetch(sequence))
    const { client, unmount } = renderWithProviders(<SyncPage />, { route: '/sync?job=5' })
    try {
      await settle()
      await settle()
      expect(screen.getByTestId('sync-job-progress')).toHaveTextContent('42%')
      expect(screen.getByTestId('sync-job-progress')).toHaveTextContent('Checkpoint 2 of 6')

      // A higher sample in the same phase advances the bar and label.
      await settle(1_000)
      const samePhase = screen.getByTestId('sync-job-progress')
      expect(samePhase).toHaveTextContent('55%')
      expect(samePhase).toHaveTextContent('Checkpoint 3 of 6')

      // A new phase starts its own bar at the new value.
      await settle(1_000)
      const nextPhase = screen.getByTestId('sync-job-progress')
      expect(nextPhase).toHaveTextContent('10%')
      expect(nextPhase).toHaveTextContent('Muxing')

      // Active progress never displays 100.
      await settle(1_000)
      expect(screen.getByTestId('sync-job-progress')).toHaveTextContent('99%')
      expect(screen.getByTestId('sync-job-progress')).toHaveAttribute('aria-valuenow', '99')
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })

  it('keeps the badge-only detail without progress and ignores progress on finished jobs', async () => {
    const plainRunning = makeJob({ id: 5, status: 'running', report: undefined })
    const finishedWithProgress = makeJob({
      id: 5,
      status: 'done',
      report: makeReport(),
      progress: { phase: 'muxing', label: 'Muxing', percent: 55 },
    })
    vi.stubGlobal('fetch', syncFetch([plainRunning]))
    const first = renderWithProviders(<SyncPage />, { route: '/sync?job=5' })
    try {
      expect(await screen.findByTestId('sync-status')).toHaveTextContent('running')
      expect(screen.queryByTestId('sync-job-progress')).toBeNull()
      expect(await screen.findByTestId('sync-job-elapsed')).toBeInTheDocument()
    } finally {
      first.unmount()
      first.client.clear()
    }

    vi.stubGlobal('fetch', syncFetch([finishedWithProgress]))
    const second = renderWithProviders(<SyncPage />, { route: '/sync?job=5' })
    try {
      expect(await screen.findByTestId('sync-status')).toHaveTextContent('done')
      expect(screen.queryByTestId('sync-job-progress')).toBeNull()
      expect(screen.queryByTestId('sync-job-elapsed')).toBeNull()
    } finally {
      second.unmount()
      second.client.clear()
    }
  })
  it('ignores lower same-phase samples, resets on a phase change and clears when absent', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:10Z'))
    const base = { status: 'running', updated_at: '2026-12-23T17:00:05Z' }
    const sequence = [
      makeJob({
        ...base,
        progress: { phase: 'analyzing', label: 'Checkpoint 3 of 6', percent: 55.5, done: 3, total: 6 },
      }),
      makeJob({
        ...base,
        progress: { phase: 'analyzing', label: 'Checkpoint 1 of 6', percent: 20, done: 1, total: 6 },
      }),
      makeJob({ ...base, progress: { phase: 'muxing', label: 'Muxing', percent: 12 } }),
      makeJob({ ...base, progress: { phase: 'muxing', label: 'Muxing', percent: 4 } }),
      makeJob({ ...base }),
      makeJob({ ...base, progress: { phase: 'muxing', label: 'Muxing', percent: 8 } }),
    ]
    vi.stubGlobal('fetch', syncFetch(sequence))
    const { client, unmount } = renderWithProviders(<SyncPage />, { route: '/sync?job=5' })
    try {
      await settle()
      await settle()
      expect(screen.getByTestId('sync-job-progress')).toHaveTextContent('55%')
      expect(screen.getByTestId('sync-job-progress')).toHaveAttribute('aria-valuenow', '55')

      // A lower same-phase poll (stale or replayed sample) never regresses the bar.
      await settle(1_001)
      expect(screen.getByTestId('sync-job-progress')).toHaveTextContent('55%')
      expect(screen.getByTestId('sync-job-progress')).toHaveAttribute('aria-valuenow', '55')

      // A phase change starts a new bar at the new value.
      await settle(1_001)
      expect(screen.getByTestId('sync-job-progress')).toHaveTextContent('12%')

      // The new phase is monotonic too.
      await settle(1_001)
      expect(screen.getByTestId('sync-job-progress')).toHaveTextContent('12%')

      // Missing progress clears the bar back to the badge/elapsed fallback.
      await settle(1_001)
      expect(screen.queryByTestId('sync-job-progress')).toBeNull()
      expect(screen.getByTestId('sync-job-elapsed')).toBeInTheDocument()

      // A later sample after the clear starts fresh rather than keeping the old high-water mark.
      await settle(1_001)
      expect(screen.getByTestId('sync-job-progress')).toHaveTextContent('8%')
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })

})

describe('Mux Queue card live progress', () => {
  it('renders progress on active cards and leaves waiting states unchanged', async () => {
    const items = [
      queueItem({
        id: 8,
        state: 'muxing',
        can_start: false,
        progress: { phase: 'muxing', label: 'Muxing', percent: 42.5 },
      }),
      queueItem({
        id: 12,
        state: 'analyzing',
        can_start: false,
        progress: { phase: 'analyzing', label: 'Checkpoint 2 of 6', done: 2, total: 6 },
      }),
      queueItem({ id: 7, state: 'ready_for_review', progress: { phase: 'muxing', label: 'Muxing', percent: 50 } }),
      queueItem({ id: 11, state: 'queued', progress: { phase: 'analyzing', label: 'Analysing', percent: 50 } }),
      queueItem({
        id: 9,
        state: 'failed',
        can_start: false,
        progress: { phase: 'muxing', label: 'Muxing', percent: 50 },
      }),
      queueItem({
        id: 10,
        state: 'held',
        can_start: false,
        progress: { phase: 'muxing', label: 'Muxing', percent: 50 },
      }),
      queueItem({
        id: 13,
        state: 'needs_review',
        can_start: false,
        can_hint: true,
        progress: { phase: 'analyzing', label: 'Analysing', percent: 50 },
      }),
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input)
        if (url.includes('/api/sync/queue')) return jsonResponse({ items })
        return jsonResponse({ error: 'unexpected' }, 404)
      }),
    )
    renderWithProviders(<MuxQueuePage />)

    const muxing = within(await screen.findByTestId('mux-row-8')).getByTestId('mux-progress-8')
    expect(muxing).toHaveAttribute('role', 'progressbar')
    expect(muxing).toHaveAttribute('aria-valuenow', '42')
    expect(muxing).toHaveTextContent('Muxing')
    expect(muxing).toHaveTextContent('42%')

    const analyzing = within(screen.getByTestId('mux-row-12')).getByTestId('mux-progress-12')
    expect(analyzing).toHaveTextContent('Checkpoint 2 of 6')
    expect(analyzing).toHaveTextContent('2 of 6')

    for (const id of [7, 11, 9, 10, 13]) {
      expect(within(screen.getByTestId(`mux-row-${id}`)).queryByTestId(`mux-progress-${id}`)).toBeNull()
    }
  })

  it('ticks active elapsed every second and caps a 100 sample at 99', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:10Z'))
    const items = [
      queueItem({
        id: 8,
        state: 'muxing',
        can_start: false,
        updated_at: '2026-12-23T17:00:05Z',
        progress: { phase: 'muxing', label: 'Muxing', percent: 100 },
      }),
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input)
        if (url.includes('/api/sync/queue')) return jsonResponse({ items })
        return jsonResponse({ error: 'unexpected' }, 404)
      }),
    )
    const { client, unmount } = renderWithProviders(<MuxQueuePage />)
    try {
      await settle()
      await settle()
      const row = screen.getByTestId('mux-row-8')
      expect(within(row).getByTestId('mux-progress-8')).toHaveTextContent('99%')
      expect(within(row).getByTestId('mux-progress-8')).toHaveAttribute('aria-valuenow', '99')
      expect(within(row).getByTestId('mux-elapsed-8')).toHaveTextContent('0:05')

      await settle(1_000)
      expect(within(screen.getByTestId('mux-row-8')).getByTestId('mux-elapsed-8')).toHaveTextContent(
        '0:06',
      )
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })
  it('never regresses within a phase, resets on a phase change and clears when absent', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:10Z'))
    const withProgress = (progress?: LiveProgress) => {
      items = [
        queueItem({
          id: 8,
          state: 'muxing',
          can_start: false,
          updated_at: '2026-12-23T17:00:05Z',
          progress,
        }),
      ]
    }
    let items = [
      queueItem({
        id: 8,
        state: 'muxing',
        can_start: false,
        updated_at: '2026-12-23T17:00:05Z',
        progress: { phase: 'muxing', label: 'Muxing', percent: 60 },
      }),
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input)
        if (url.includes('/api/sync/queue')) return jsonResponse({ items })
        return jsonResponse({ error: 'unexpected' }, 404)
      }),
    )
    const { client, unmount } = renderWithProviders(<MuxQueuePage />)
    try {
      await settle()
      await settle()
      expect(within(screen.getByTestId('mux-row-8')).getByTestId('mux-progress-8')).toHaveTextContent('60%')

      withProgress({ phase: 'muxing', label: 'Muxing', percent: 20 })
      await settle(1_001)
      const lower = within(screen.getByTestId('mux-row-8')).getByTestId('mux-progress-8')
      expect(lower).toHaveTextContent('60%')
      expect(lower).toHaveAttribute('aria-valuenow', '60')

      withProgress({ phase: 'analyzing', label: 'Checkpoint 2 of 6', percent: 30, done: 2, total: 6 })
      await settle(1_001)
      expect(within(screen.getByTestId('mux-row-8')).getByTestId('mux-progress-8')).toHaveTextContent('30%')

      withProgress({ phase: 'analyzing', label: 'Checkpoint 1 of 6', percent: 10, done: 1, total: 6 })
      await settle(1_001)
      expect(within(screen.getByTestId('mux-row-8')).getByTestId('mux-progress-8')).toHaveTextContent('30%')

      withProgress(undefined)
      await settle(1_001)
      const cleared = screen.getByTestId('mux-row-8')
      expect(within(cleared).queryByTestId('mux-progress-8')).toBeNull()
      expect(within(cleared).getByTestId('mux-elapsed-8')).toBeInTheDocument()

      withProgress({ phase: 'analyzing', label: 'Analysing', percent: 15 })
      await settle(1_001)
      expect(within(screen.getByTestId('mux-row-8')).getByTestId('mux-progress-8')).toHaveTextContent('15%')
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })

})

describe('Sync Bench generating progress', () => {
  it('renders the generating progress label and percent', async () => {
    vi.stubGlobal(
      'fetch',
      benchFetch({
        status: 202,
        body: {
          state: 'generating',
          progress: {
            phase: 'preview',
            label: 'Encoding preview video',
            percent: 33.3,
            done: 1,
            total: 3,
          },
        },
      }),
    )
    const { client, unmount } = renderWithProviders(<SyncBench job={benchJob} />)
    try {
      const preparing = await screen.findByTestId('sync-bench-preparing-13')
      const bar = within(preparing).getByTestId('sync-bench-progress-13')
      expect(bar).toHaveAttribute('role', 'progressbar')
      expect(bar).toHaveAttribute('aria-valuenow', '33')
      expect(bar).toHaveTextContent('Encoding preview video')
      expect(bar).toHaveTextContent('33%')
      expect(within(preparing).queryByText('Preparing sample…')).toBeNull()
    } finally {
      unmount()
      client.clear()
      vi.unstubAllGlobals()
    }
  })

  it('ignores lower same-phase samples, resets on a phase change and clears when absent', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-23T17:00:10Z'))
    let body: unknown = {
      state: 'generating',
      progress: { phase: 'preview', label: 'Encoding preview video', percent: 66.6 },
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input)
        if (url.includes('/api/sync/jobs/13/preview')) return jsonResponse(body, 202)
        if (url.endsWith('/api/sync/jobs/13/hints')) return jsonResponse({ items: [] })
        return jsonResponse({ error: 'unexpected' }, 404)
      }),
    )
    const { client, unmount } = renderWithProviders(<SyncBench job={benchJob} />)
    try {
      await settle()
      await settle()
      expect(screen.getByTestId('sync-bench-progress-13')).toHaveTextContent('66%')

      body = {
        state: 'generating',
        progress: { phase: 'preview', label: 'Encoding preview video', percent: 20 },
      }
      await settle(1_001)
      const lower = screen.getByTestId('sync-bench-progress-13')
      expect(lower).toHaveTextContent('66%')
      expect(lower).toHaveAttribute('aria-valuenow', '66')

      body = {
        state: 'generating',
        progress: { phase: 'rendering', label: 'Rendering sample', percent: 10 },
      }
      await settle(1_001)
      expect(screen.getByTestId('sync-bench-progress-13')).toHaveTextContent('10%')

      body = {
        state: 'generating',
        progress: { phase: 'rendering', label: 'Rendering sample', percent: 4 },
      }
      await settle(1_001)
      expect(screen.getByTestId('sync-bench-progress-13')).toHaveTextContent('10%')

      body = { state: 'generating' }
      await settle(1_001)
      const preparing = screen.getByTestId('sync-bench-preparing-13')
      expect(within(preparing).queryByTestId('sync-bench-progress-13')).toBeNull()
      expect(preparing).toHaveTextContent('Preparing sample…')

      body = {
        state: 'generating',
        progress: { phase: 'preview', label: 'Encoding preview video', percent: 12 },
      }
      await settle(1_001)
      expect(screen.getByTestId('sync-bench-progress-13')).toHaveTextContent('12%')
    } finally {
      unmount()
      client.clear()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })

  it('keeps the spinner and exact label when generating carries no progress', async () => {
    vi.stubGlobal('fetch', benchFetch({ status: 202, body: { state: 'generating' } }))
    const { client, unmount } = renderWithProviders(<SyncBench job={benchJob} />)
    try {
      const preparing = await screen.findByTestId('sync-bench-preparing-13')
      expect(preparing).toHaveTextContent('Preparing sample…')
      expect(within(preparing).queryByTestId('sync-bench-progress-13')).toBeNull()
    } finally {
      unmount()
      client.clear()
      vi.unstubAllGlobals()
    }
  })

  it('leaves ready and failed bench states unchanged', async () => {
    vi.stubGlobal('fetch', benchFetch({ status: 200, body: manifest }))
    const ready = renderWithProviders(<SyncBench job={benchJob} />)
    try {
      expect(await screen.findByTestId('sync-bench-video-13')).toBeInTheDocument()
      expect(screen.queryByTestId('sync-bench-progress-13')).toBeNull()
      expect(screen.queryByTestId('sync-bench-preparing-13')).toBeNull()
    } finally {
      ready.unmount()
      ready.client.clear()
    }

    vi.stubGlobal('fetch', benchFetch({ status: 409, body: { error: 'ffmpeg exploded' } }))
    const failed = renderWithProviders(<SyncBench job={benchJob} />)
    try {
      expect(await screen.findByTestId('sync-bench-failed-13')).toHaveTextContent('ffmpeg exploded')
      expect(screen.queryByTestId('sync-bench-progress-13')).toBeNull()
    } finally {
      failed.unmount()
      failed.client.clear()
      vi.unstubAllGlobals()
    }
  })
})
