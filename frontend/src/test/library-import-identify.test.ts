import { describe, expect, it } from 'vitest'
import type { ImportIdentifyCandidate, WatchFileCandidate } from '../lib/api'
import {
  candidateConfidenceLabel,
  identifyCandidateKey,
  identifyCandidateLabel,
  mediaHeading,
  mediaHeadingSource,
  parseConfidenceLabel,
  sourceEpisodeLabel,
  sourceMediaHeading,
} from '../lib/library-import-identify'

function candidate(overrides: Partial<WatchFileCandidate> = {}): WatchFileCandidate {
  return {
    id: 1,
    status: 'pending_approval',
    matched: true,
    state: 'ready',
    state_reason: '',
    library_title: '',
    year: 0,
    media_type: 'movie',
    season_number: null,
    episode_number: null,
    arr_instance_id: 0,
    arr_instance_name: '',
    root_folder: '',
    target_filename: '',
    target_path: '',
    parsed_title: '',
    parsed_year: 0,
    target_languages: [],
    target_languages_known: true,
    vault_languages: [],
    tracks: [],
    language_assignments: [],
    ...overrides,
  }
}

describe('mediaHeadingSource', () => {
  it('is matched for a library title or an override series title', () => {
    expect(
      mediaHeadingSource(candidate({ library_title: 'The Smurfs', year: 2021 })),
    ).toBe('matched')
    expect(
      mediaHeadingSource(
        candidate({
          media_type: '',
          override_series_id: 264,
          override_series_title: 'The Smurfs',
          override_series_year: 1981,
          parsed_title: 'smurfs.s01e01',
        }),
      ),
    ).toBe('matched')
  })

  it('is parsed when only a parsed title exists', () => {
    expect(mediaHeadingSource(candidate({ parsed_title: 'Kraina Lodu', parsed_year: 2013 }))).toBe(
      'parsed',
    )
  })

  it('is filename when no title field exists', () => {
    expect(mediaHeadingSource(candidate())).toBe('filename')
  })
})

describe('mediaHeading', () => {
  it('appends the effective single episode label to a matched series', () => {
    const heading = mediaHeading(
      candidate({
        media_type: 'episode',
        library_title: 'The Smurfs',
        year: 2021,
        season_number: 1,
        episode_number: 1,
      }),
      'The Smurfs S01E01.mkv',
    )
    expect(heading).toBe('The Smurfs (2021) S01E01')
  })

  it('appends the effective multi-episode label to a parsed title', () => {
    const heading = mediaHeading(
      candidate({
        media_type: 'episode',
        parsed_title: 'Show',
        parsed_year: 2020,
        parsed_season_numbers: [1],
        parsed_episode_numbers: [2, 3],
        multi_episode: true,
      }),
      'Show S01E02E03.mkv',
    )
    expect(heading).toBe('Show (2020) S01E02E03')
  })

  it('prefers a pinned override series title and override episode coordinates', () => {
    expect(
      mediaHeading(
        candidate({
          media_type: 'episode',
          parsed_title: 'smurfs.s02e03e04',
          parsed_year: 1981,
          override_series_title: 'The Smurfs',
          override_series_year: 1981,
          override_season_number: 2,
          override_episode_numbers: [3, 4],
          has_overrides: true,
        }),
        'smurfs.s02e03e04.mkv',
      ),
    ).toBe('The Smurfs (1981) S02E03E04')

    expect(
      mediaHeading(
        candidate({
          media_type: 'episode',
          parsed_title: 'smurfs.s01e09',
          parsed_year: 1981,
          override_series_title: 'The Smurfs',
          override_series_year: 1981,
          override_season_number: 2,
          override_episode_numbers: [3],
          has_overrides: true,
        }),
        'smurfs.s01e09.mkv',
      ),
    ).toBe('The Smurfs (1981) S02E03')
  })

  it('renders multi-season labels in the effective order', () => {
    expect(
      mediaHeading(
        candidate({
          media_type: 'episode',
          parsed_title: 'Show',
          parsed_year: 2020,
          parsed_season_numbers: [1, 2],
          parsed_episode_numbers: [1, 2],
          multi_episode: true,
        }),
        'Show S01 S02 E01E02.mkv',
      ),
    ).toBe('Show (2020) S01 S02 E01E02')
  })

  it('keeps movie headings unchanged even with stray coordinates', () => {
    expect(
      mediaHeading(
        candidate({
          media_type: 'movie',
          library_title: 'Minions and Monsters',
          year: 2026,
          season_number: 1,
          episode_number: 2,
        }),
        'Minions and Monsters 2026 1080p.mp4',
      ),
    ).toBe('Minions and Monsters (2026)')
  })

  it('returns the filename unchanged when there is no title', () => {
    expect(
      mediaHeading(
        candidate({
          media_type: 'episode',
          parsed_season_numbers: [1],
          parsed_episode_numbers: [1],
          multi_episode: false,
        }),
        'Unknown S01E01.mkv',
      ),
    ).toBe('Unknown S01E01.mkv')
  })

  it('does not duplicate an episode label already in the base', () => {
    expect(
      mediaHeading(
        candidate({
          media_type: 'episode',
          library_title: 'Show S01E02',
          year: 2020,
          season_number: 1,
          episode_number: 2,
        }),
        'Show S01E02.mkv',
      ),
    ).toBe('Show S01E02 (2020)')
  })

  it('leaves the base unchanged when no effective label exists', () => {
    expect(
      mediaHeading(
        candidate({
          media_type: 'episode',
          library_title: 'Show',
          year: 2020,
          season_number: null,
          episode_number: null,
        }),
        'Show.mkv',
      ),
    ).toBe('Show (2020)')
    expect(
      mediaHeading(
        candidate({ parsed_title: 'Kraina Lodu', parsed_year: 2013, media_type: 'movie' }),
        'Kraina Lodu 2013.mkv',
      ),
    ).toBe('Kraina Lodu (2013)')
  })
})

