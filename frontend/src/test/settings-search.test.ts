import { describe, expect, it } from 'vitest'
import {
  findSettingsSearchEntry,
  searchSettings,
  SETTINGS_HIGHLIGHT_CLASS,
  SETTINGS_HIGHLIGHT_MS,
  SETTINGS_SEARCH_ENTRIES,
  settingsFieldTargetId,
  settingsSearchTargetId,
  type SettingsSearchEntry,
} from '../lib/settings-search'
import { SETTINGS_SECTIONS, settingsSectionId } from '../lib/settings-sections'

/** Every field/action entry in the plan's registry table, in card render order. */
const EXPECTED_FIELD_IDS = [
  'general.theme',
  'general.color_mode',
  'general.backdrop',
  'general.motion',
  'general.reset',
  'storage.paths.watch_dir',
  'storage.paths.vault_dir',
  'storage.paths.work_dir',
  'vault.naming.preset',
  'vault.naming.movie_template',
  'vault.naming.episode_template',
  'vault.options.compress_references',
  'vault.options.reference_compression',
  'vault.options.language_backfill',
  'languages.policy.source_languages',
  'languages.policy.target_languages',
  'languages.policy.reference_languages',
  'languages.policy.prefer_original_language',
  'sync.defaults.max_offset_sec',
  'sync.defaults.checkpoint_window_sec',
  'sync.defaults.analysis_source',
  'sync.defaults.parallel_checkpoints',
  'sync.defaults.checkpoint_positions_pct',
  'sync.strategy.preset',
  'sync.strategy.techniques',
  'sync.strategy.piecewise.enabled',
  'sync.strategy.piecewise.step_sec',
  'sync.strategy.piecewise.window_sec',
  'sync.strategy.piecewise.split_penalty_ms',
  'sync.strategy.piecewise.min_segment_sec',
  'sync.strategy.piecewise.max_segments',
  'mux.options.output_mode',
  'storage.paths.output_dir',
  'audio.options.rules',
  'audio.options.enabled',
  'audio.options.when_source_codecs',
  'audio.options.when_source_codec_regex',
  'audio.options.when_min_bitrate_bps',
  'audio.options.when_max_bitrate_bps',
  'audio.options.when_channel_count',
  'audio.options.when_channel_layout',
  'audio.options.when_sample_rate',
  'audio.options.when_lang_iso2',
  'audio.options.when_variant',
  'audio.options.then_codec',
  'audio.options.then_bitrate_bps',
  'audio.options.then_channels',
  'audio.options.then_channel_layout',
  'audio.options.then_sample_rate',
  'target.tag_filter.source_mode',
  'target.tag_filter.required_arr_tags',
  'target.tag_filter.excluded_arr_tags',
  'target.tag_filter.root_folder_paths',
  'target.tag_filter.required_filename_tags',
  'target.tag_filter.excluded_filename_tags',
  'target.tag_filter.tag_match_mode',
  'target.tag_filter.tag_case_sensitive',
  'watch.options.scan_interval_sec',
  'watch.options.stability_check_interval_sec',
  'arr.radarr.base_url',
  'arr.radarr.api_key',
  'arr.radarr.enabled',
  'arr.radarr.options.poll_interval_sec',
  'arr.radarr.options.hide_unmonitored_movies',
  'arr.sonarr.base_url',
  'arr.sonarr.api_key',
  'arr.sonarr.enabled',
  'arr.sonarr.options.poll_interval_sec',
  'arr.sonarr.options.hide_unmonitored_episodes',
  'security.options.allow_force_tag_override',
  'security.options.trusted_proxies',
]

function entryById(id: string): SettingsSearchEntry {
  const entry = findSettingsSearchEntry(id)
  if (!entry) throw new Error(`missing registry entry: ${id}`)
  return entry
}

function resultIds(query: string): string[] {
  return searchSettings(query).map((entry) => entry.id)
}

