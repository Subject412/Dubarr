import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ArrConnectionSection } from '../components/ArrConnections'
import { NumberField } from '../components/SettingsSection'
import { PathField } from '../components/PathPicker'
import { StrategyEditor } from '../components/StrategyEditor'
import { TranscodeRulesEditor } from '../components/TranscodeRulesEditor'
import { VaultNamingSettings } from '../components/VaultNamingSettings'
import { Field, StringListEditor, Toggle } from '../components/ui'
import { settingsFieldTargetId } from '../lib/settings-search'
import { jsonResponse, libraryRootsResponse, renderWithProviders } from '../test/helpers'

function rootOf(container: HTMLElement): HTMLElement {
  const child = container.firstElementChild
  expect(child).not.toBeNull()
  return child as HTMLElement
}

describe('settings search anchors on shared primitives', () => {
  it('emits targetId on Field only when provided', () => {
    const withId = render(
      <Field label="Watch folder" targetId="setting-storage-paths-watch-dir">
        <input aria-label="Watch folder" />
      </Field>,
    )
    expect(rootOf(withId.container)).toHaveAttribute(
      'id',
      'setting-storage-paths-watch-dir',
    )
    withId.unmount()

    const withoutId = render(
      <Field label="Watch folder">
        <input aria-label="Watch folder" />
      </Field>,
    )
    expect(rootOf(withoutId.container)).not.toHaveAttribute('id')
  })

  it('emits targetId on Toggle only when provided', () => {
    const withId = render(
      <Toggle
        label="Compress reference-only tracks"
        checked={false}
        onChange={() => {}}
        targetId="setting-vault-options-compress-references"
      />,
    )
    expect(rootOf(withId.container)).toHaveAttribute(
      'id',
      'setting-vault-options-compress-references',
    )
    withId.unmount()

    const withoutId = render(
      <Toggle label="Compress reference-only tracks" checked={false} onChange={() => {}} />,
    )
    expect(rootOf(withoutId.container)).not.toHaveAttribute('id')
  })

  it('emits targetId on StringListEditor only when provided', () => {
    const props = {
      label: 'Source languages',
      inputLabel: 'Add source language',
      values: ['en'],
      onChange: () => {},
    }
    const withId = render(
      <StringListEditor {...props} targetId="setting-languages-policy-source-languages" />,
    )
    expect(rootOf(withId.container)).toHaveAttribute(
      'id',
      'setting-languages-policy-source-languages',
    )
    withId.unmount()

    const withoutId = render(<StringListEditor {...props} />)
    expect(rootOf(withoutId.container)).not.toHaveAttribute('id')
  })

  it('passes targetId through NumberField and PathField to Field', () => {
    const number = render(
      <NumberField
        label="Max offset"
        value={180}
        onChange={() => {}}
        targetId="setting-sync-defaults-max-offset-sec"
      />,
    )
    expect(rootOf(number.container)).toHaveAttribute(
      'id',
      'setting-sync-defaults-max-offset-sec',
    )
    number.unmount()

    const path = render(
      <PathField
        label="Watch folder"
        value="/media/watch"
        onChange={() => {}}
        targetId="setting-storage-paths-watch-dir"
      />,
    )
    expect(rootOf(path.container)).toHaveAttribute(
      'id',
      'setting-storage-paths-watch-dir',
    )
  })

  it('leaves NumberField and PathField without an id when targetId is absent', () => {
    const number = render(<NumberField label="Max offset" value={180} onChange={() => {}} />)
    expect(rootOf(number.container)).not.toHaveAttribute('id')
    number.unmount()

    const path = render(
      <PathField label="Watch folder" value="/media/watch" onChange={() => {}} />,
    )
    expect(rootOf(path.container)).not.toHaveAttribute('id')
  })
})

describe('settings search anchors on hand-written cards', () => {
  it('renders VaultNamingSettings anchors from the shared helper', () => {
    render(
      <VaultNamingSettings
        value={{
          movie_template: '{Title} ({Year})',
          episode_template: '{Title} - S{Season:00}E{Episode:00}',
        }}
        onChange={() => {}}
      />,
    )

    for (const id of ['vault.naming.preset', 'vault.naming.movie_template', 'vault.naming.episode_template']) {
      expect(document.getElementById(settingsFieldTargetId(id))).not.toBeNull()
    }
    expect(
      document
        .getElementById(settingsFieldTargetId('vault.naming.preset'))
        ?.contains(screen.getByLabelText('Naming style')),
    ).toBe(true)
  })

  it('renders StrategyEditor anchors for preset, techniques and piecewise', () => {
    render(
      <StrategyEditor
        draft={{
          preset: 'custom',
          techniques: [
            {
              id: 'waveform',
              enabled: true,
              when: 'always',
              min_confidence: 0.1,
              min_match_z: 5,
              z_gate: true,
            },
          ],
          piecewise: {
            enabled: false,
            step_sec: 45,
            window_sec: 60,
            split_penalty_ms: 250,
            min_segment_sec: 120,
            max_segments: 12,
          },
        }}
        update={() => {}}
      />,
    )

    expect(document.getElementById(settingsFieldTargetId('sync.strategy.preset'))).not.toBeNull()
    expect(document.getElementById(settingsFieldTargetId('sync.strategy.techniques'))).not.toBeNull()
    expect(document.getElementById(settingsFieldTargetId('sync.strategy.piecewise'))).toBe(
      screen.getByTestId('strategy-piecewise'),
    )
    expect(
      document.getElementById(settingsFieldTargetId('sync.strategy.piecewise.enabled')),
    ).not.toBeNull()
  })

  it('renders the always-present Transcode Rules block anchor with zero rules', () => {
    render(<TranscodeRulesEditor value={{ rules: [] }} onChange={() => {}} />)

    const block = document.getElementById(settingsFieldTargetId('audio.options.rules'))
    expect(block).not.toBeNull()
    expect(block).toHaveTextContent('Transcode Rules')
    expect(block).toHaveTextContent('Add rule')
  })

  it('renders Arr connection and options anchors', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL) => {
        const url = String(input)
        if (url.includes('/api/settings/arr')) return jsonResponse({ instances: [] })
        if (url.includes('/api/library/roots')) return jsonResponse(libraryRootsResponse())
        return jsonResponse({ error: 'unexpected' }, 404)
      }),
    )

    renderWithProviders(
      <ArrConnectionSection
        kind="radarr"
        optionsKey="arr.radarr.options"
        optionsValue={{ poll_interval_sec: 300, hide_unmonitored_movies: true }}
      />,
      { route: '/settings?section=arr.radarr' },
    )

    expect(screen.getByRole('heading', { level: 2, name: 'Radarr' })).toBeInTheDocument()
    for (const id of [
      'arr.radarr.base_url',
      'arr.radarr.api_key',
      'arr.radarr.enabled',
      'arr.radarr.options.poll_interval_sec',
      'arr.radarr.options.hide_unmonitored_movies',
    ]) {
      expect(document.getElementById(settingsFieldTargetId(id))).not.toBeNull()
    }
  })
})