function identifyCandidate(
  overrides: Partial<ImportIdentifyCandidate> = {},
): ImportIdentifyCandidate {
  return {
    library_cache_id: 42,
    title: 'The Smurfs',
    year: 1981,
    media_type: 'movie',
    external_item_id: 9001,
    confidence: 1,
    matched_by: 'parse',
    ...overrides,
  }
}

describe('sourceEpisodeLabel', () => {
  it('formats single and zero-padded parsed coordinates', () => {
    expect(
      sourceEpisodeLabel(
        candidate({
          media_type: 'episode',
          parsed_season_numbers: [2],
          parsed_episode_numbers: [3],
        }),
      ),
    ).toBe('S02E03')
  })

  it('uses parsed coordinates even when pinned overrides differ', () => {
    expect(
      sourceEpisodeLabel(
        candidate({
          media_type: 'episode',
          parsed_season_numbers: [1],
          parsed_episode_numbers: [1],
          override_season_number: 1,
          override_episode_numbers: [6],
          has_overrides: true,
        }),
      ),
    ).toBe('S01E01')
  })

  it('formats multi episodes and multi seasons like effectiveEpisodeLabel', () => {
    expect(
      sourceEpisodeLabel(
        candidate({
          media_type: 'episode',
          parsed_season_numbers: [1],
          parsed_episode_numbers: [2, 3],
          multi_episode: true,
        }),
      ),
    ).toBe('S01E02E03')
    expect(
      sourceEpisodeLabel(
        candidate({
          media_type: 'episode',
          parsed_season_numbers: [1, 2],
          parsed_episode_numbers: [1, 2],
          multi_episode: true,
        }),
      ),
    ).toBe('S01 S02 E01E02')
  })

  it('treats more than one parsed episode or season as multi', () => {
    expect(
      sourceEpisodeLabel(
        candidate({
          media_type: 'episode',
          parsed_season_numbers: [1],
          parsed_episode_numbers: [2, 3],
        }),
      ),
    ).toBe('S01E02E03')
    expect(
      sourceEpisodeLabel(
        candidate({
          media_type: 'episode',
          parsed_season_numbers: [1, 2],
          parsed_episode_numbers: [1],
        }),
      ),
    ).toBe('S01 S02 E01')
  })

  it('is null without complete parsed coordinates even when overrides exist', () => {
    expect(
      sourceEpisodeLabel(
        candidate({
          media_type: 'episode',
          override_season_number: 1,
          override_episode_numbers: [6],
          has_overrides: true,
        }),
      ),
    ).toBeNull()
    expect(
      sourceEpisodeLabel(
        candidate({
          media_type: 'episode',
          parsed_season_numbers: [1],
          parsed_episode_numbers: [],
        }),
      ),
    ).toBeNull()
  })
})

