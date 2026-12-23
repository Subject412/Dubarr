import {
  SETTINGS_GROUPS,
  SETTINGS_SECTIONS,
  settingsSection,
  settingsSectionId,
  type SettingsSectionKey,
} from './settings-sections'

/**
 * Search metadata for the Settings page. This registry is the canonical list of
 * operator-facing cards, fields and actions: the Settings page renders from
 * `SETTINGS_SECTIONS`, while this module maps each visible label and synonym to
 * the card the suggestion navigates to and the DOM target it highlights.
 */

export type SettingsSearchEntry = {
  /** Stable, unique id. Section entries: `section:<sectionKey>`. */
  id: string
  label: string
  /** Card section the suggestion navigates to (canonical SettingsSectionKey). */
  section: SettingsSectionKey
  /** Optional sub-heading inside a hand-written card, e.g. "Polling & visibility". */
  group?: string
  /** Synonyms, key names, domain words; matched but not necessarily displayed. */
  keywords: readonly string[]
  kind: 'section' | 'field'
  /** Optional override for the DOM id to highlight/scroll (default derived). */
  targetId?: string
}

export const SETTINGS_HIGHLIGHT_MS = 5000
export const SETTINGS_HIGHLIGHT_CLASS = 'settings-target-highlight'

/** Stable DOM id for a field/action entry: `setting-` + id with punctuation collapsed. */
export function settingsFieldTargetId(entryId: string): string {
  return `setting-${entryId.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`
}

/** The DOM id a suggestion scrolls to and highlights. */
export function settingsSearchTargetId(entry: SettingsSearchEntry): string {
  if (entry.kind === 'section') return settingsSectionId(entry.section)
  return entry.targetId ?? settingsFieldTargetId(entry.id)
}

type CardSectionKey = (typeof SETTINGS_SECTIONS)[number]['key']

const SECTION_KEYWORDS: Record<CardSectionKey, readonly string[]> = {
  general: [
    'theme',
    'appearance',
    'color mode',
    'light',
    'dark',
    'dark mode',
    'system',
    'backdrop',
    'art',
    'subtle',
    'off',
    'motion',
    'reduced',
    'animation',
    'reset',
    'hifi',
    'nocturne',
    'ledger',
  ],
  'storage.paths': [
    'storage',
    'paths',
    'watch folder',
    'audio vault',
    'temp folder',
    'directories',
    'folders',
    'filesystem',
  ],
  'vault.naming': [
    'vault',
    'naming',
    'file name',
    'template',
    'rename',
    'movie',
    'episode',
    'organization',
    'arr style',
  ],
  'vault.options': [
    'vault',
    'options',
    'compress',
    'compression',
    'reference',
    'opus',
    'language tags',
    'backfill',
    'import',
  ],
  'languages.policy': [
    'languages',
    'policy',
    'source',
    'target',
    'reference',
    'original',
    'time align',
    'dubs',
  ],
  'sync.defaults': [
    'sync',
    'defaults',
    'offset',
    'search',
    'bounds',
    'sampling',
    'window',
    'checkpoints',
    'parallel',
  ],
  'sync.strategy': [
    'matching techniques',
    'matching',
    'strategy',
    'techniques',
    'waveform',
    'mfcc',
    'piecewise',
    'cut',
    'inserted scene',
    'steps',
    'confidence',
  ],
  'mux.options': ['mux', 'options', 'output mode', 'separate', 'replace', 'muxing', 'side effects'],
  'audio.options': [
    'audio transcoding',
    'audio',
    'transcoding',
    'transcode',
    'rules',
    're-encode',
    'codec',
    'bitrate',
  ],
  'target.tag_filter': [
    'target selection',
    'target',
    'tags',
    'tag filter',
    'processing gate',
    'filename tags',
    'arr tags',
    'root folders',
    'gate',
  ],
  'watch.options': [
    'watch',
    'options',
    'scan',
    'scanner cadence',
    'cadence',
    'stability',
    'incoming',
    'dropzone',
    'interval',
  ],
  'arr.radarr': [
    'radarr',
    'connection',
    'api',
    'movies',
    'polling',
    'root folders',
    'arr',
  ],
  'arr.sonarr': [
    'sonarr',
    'connection',
    'api',
    'series',
    'episodes',
    'polling',
    'root folders',
    'arr',
  ],
  'security.options': [
    'security',
    'options',
    'force tag override',
    'trusted proxies',
    'proxy',
    'login throttle',
    'x-forwarded-for',
    'safety',
  ],
}