describe('settings search registry', () => {
  it('has exactly one section entry per SETTINGS_SECTIONS key, in registry order', () => {
    const sectionEntries = SETTINGS_SEARCH_ENTRIES.filter((entry) => entry.kind === 'section')
    expect(sectionEntries.map((entry) => entry.section)).toEqual(
      SETTINGS_SECTIONS.map((section) => section.key),
    )
    expect(sectionEntries.map((entry) => entry.id)).toEqual(
      SETTINGS_SECTIONS.map((section) => `section:${section.key}`),
    )
    expect(sectionEntries.map((entry) => entry.label)).toEqual(
      SETTINGS_SECTIONS.map((section) => section.title),
    )
    expect(SETTINGS_SEARCH_ENTRIES.slice(0, sectionEntries.length)).toEqual(sectionEntries)
  })

  it('registers General first with its field/action entries and labels', () => {
    expect(SETTINGS_SECTIONS[0].key).toBe('general')
    expect(entryById('section:general').label).toBe('General')
    expect(SETTINGS_SEARCH_ENTRIES.filter((entry) => entry.section === 'general').map((entry) => [entry.id, entry.label, entry.kind])).toEqual([
      ['section:general', 'General', 'section'],
      ['general.theme', 'Theme', 'field'],
      ['general.color_mode', 'Color mode', 'field'],
      ['general.backdrop', 'Backdrop art', 'field'],
      ['general.motion', 'Motion', 'field'],
      ['general.reset', 'Reset appearance', 'field'],
    ])
  })

  it('keeps every entry id unique and every section a rendered card key', () => {
    const ids = SETTINGS_SEARCH_ENTRIES.map((entry) => entry.id)
    expect(new Set(ids).size).toBe(ids.length)

    const cardKeys = new Set<string>(SETTINGS_SECTIONS.map((section) => section.key))
    for (const entry of SETTINGS_SEARCH_ENTRIES) {
      expect(cardKeys.has(entry.section), `${entry.id} → ${entry.section}`).toBe(true)
    }
    // The retired *arr options keys are not card keys; their fields live under the product card.
    expect(cardKeys.has('arr.radarr.options')).toBe(false)
    expect(cardKeys.has('arr.sonarr.options')).toBe(false)
  })

  it('registers every field/action entry from the plan table in deterministic order', () => {
    const fieldEntries = SETTINGS_SEARCH_ENTRIES.filter((entry) => entry.kind === 'field')
    expect(fieldEntries.map((entry) => entry.id)).toEqual(EXPECTED_FIELD_IDS)
    for (const entry of SETTINGS_SEARCH_ENTRIES) {
      expect(entry.label.length).toBeGreaterThan(0)
      expect(entry.keywords.length).toBeGreaterThan(0)
    }
  })

  it('stores arr options fields under their product card and marks the polling group', () => {
    for (const kind of ['radarr', 'sonarr'] as const) {
      expect(entryById(`arr.${kind}.options.poll_interval_sec`).section).toBe(`arr.${kind}`)
      const hide = entryById(
        `arr.${kind}.options.hide_unmonitored_${kind === 'radarr' ? 'movies' : 'episodes'}`,
      )
      expect(hide.section).toBe(`arr.${kind}`)
      expect(hide.group).toBe('Polling & visibility')
    }
  })

  it('exposes the highlight timing and class constants', () => {
    expect(SETTINGS_HIGHLIGHT_MS).toBe(5000)
    expect(SETTINGS_HIGHLIGHT_CLASS).toBe('settings-target-highlight')
  })
})