describe('sourceMediaHeading', () => {
  it('heads an edited row with parsed source coordinates, not the override', () => {
    expect(
      sourceMediaHeading(
        candidate({
          media_type: 'episode',
          library_title: 'The Smurfs',
          year: 1981,
          parsed_season_numbers: [1],
          parsed_episode_numbers: [1],
          override_season_number: 1,
          override_episode_numbers: [6],
          has_overrides: true,
        }),
        'The Smurfs S01E01.mkv',
      ),
    ).toBe('The Smurfs (1981) S01E01')

    expect(
      sourceMediaHeading(
        candidate({
          media_type: 'episode',
          override_series_title: 'The Smurfs',
          override_series_year: 1981,
          parsed_title: 'smurfs.s01e01',
          parsed_year: 1981,
          parsed_season_numbers: [1],
          parsed_episode_numbers: [1],
          override_season_number: 1,
          override_episode_numbers: [6],
          has_overrides: true,
        }),
        'smurfs.s01e06.mkv',
      ),
    ).toBe('The Smurfs (1981) S01E01')
  })

  it('formats multi parsed coordinates', () => {
    expect(
      sourceMediaHeading(
        candidate({
          media_type: 'episode',
          parsed_title: 'Show',
          parsed_year: 2020,
          parsed_season_numbers: [1, 2],
          parsed_episode_numbers: [1, 2],
          multi_episode: true,
        }),
        'Show.mkv',
      ),
    ).toBe('Show (2020) S01 S02 E01E02')
  })

  it('leaves the base alone when parsed coordinates are absent', () => {
    expect(
      sourceMediaHeading(
        candidate({
          media_type: 'episode',
          library_title: 'Show',
          year: 2020,
          override_season_number: 1,
          override_episode_numbers: [6],
          has_overrides: true,
        }),
        'Show.mkv',
      ),
    ).toBe('Show (2020)')
  })

  it('ignores coordinates for movies and falls back to the filename', () => {
    expect(
      sourceMediaHeading(
        candidate({
          media_type: 'movie',
          library_title: 'Minions and Monsters',
          year: 2026,
          parsed_season_numbers: [1],
          parsed_episode_numbers: [2],
        }),
        'Minions and Monsters 2026 1080p.mp4',
      ),
    ).toBe('Minions and Monsters (2026)')
    expect(
      sourceMediaHeading(
        candidate({
          media_type: 'movie',
          parsed_season_numbers: [1],
          parsed_episode_numbers: [2],
        }),
        'Unknown.2026.mkv',
      ),
    ).toBe('Unknown.2026.mkv')
  })

  it('does not duplicate a parsed episode label already in the base', () => {
    expect(
      sourceMediaHeading(
        candidate({
          media_type: 'episode',
          library_title: 'Show S01E02',
          year: 2020,
          parsed_season_numbers: [1],
          parsed_episode_numbers: [2],
        }),
        'Show S01E02.mkv',
      ),
    ).toBe('Show S01E02 (2020)')
  })
})

describe('identifyCandidateLabel', () => {
  it('shows title, year and episode coordinates', () => {
    expect(identifyCandidateLabel(identifyCandidate())).toBe('The Smurfs (1981)')
    expect(
      identifyCandidateLabel(
        identifyCandidate({ media_type: 'episode', season_number: 2, episode_number: 3 }),
      ),
    ).toBe('The Smurfs (1981) S02E03')
  })

  it('omits a missing year', () => {
    expect(identifyCandidateLabel(identifyCandidate({ year: 0 }))).toBe('The Smurfs')
  })

  it('renders a partial coordinate by itself', () => {
    expect(
      identifyCandidateLabel(identifyCandidate({ media_type: 'episode', season_number: 1 })),
    ).toBe('The Smurfs (1981) S01')
    expect(
      identifyCandidateLabel(identifyCandidate({ media_type: 'episode', episode_number: 4 })),
    ).toBe('The Smurfs (1981) E04')
  })

  it('uses coordinate presence even for a movie candidate', () => {
    expect(
      identifyCandidateLabel(
        identifyCandidate({ media_type: 'movie', season_number: 1, episode_number: 1 }),
      ),
    ).toBe('The Smurfs (1981) S01E01')
  })
})

describe('identifyCandidateKey', () => {
  it('separates the same cache row by coordinates', () => {
    const base = identifyCandidate({ library_cache_id: 42 })
    const ep1 = identifyCandidate({ library_cache_id: 42, season_number: 1, episode_number: 1 })
    const ep2 = identifyCandidate({ library_cache_id: 42, season_number: 1, episode_number: 2 })
    expect(identifyCandidateKey(base)).toBe('42::')
    expect(identifyCandidateKey(ep1)).toBe('42:1:1')
    expect(identifyCandidateKey(ep1)).not.toBe(identifyCandidateKey(ep2))
  })
})

describe('confidence labels', () => {
  it('names what each percentage measures', () => {
    expect(candidateConfidenceLabel(1)).toBe('match confidence 100%')
    expect(candidateConfidenceLabel(0.8)).toBe('match confidence 80%')
    expect(parseConfidenceLabel(1)).toBe('parse confidence 100%')
    expect(parseConfidenceLabel(0.5)).toBe('parse confidence 50%')
  })
})
