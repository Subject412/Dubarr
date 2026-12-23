import { afterEach, describe, expect, it, vi } from 'vitest'
import { api } from '../lib/api'
import { jsonResponse } from './helpers'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('api.previewManifest', () => {
  it('passes a generating response progress through the client', async () => {
    const progress = {
      phase: 'preview',
      label: 'Encoding preview video',
      percent: 42.5,
      done: 1,
      total: 3,
      updated_at: '2026-12-23T17:00:00Z',
    }
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ state: 'generating', progress }, 202)))

    await expect(api.previewManifest(7, 2)).resolves.toEqual({
      state: 'generating',
      progress,
    })
    expect(vi.mocked(fetch)).toHaveBeenCalledWith(
      '/api/sync/jobs/7/preview?scene=2',
      expect.anything(),
    )
  })

  it('omits progress when a generating response carries none', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse({ state: 'generating' }, 202)))

    await expect(api.previewManifest(7)).resolves.toEqual({ state: 'generating' })
    await expect(api.previewManifest(7)).resolves.not.toHaveProperty('progress')
  })

  it('keeps the ready manifest shape unchanged', async () => {
    const manifest = { source_len_ms: 1000, engine_offset_ms: 0, checkpoints: [] }
    vi.stubGlobal('fetch', vi.fn(async () => jsonResponse(manifest)))

    await expect(api.previewManifest(7)).resolves.toEqual({ state: 'ready', manifest })
  })
})