describe('settings search target ids', () => {
  it('derives field target ids with punctuation collapsed', () => {
    expect(settingsFieldTargetId('storage.paths.watch_dir')).toBe(
      'setting-storage-paths-watch-dir',
    )
    expect(settingsFieldTargetId('arr.radarr.options.poll_interval_sec')).toBe(
      'setting-arr-radarr-options-poll-interval-sec',
    )
    expect(settingsFieldTargetId('A.b:C__D')).toBe('setting-a-b-c-d')
  })

  it('targets section cards for section entries and field ids for field entries', () => {
    for (const section of SETTINGS_SECTIONS) {
      expect(settingsSearchTargetId(entryById(`section:${section.key}`))).toBe(
        settingsSectionId(section.key),
      )
    }
    expect(settingsSearchTargetId(entryById('storage.paths.watch_dir'))).toBe(
      'setting-storage-paths-watch-dir',
    )
    expect(settingsSearchTargetId(entryById('general.theme'))).toBe('setting-general-theme')
    expect(settingsSearchTargetId(entryById('general.color_mode'))).toBe(
      'setting-general-color-mode',
    )
    expect(settingsSearchTargetId(entryById('general.backdrop'))).toBe('setting-general-backdrop')
    expect(settingsSearchTargetId(entryById('general.motion'))).toBe('setting-general-motion')
    expect(settingsSearchTargetId(entryById('general.reset'))).toBe('setting-general-reset')
    // The mux output folder uses the canonical storage key, despite living on the Mux card.
    const outputDir = entryById('storage.paths.output_dir')
    expect(outputDir.section).toBe('mux.options')
    expect(settingsSearchTargetId(outputDir)).toBe('setting-storage-paths-output-dir')
  })

  it('routes shared block targets through targetId overrides', () => {
    const piecewiseBlock = settingsFieldTargetId('sync.strategy.piecewise')
    for (const id of [
      'sync.strategy.piecewise.step_sec',
      'sync.strategy.piecewise.window_sec',
      'sync.strategy.piecewise.split_penalty_ms',
      'sync.strategy.piecewise.min_segment_sec',
      'sync.strategy.piecewise.max_segments',
    ]) {
      expect(entryById(id).targetId).toBe(piecewiseBlock)
      expect(settingsSearchTargetId(entryById(id))).toBe(piecewiseBlock)
    }

    const rulesBlock = settingsFieldTargetId('audio.options.rules')
    const ruleFields = SETTINGS_SEARCH_ENTRIES.filter(
      (entry) => entry.kind === 'field' && entry.id.startsWith('audio.options.'),
    )
    expect(ruleFields.length).toBeGreaterThan(1)
    for (const entry of ruleFields) {
      expect(settingsSearchTargetId(entry)).toBe(rulesBlock)
    }
  })
})

describe('findSettingsSearchEntry', () => {
  it('resolves known ids and ignores unknown or null ids', () => {
    expect(findSettingsSearchEntry('storage.paths.watch_dir')?.label).toBe('Watch folder')
    expect(findSettingsSearchEntry('section:sync.strategy')?.label).toBe('Matching techniques')
    expect(findSettingsSearchEntry('nope')).toBeUndefined()
    expect(findSettingsSearchEntry(null)).toBeUndefined()
  })
})