const PIECEWISE_BLOCK_TARGET_ID = settingsFieldTargetId('sync.strategy.piecewise')
const RULES_BLOCK_TARGET_ID = settingsFieldTargetId('audio.options.rules')

type SettingsSearchFieldSeed = Omit<SettingsSearchEntry, 'kind'>

const FIELD_ENTRIES: readonly SettingsSearchFieldSeed[] = [
  // General — client-only appearance (per-browser)
  {
    id: 'general.theme',
    label: 'Theme',
    section: 'general',
    keywords: ['theme', 'family', 'hifi', 'nocturne', 'ledger', 'appearance', 'skin', 'style'],
  },
  {
    id: 'general.color_mode',
    label: 'Color mode',
    section: 'general',
    keywords: [
      'color mode',
      'colour mode',
      'light mode',
      'dark mode',
      'light',
      'dark',
      'system',
      'theme',
      'appearance',
    ],
  },
  {
    id: 'general.backdrop',
    label: 'Backdrop art',
    section: 'general',
    keywords: ['backdrop', 'art', 'background', 'full', 'subtle', 'off', 'decoration', 'appearance'],
  },
  {
    id: 'general.motion',
    label: 'Motion',
    section: 'general',
    keywords: ['motion', 'animation', 'full', 'reduced', 'reduce motion', 'appearance'],
  },
  {
    id: 'general.reset',
    label: 'Reset appearance',
    section: 'general',
    keywords: ['reset', 'restore', 'defaults', 'appearance', 'theme', 'hifi', 'light'],
  },

  // Storage & paths
  {
    id: 'storage.paths.watch_dir',
    label: 'Watch folder',
    section: 'storage.paths',
    keywords: ['watch', 'watch_dir', 'dropzone', 'incoming', 'source folder', 'ingest', 'scanner'],
  },
  {
    id: 'storage.paths.vault_dir',
    label: 'Audio Vault',
    section: 'storage.paths',
    keywords: ['vault', 'vault_dir', 'archive', 'audio library', 'destination', 'storage'],
  },
  {
    id: 'storage.paths.work_dir',
    label: 'Temp folder',
    section: 'storage.paths',
    keywords: ['temp', 'temp folder', 'work dir', 'work_dir', 'scratch', 'staging', 'temporary'],
  },

  // Vault & languages
  {
    id: 'vault.naming.preset',
    label: 'Naming style',
    section: 'vault.naming',
    keywords: ['preset', 'arr style', 'title and year', 'full', 'template', 'naming'],
  },
  {
    id: 'vault.naming.movie_template',
    label: 'Movie file name',
    section: 'vault.naming',
    keywords: ['pattern', 'tokens', 'rename', 'movie', 'template', 'file name'],
  },
  {
    id: 'vault.naming.episode_template',
    label: 'Episode file name',
    section: 'vault.naming',
    keywords: ['pattern', 'tokens', 'season', 'episode', 'rename', 'template', 'file name'],
  },
  {
    id: 'vault.options.compress_references',
    label: 'Compress reference-only tracks',
    section: 'vault.options',
    keywords: ['opus', 'reference', 'reference-only', 'compression', 'import', 'compress references'],
  },
  {
    id: 'vault.options.reference_compression',
    label: 'Compress existing references',
    section: 'vault.options',
    keywords: [
      'action',
      'archived reference',
      'opus',
      'preview',
      'existing tracks',
      'compress references',
    ],
  },
  {
    id: 'vault.options.language_backfill',
    label: 'Write language tags',
    section: 'vault.options',
    keywords: ['action', 'backfill', 'tags', 'older tracks', 'preview', 'language tags'],
  },
  {
    id: 'languages.policy.source_languages',
    label: 'Source languages',
    section: 'languages.policy',
    keywords: ['source', 'languages', 'allowed', 'source audio', 'policy'],
  },
  {
    id: 'languages.policy.target_languages',
    label: 'Target languages',
    section: 'languages.policy',
    keywords: ['target', 'languages', 'dub', 'added', 'missing', 'policy'],
  },
  {
    id: 'languages.policy.reference_languages',
    label: 'Reference languages',
    section: 'languages.policy',
    keywords: ['reference', 'languages', 'time align', 'align', 'policy'],
  },
  {
    id: 'languages.policy.prefer_original_language',
    label: 'Prefer original language as reference',
    section: 'languages.policy',
    keywords: ['original', 'reference', 'prefer', 'language', 'time align'],
  },

  // Sync & mux — defaults
  {
    id: 'sync.defaults.max_offset_sec',
    label: 'Max offset',
    section: 'sync.defaults',
    keywords: ['max offset', 'search bound', 'seconds', 'offset', 'search', 'bound', 'range'],
  },
  {
    id: 'sync.defaults.checkpoint_window_sec',
    label: 'Checkpoint window',
    section: 'sync.defaults',
    keywords: ['analysis window', 'seconds', 'checkpoint', 'window', 'sampling', 'sample'],
  },
  {
    id: 'sync.defaults.analysis_source',
    label: 'Analysis source',
    section: 'sync.defaults',
    keywords: ['windows', 'full decode', 'full', 'analysis', 'decode', 'sampling'],
  },
  {
    id: 'sync.defaults.parallel_checkpoints',
    label: 'Parallel checkpoints',
    section: 'sync.defaults',
    keywords: ['workers', 'concurrency', 'parallel', 'checkpoints', 'threads'],
  },
  {
    id: 'sync.defaults.checkpoint_positions_pct',
    label: 'Checkpoint positions',
    section: 'sync.defaults',
    keywords: ['preset positions', 'read-only summary', 'positions', 'percent', 'checkpoints', 'sampling'],
  },

  // Sync & mux — matching techniques
  {
    id: 'sync.strategy.preset',
    label: 'Starting point',
    section: 'sync.strategy',
    keywords: ['preset', 'maximum accuracy', 'fast', 'balanced', 'custom', 'strategy'],
  },
  {
    id: 'sync.strategy.techniques',
    label: 'Matching steps',
    section: 'sync.strategy',
    keywords: [
      'techniques',
      'waveform',
      'mfcc',
      'step method',
      'when it runs',
      'confidence',
      'min_confidence',
      'sigma',
      'match z',
      'advanced',
      'matching',
      'steps',
      'peak',
      'cut',
      'inserted scene',
    ],
  },
  {
    id: 'sync.strategy.piecewise.enabled',
    label: 'Handle films with a cut or an inserted scene',
    section: 'sync.strategy',
    keywords: ['cut', 'inserted scene', 'piecewise', 'segmentation', 'films', 'advanced', 'split'],
  },
  {
    id: 'sync.strategy.piecewise.step_sec',
    label: 'Check every (seconds)',
    section: 'sync.strategy',
    keywords: ['check every', 'seconds', 'piecewise', 'step', 'interval', 'segmentation'],
    targetId: PIECEWISE_BLOCK_TARGET_ID,
  },
  {
    id: 'sync.strategy.piecewise.window_sec',
    label: 'Sample length (seconds)',
    section: 'sync.strategy',
    keywords: ['sample length', 'seconds', 'piecewise', 'window', 'segmentation'],
    targetId: PIECEWISE_BLOCK_TARGET_ID,
  },
  {
    id: 'sync.strategy.piecewise.split_penalty_ms',
    label: 'Evidence needed for another segment',
    section: 'sync.strategy',
    keywords: ['evidence', 'segment', 'split penalty', 'piecewise', 'milliseconds', 'ms'],
    targetId: PIECEWISE_BLOCK_TARGET_ID,
  },
  {
    id: 'sync.strategy.piecewise.min_segment_sec',
    label: 'Shortest segment (seconds)',
    section: 'sync.strategy',
    keywords: ['shortest segment', 'seconds', 'minimum', 'piecewise', 'segmentation'],
    targetId: PIECEWISE_BLOCK_TARGET_ID,
  },
  {
    id: 'sync.strategy.piecewise.max_segments',
    label: 'At most how many segments',
    section: 'sync.strategy',
    keywords: ['segments', 'maximum', 'max segments', 'piecewise', 'count'],
    targetId: PIECEWISE_BLOCK_TARGET_ID,
  },

  // Sync & mux — mux options
  {
    id: 'mux.options.output_mode',
    label: 'Output mode',
    section: 'mux.options',
    keywords: ['replace', 'separate', 'mux mode', 'output', 'mode', 'in place'],
  },
  {
    id: 'storage.paths.output_dir',
    label: 'Mux output folder',
    section: 'mux.options',
    keywords: ['output folder', 'output_dir', 'separate', 'mux', 'destination', 'folder'],
  },

  // Sync & mux — audio transcoding
  {
    id: 'audio.options.rules',
    label: 'Transcode Rules',
    section: 'audio.options',
    keywords: ['rules', 'transcode', 're-encode', 'codec', 'bitrate', 'audio', 'encode', 'transcoding'],
  },
  {
    id: 'audio.options.enabled',
    label: 'Rule enabled',
    section: 'audio.options',
    keywords: ['enabled', 'enable', 'disable', 'toggle', 'rule', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_source_codecs',
    label: 'Source codecs',
    section: 'audio.options',
    keywords: ['source codecs', 'condition', 'when', 'codec', 'transcode', 'rules'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_source_codec_regex',
    label: 'Source codec regex',
    section: 'audio.options',
    keywords: ['regex', 'pattern', 'source codec', 'condition', 'when', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_min_bitrate_bps',
    label: 'Minimum bitrate',
    section: 'audio.options',
    keywords: ['min bitrate', 'minimum', 'bitrate', 'bps', 'condition', 'when', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_max_bitrate_bps',
    label: 'Maximum bitrate',
    section: 'audio.options',
    keywords: ['max bitrate', 'maximum', 'bitrate', 'bps', 'condition', 'when', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_channel_count',
    label: 'Channel count',
    section: 'audio.options',
    keywords: ['channels', 'count', 'condition', 'when', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_channel_layout',
    label: 'Channel layout',
    section: 'audio.options',
    keywords: ['layout', 'channels', 'condition', 'when', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_sample_rate',
    label: 'Sample rate',
    section: 'audio.options',
    keywords: ['sample rate', 'hz', 'condition', 'when', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_lang_iso2',
    label: 'Language code',
    section: 'audio.options',
    keywords: ['lang', 'iso2', 'language', 'condition', 'when', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.when_variant',
    label: 'Variant',
    section: 'audio.options',
    keywords: ['variant', 'condition', 'when', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.then_codec',
    label: 'Output codec',
    section: 'audio.options',
    keywords: ['opus', 'aac', 'flac', 'pcm', 'codec', 'action', 'then', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.then_bitrate_bps',
    label: 'Bitrate',
    section: 'audio.options',
    keywords: ['bitrate', 'bps', 'output', 'action', 'then', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.then_channels',
    label: 'Output channels',
    section: 'audio.options',
    keywords: ['channels', 'output', 'action', 'then', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.then_channel_layout',
    label: 'Output layout',
    section: 'audio.options',
    keywords: ['layout', 'channel layout', 'output', 'action', 'then', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },
  {
    id: 'audio.options.then_sample_rate',
    label: 'Output sample rate',
    section: 'audio.options',
    keywords: ['sample rate', 'hz', 'output', 'action', 'then', 'transcode'],
    targetId: RULES_BLOCK_TARGET_ID,
  },

  // Sync & mux — target selection
  {
    id: 'target.tag_filter.source_mode',
    label: 'Tag source',
    section: 'target.tag_filter',
    keywords: ['filename tags', 'arr metadata', 'both', 'source', 'tag source', 'gate', 'mode'],
  },
  {
    id: 'target.tag_filter.required_arr_tags',
    label: 'Required *arr tags',
    section: 'target.tag_filter',
    keywords: ['required', 'arr tags', 'radarr', 'sonarr', 'tags', 'gate'],
  },
  {
    id: 'target.tag_filter.excluded_arr_tags',
    label: 'Excluded *arr tags',
    section: 'target.tag_filter',
    keywords: ['excluded', 'arr tags', 'radarr', 'sonarr', 'tags', 'gate'],
  },
  {
    id: 'target.tag_filter.root_folder_paths',
    label: 'Root folders',
    section: 'target.tag_filter',
    keywords: ['root folder', 'folders', 'paths', 'radarr', 'sonarr', 'allowlist', 'gate'],
  },
  {
    id: 'target.tag_filter.required_filename_tags',
    label: 'Required filename tags',
    section: 'target.tag_filter',
    keywords: ['required', 'filename tags', 'tags', 'filename', 'gate'],
  },
  {
    id: 'target.tag_filter.excluded_filename_tags',
    label: 'Excluded filename tags',
    section: 'target.tag_filter',
    keywords: ['excluded', 'filename tags', 'tags', 'filename', 'gate'],
  },
  {
    id: 'target.tag_filter.tag_match_mode',
    label: 'Tag match mode',
    section: 'target.tag_filter',
    keywords: ['any', 'all', 'regex', 'match mode', 'tags', 'gate'],
  },
  {
    id: 'target.tag_filter.tag_case_sensitive',
    label: 'Case sensitive',
    section: 'target.tag_filter',
    keywords: ['case', 'case sensitive', 'sensitive', 'tags', 'gate'],
  },

  // Sync & mux — watch options
  {
    id: 'watch.options.scan_interval_sec',
    label: 'Scan interval',
    section: 'watch.options',
    keywords: ['scanner cadence', 'cadence', 'seconds', 'scan', 'interval', 'watch', 'poll'],
  },
  {
    id: 'watch.options.stability_check_interval_sec',
    label: 'Stability check interval',
    section: 'watch.options',
    keywords: ['size check', 'stability', 'check', 'seconds', 'interval', 'watch', 'stable'],
  },

  // Connections & security — Radarr
  {
    id: 'arr.radarr.base_url',
    label: 'Base URL',
    section: 'arr.radarr',
    keywords: ['url', 'address', 'host', 'endpoint', 'radarr', 'connection'],
  },
  {
    id: 'arr.radarr.api_key',
    label: 'API Key',
    section: 'arr.radarr',
    keywords: ['key', 'token', 'secret', 'api', 'radarr', 'connection'],
  },
  {
    id: 'arr.radarr.enabled',
    label: 'Enabled',
    section: 'arr.radarr',
    keywords: ['enable', 'disable', 'toggle', 'active', 'radarr', 'connection'],
  },
  {
    id: 'arr.radarr.options.poll_interval_sec',
    label: 'Poll interval (s)',
    section: 'arr.radarr',
    group: 'Polling & visibility',
    keywords: ['poll', 'interval', 'seconds', 'polling', 'radarr', 'cadence'],
  },
  {
    id: 'arr.radarr.options.hide_unmonitored_movies',
    label: 'Hide unmonitored movies',
    section: 'arr.radarr',
    group: 'Polling & visibility',
    keywords: ['unmonitored', 'movies', 'hide', 'visibility', 'radarr', 'polling'],
  },

  // Connections & security — Sonarr
  {
    id: 'arr.sonarr.base_url',
    label: 'Base URL',
    section: 'arr.sonarr',
    keywords: ['url', 'address', 'host', 'endpoint', 'sonarr', 'connection'],
  },
  {
    id: 'arr.sonarr.api_key',
    label: 'API Key',
    section: 'arr.sonarr',
    keywords: ['key', 'token', 'secret', 'api', 'sonarr', 'connection'],
  },
  {
    id: 'arr.sonarr.enabled',
    label: 'Enabled',
    section: 'arr.sonarr',
    keywords: ['enable', 'disable', 'toggle', 'active', 'sonarr', 'connection'],
  },
  {
    id: 'arr.sonarr.options.poll_interval_sec',
    label: 'Poll interval (s)',
    section: 'arr.sonarr',
    group: 'Polling & visibility',
    keywords: ['poll', 'interval', 'seconds', 'polling', 'sonarr', 'cadence'],
  },
  {
    id: 'arr.sonarr.options.hide_unmonitored_episodes',
    label: 'Hide unmonitored episodes',
    section: 'arr.sonarr',
    group: 'Polling & visibility',
    keywords: ['unmonitored', 'episodes', 'series', 'hide', 'visibility', 'sonarr', 'polling'],
  },

  // Connections & security — security options
  {
    id: 'security.options.allow_force_tag_override',
    label: 'Allow force tag override',
    section: 'security.options',
    keywords: [
      'gate bypass',
      'start without waiting',
      'force',
      'override',
      'tags',
      'safety',
      'bypass',
    ],
  },
  {
    id: 'security.options.trusted_proxies',
    label: 'Trusted proxies',
    section: 'security.options',
    keywords: [
      'x-forwarded-for',
      'login throttle',
      'proxy cidr',
      'proxies',
      'proxy',
      'reverse proxy',
      'cidr',
      'security',
    ],
  },
]

const SECTION_ENTRIES: readonly SettingsSearchEntry[] = SETTINGS_SECTIONS.map((section) => ({
  id: `section:${section.key}`,
  label: section.title,
  section: section.key,
  keywords: SECTION_KEYWORDS[section.key],
  kind: 'section' as const,
}))

const FIELD_SEARCH_ENTRIES: readonly SettingsSearchEntry[] = FIELD_ENTRIES.map((entry) => ({
  ...entry,
  kind: 'field' as const,
}))

/**
 * Section entries in `SETTINGS_SECTIONS` order, then field/action entries in
 * card render order. Registry order is the deterministic tie-breaker.
 */
export const SETTINGS_SEARCH_ENTRIES: readonly SettingsSearchEntry[] = [
  ...SECTION_ENTRIES,
  ...FIELD_SEARCH_ENTRIES,
]

const MAX_RESULTS = 12

function fold(value: string): string {
  return value
    .normalize('NFD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
}

function normalizeQuery(query: string): { phrase: string; tokens: string[] } {
  const phrase = fold(query).trim().replace(/\s+/g, ' ')
  return { phrase, tokens: phrase === '' ? [] : phrase.split(' ') }
}

type SearchIndexRow = {
  entry: SettingsSearchEntry
  index: number
  label: string
  sectionAndGroup: string
  keywords: string
  haystack: string
}

function buildSearchIndex(): SearchIndexRow[] {
  return SETTINGS_SEARCH_ENTRIES.map((entry, index) => {
    const section = settingsSection(entry.section)
    const group = SETTINGS_GROUPS.find((candidate) => candidate.key === section.group)
    const idWords = entry.id.replace(/[._:]+/g, ' ')
    const label = fold(entry.label)
    const sectionAndGroup = fold(
      [section.title, group?.title ?? '', entry.group ?? ''].filter(Boolean).join(' '),
    )
    const keywords = fold(entry.keywords.join(' '))
    const haystack = fold(
      [entry.label, idWords, section.title, group?.title ?? '', entry.group ?? '', ...entry.keywords].join(
        ' ',
      ),
    )
    return { entry, index, label, sectionAndGroup, keywords, haystack }
  })
}

const SEARCH_INDEX = buildSearchIndex()

function rankRow(row: SearchIndexRow, phrase: string, tokens: string[]): number | null {
  if (!tokens.every((token) => row.haystack.includes(token))) return null
  if (row.label === phrase) return 0
  if (row.label.startsWith(phrase)) return 1
  if (row.label.includes(phrase) || tokens.every((token) => row.label.includes(token))) return 2
  if (
    row.sectionAndGroup.includes(phrase) ||
    tokens.every((token) => row.sectionAndGroup.includes(token))
  ) {
    return 3
  }
  if (row.keywords.includes(phrase) || tokens.every((token) => row.keywords.includes(token))) {
    return 4
  }
  return 5
}

/**
 * Rank matching entries: exact label, label prefix, label substring,
 * section/group title, then keyword; ties keep registry order. Every token
 * must match the entry's haystack. Empty/whitespace queries return `[]`.
 */
export function searchSettings(query: string): SettingsSearchEntry[] {
  const { phrase, tokens } = normalizeQuery(query)
  if (tokens.length === 0) return []

  const matches: Array<{ entry: SettingsSearchEntry; rank: number; index: number }> = []
  for (const row of SEARCH_INDEX) {
    const rank = rankRow(row, phrase, tokens)
    if (rank !== null) matches.push({ entry: row.entry, rank, index: row.index })
  }
  matches.sort((left, right) => left.rank - right.rank || left.index - right.index)
  return matches.slice(0, MAX_RESULTS).map((match) => match.entry)
}

const ENTRY_BY_ID: ReadonlyMap<string, SettingsSearchEntry> = new Map(
  SETTINGS_SEARCH_ENTRIES.map((entry) => [entry.id, entry] as const),
)

/** Resolve a `?setting=` value to its registry entry; unknown/null is `undefined`. */
export function findSettingsSearchEntry(id: string | null): SettingsSearchEntry | undefined {
  if (!id) return undefined
  return ENTRY_BY_ID.get(id)
}