describe('searchSettings', () => {
  it('returns nothing for an empty or whitespace-only query', () => {
    expect(searchSettings('')).toEqual([])
    expect(searchSettings('   \t ')).toEqual([])
  })

  it('trims, lower-cases and folds diacritics', () => {
    expect(resultIds('  WATCH   FOLDER  ')[0]).toBe('storage.paths.watch_dir')
    expect(resultIds('audío').length).toBeGreaterThan(0)
    expect(resultIds('sónarr')).toContain('arr.sonarr.api_key')
    expect(resultIds('sónarr')).toContain('section:arr.sonarr')
  })

  it('requires every token to match (AND)', () => {
    expect(resultIds('watch folder')[0]).toBe('storage.paths.watch_dir')
    expect(resultIds('watch zzz')).toEqual([])
  })

  it('ranks label matches above section/keyword-only matches', () => {
    const baseUrls = searchSettings('base url')
    expect(baseUrls.slice(0, 2).map((entry) => entry.id)).toEqual([
      'arr.radarr.base_url',
      'arr.sonarr.base_url',
    ])

    const apiKeyIds = resultIds('api')
    expect(apiKeyIds.slice(0, 2)).toEqual(['arr.radarr.api_key', 'arr.sonarr.api_key'])
    expect(apiKeyIds.indexOf('arr.radarr.api_key')).toBeLessThan(apiKeyIds.indexOf('section:arr.radarr'))

    const offsetIds = resultIds('offset')
    expect(offsetIds.indexOf('sync.defaults.max_offset_sec')).toBeLessThan(
      offsetIds.indexOf('section:sync.defaults'),
    )
  })

  it('keeps registry order for ties', () => {
    // Both labels start with "watch"; the section entry precedes field entries in the registry.
    expect(resultIds('watch').slice(0, 2)).toEqual([
      'section:watch.options',
      'storage.paths.watch_dir',
    ])
    expect(resultIds('transcode')).toEqual(resultIds('transcode'))
  })

  it('matches General appearance keywords and entries', () => {
    for (const query of [
      'theme',
      'appearance',
      'color mode',
      'dark mode',
      'backdrop',
      'motion',
      'reduced motion',
      'reset appearance',
      'hifi',
      'nocturne',
      'ledger',
    ]) {
      const ids = resultIds(query)
      expect(ids, query).toContain('section:general')
    }
    expect(resultIds('theme')[0]).toBe('general.theme')
    expect(resultIds('backdrop')[0]).toBe('general.backdrop')
    expect(resultIds('motion')[0]).toBe('general.motion')
    expect(resultIds('reset appearance')[0]).toBe('general.reset')
    expect(resultIds('dark mode')).toContain('general.color_mode')
  })

  it('matches synthetic keywords and current UI terms', () => {
    expect(resultIds('dropzone')).toContain('storage.paths.watch_dir')
    expect(resultIds('dropzone')).toContain('section:watch.options')
    expect(resultIds('matching techniques')).toContain('section:sync.strategy')
    expect(resultIds('cut')[0]).toBe('sync.strategy.piecewise.enabled')
    expect(resultIds('cut')).toContain('sync.strategy.techniques')
    expect(resultIds('bitrate')).toContain('audio.options.rules')
    expect(resultIds('bitrate')).toContain('audio.options.when_min_bitrate_bps')
    expect(resultIds('opus')).toContain('vault.options.compress_references')
    expect(resultIds('x-forwarded-for')).toContain('security.options.trusted_proxies')
  })

  it('matches section/group titles and sub-group context', () => {
    const radarr = searchSettings('radarr')
    expect(radarr[0].id).toBe('section:arr.radarr')
    const radarrBaseUrl = radarr.findIndex((entry) => entry.id === 'arr.radarr.base_url')
    expect(radarrBaseUrl).toBeGreaterThanOrEqual(0)

    const polling = resultIds('polling visibility')
    expect(polling).toContain('arr.radarr.options.hide_unmonitored_movies')
    expect(polling).toContain('arr.sonarr.options.hide_unmonitored_episodes')

    const storage = searchSettings('storage paths')
    expect(storage[0].id).toBe('section:storage.paths')
    expect(storage.map((entry) => entry.id)).toContain('storage.paths.watch_dir')
  })

  it('returns duplicate labels from both sections with their own context', () => {
    const baseUrls = searchSettings('base url').filter((entry) => entry.label === 'Base URL')
    expect(baseUrls.map((entry) => [entry.id, entry.section])).toEqual([
      ['arr.radarr.base_url', 'arr.radarr'],
      ['arr.sonarr.base_url', 'arr.sonarr'],
    ])

    const polls = searchSettings('poll interval').filter(
      (entry) => entry.label === 'Poll interval (s)',
    )
    expect(polls.map((entry) => entry.id)).toEqual([
      'arr.radarr.options.poll_interval_sec',
      'arr.sonarr.options.poll_interval_sec',
    ])
  })

  it('caps results at 12', () => {
    const results = searchSettings('transcode')
    expect(results).toHaveLength(12)
    expect(results.every((entry) => entry.id.includes('audio.options'))).toBe(true)
  })
})
