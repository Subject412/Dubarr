import type {
  ImportIdentifyCandidate,
  ImportIdentifyParse,
  ReprocessCoordinates,
  WatchFileCandidate,
} from './api'

/**
 * Whether the row's match can be set or changed by hand (#542). The server
 * allows a pick on any `pending_approval` row, including one the matcher already
 * matched exactly: a wrong automatic match is correctable without rejecting the
 * row. The state gate cannot express that — `ready`, `nothing_wanted` and
 * `multi_episode_parked` are all pending — so the persisted status decides.
 * `not_picked_up` has no candidate, and an extracting or terminal row is refused
 * with a 422, so neither offers the path.
 */
export function canMatch(candidate: WatchFileCandidate | null): candidate is WatchFileCandidate {
  return candidate !== null && candidate.status === 'pending_approval'
}

/**
 * A row with any pinned override or a manual pick is a manual assignment. The
 * server's `has_overrides` already folds both; the raw fields keep an older or
 * partial payload truthful.
 */
export function isManualAssignment(
  candidate: WatchFileCandidate | null | undefined,
): boolean {
  if (!candidate) return false
  return Boolean(
    candidate.has_overrides ||
      candidate.parse_confidence === 'manual' ||
      (candidate.override_series_id ?? 0) > 0 ||
      candidate.override_season_number != null ||
      (candidate.override_episode_numbers?.length ?? 0) > 0,
  )
}

/**
 * The series a row belongs to: its pinned override series first, else the
 * matched episode's Sonarr seriesId, else 0 (movie or unmatched).
 */
export function effectiveSeriesId(candidate: WatchFileCandidate): number {
  if ((candidate.override_series_id ?? 0) > 0) return candidate.override_series_id as number
  return (candidate.series_id ?? 0) > 0 ? (candidate.series_id as number) : 0
}

/** The effective season coordinate: override season (0 = specials) else matched episode season. */
export function effectiveSeasonNumber(candidate: WatchFileCandidate): number | null {
  if (candidate.override_season_number != null) return candidate.override_season_number
  return candidate.season_number ?? null
}

/** Effective season numbers: the pinned override first, else the raw persisted parse. */
export function effectiveSeasonNumbers(candidate: WatchFileCandidate): number[] {
  if (candidate.override_season_number != null) return [candidate.override_season_number]
  return candidate.parsed_season_numbers ?? []
}

/** Effective episode numbers: the pinned override first, else the raw persisted parse. */
export function effectiveEpisodeNumbers(candidate: WatchFileCandidate): number[] {
  const overrides = candidate.override_episode_numbers
  if (overrides && overrides.length > 0) return overrides
  return candidate.parsed_episode_numbers ?? []
}

/**
 * Whether the row is effectively multi-episode: a pinned episode override wins
 * the parse (one episode un-parks a parsed multi; two or more always park);
 * without an episode override the parsed flag stands.
 */
export function effectiveMulti(candidate: WatchFileCandidate): boolean {
  const overrides = candidate.override_episode_numbers
  if (overrides && overrides.length > 0) {
    return overrides.length > 1 || effectiveSeasonNumbers(candidate).length > 1
  }
  return Boolean(
    candidate.multi_episode &&
      (effectiveSeasonNumbers(candidate).length > 0 ||
        effectiveEpisodeNumbers(candidate).length > 0),
  )
}

const pad2 = (n: number) => String(n).padStart(2, '0')

/**
 * The row's effective episode label: a multi override/parse shows every number
 * (`S02E03E04`), a single episode shows `SxxExx` from the override or matched
 * coordinates. Null while no effective coordinate exists.
 */
export function effectiveEpisodeLabel(candidate: WatchFileCandidate): string | null {
  if (effectiveMulti(candidate)) {
    const seasons = effectiveSeasonNumbers(candidate)
    const episodes = effectiveEpisodeNumbers(candidate)
    const episodeText = episodes.map((episode) => `E${pad2(episode)}`).join('')
    return seasons.length > 1
      ? `${seasons.map((season) => `S${pad2(season)}`).join(' ')} ${episodeText}`.trim()
      : `${seasons.map((season) => `S${pad2(season)}`).join('')}${episodeText}`
  }
  const episode =
    (candidate.override_episode_numbers?.length ?? 0) > 0
      ? candidate.override_episode_numbers?.[0]
      : candidate.episode_number
  const season = effectiveSeasonNumber(candidate)
  if (season == null || episode == null) return null
  return `S${pad2(season)}E${pad2(episode)}`
}

/**
 * The row's source episode label: parsed coordinates only, never a pinned
 * override or an automatic match. Multi shows every parsed number (`S01E02E03`
 * / `S01 S02 E01E02`); null when either parsed coordinate list is empty.
 */
export function sourceEpisodeLabel(candidate: WatchFileCandidate): string | null {
  const seasons = candidate.parsed_season_numbers ?? []
  const episodes = candidate.parsed_episode_numbers ?? []
  if (seasons.length === 0 || episodes.length === 0) return null
  const multi = episodes.length > 1 || seasons.length > 1 || Boolean(candidate.multi_episode)
  if (multi) {
    const episodeText = episodes.map((episode) => `E${pad2(episode)}`).join('')
    return seasons.length > 1
      ? `${seasons.map((season) => `S${pad2(season)}`).join(' ')} ${episodeText}`.trim()
      : `${seasons.map((season) => `S${pad2(season)}`).join('')}${episodeText}`
  }
  return `S${pad2(seasons[0])}E${pad2(episodes[0])}`
}

/**
 * The assignment one line: `Title (Year)` for a film or `Title SxxExx` for an
 * episode, preferring the pinned series title and effective coordinates.
 */
export function assignmentLabel(candidate: WatchFileCandidate): string {
  const title = candidate.library_title || candidate.override_series_title || candidate.parsed_title
  const episode = effectiveEpisodeLabel(candidate)
  const isEpisode =
    candidate.media_type === 'episode' ||
    effectiveSeriesId(candidate) > 0 ||
    candidate.override_season_number != null ||
    (candidate.override_episode_numbers?.length ?? 0) > 0 ||
    candidate.episode_number != null
  if (isEpisode && episode) return `${title} ${episode}`.trim()
  const year = candidate.year || candidate.override_series_year || candidate.parsed_year
  return (year ? `${title} (${year})` : title).trim()
}

/**
 * Where the row heading comes from: a matched library title or pinned override
 * series title (`matched`), an unmatched parsed title (`parsed`), or the
 * watch-folder filename when no title field exists (`filename`).
 */
export function mediaHeadingSource(
  candidate: WatchFileCandidate,
): 'matched' | 'parsed' | 'filename' {
  if (candidate.library_title || candidate.override_series_title) return 'matched'
  if (candidate.parsed_title) return 'parsed'
  return 'filename'
}

/** Whether the candidate carries episode coordinates rather than a movie identity. */
function isEpisodeContext(candidate: WatchFileCandidate): boolean {
  if (candidate.media_type === 'movie') return false
  return (
    candidate.media_type === 'episode' ||
    effectiveSeriesId(candidate) > 0 ||
    candidate.override_season_number != null ||
    (candidate.override_episode_numbers?.length ?? 0) > 0 ||
    candidate.episode_number != null ||
    candidate.season_number != null ||
    (candidate.parsed_season_numbers?.length ?? 0) > 0 ||
    (candidate.parsed_episode_numbers?.length ?? 0) > 0
  )
}

/** The row heading: matched title, pinned series title, parsed title, or filename. */
export function mediaHeading(candidate: WatchFileCandidate, filename: string): string {
  let base: string
  if (candidate.library_title) {
    base = candidate.year ? `${candidate.library_title} (${candidate.year})` : candidate.library_title
  } else if (candidate.override_series_title) {
    base = candidate.override_series_year
      ? `${candidate.override_series_title} (${candidate.override_series_year})`
      : candidate.override_series_title
  } else if (candidate.parsed_title) {
    base = candidate.parsed_year
      ? `${candidate.parsed_title} (${candidate.parsed_year})`
      : candidate.parsed_title
  } else {
    return filename
  }
  if (!isEpisodeContext(candidate)) return base
  const episode = effectiveEpisodeLabel(candidate)
  if (!episode) return base
  if (base.toLowerCase().includes(episode.toLowerCase())) return base
  return `${base} ${episode}`
}

/**
 * The identify row heading: the same title/year base as `mediaHeading`, with
 * the episode label taken from the parsed source coordinates only. A pinned
 * override never rewrites which source episode the operator is identifying.
 */
export function sourceMediaHeading(candidate: WatchFileCandidate, filename: string): string {
  let base: string
  if (candidate.library_title) {
    base = candidate.year ? `${candidate.library_title} (${candidate.year})` : candidate.library_title
  } else if (candidate.override_series_title) {
    base = candidate.override_series_year
      ? `${candidate.override_series_title} (${candidate.override_series_year})`
      : candidate.override_series_title
  } else if (candidate.parsed_title) {
    base = candidate.parsed_year
      ? `${candidate.parsed_title} (${candidate.parsed_year})`
      : candidate.parsed_title
  } else {
    return filename
  }
  if (!isEpisodeContext(candidate)) return base
  const episode = sourceEpisodeLabel(candidate)
  if (!episode) return base
  if (base.toLowerCase().includes(episode.toLowerCase())) return base
  return `${base} ${episode}`
}

/**
 * A library candidate's one-line label: `Title (Year)` plus any coordinates
 * carried by the candidate (`SxxExx`, or the one coordinate present). Presence
 * decides — a movie candidate with coordinates is labelled with them.
 */
export function identifyCandidateLabel(candidate: ImportIdentifyCandidate): string {
  const title = candidate.year ? `${candidate.title} (${candidate.year})` : candidate.title
  const season =
    candidate.season_number != null ? `S${pad2(candidate.season_number)}` : ''
  const episode =
    candidate.episode_number != null ? `E${pad2(candidate.episode_number)}` : ''
  const coordinates = `${season}${episode}`
  return coordinates ? `${title} ${coordinates}` : title
}

/** A candidate's stable list/selection key; coordinates separate same-row episodes. */
export function identifyCandidateKey(candidate: {
  library_cache_id: number
  season_number?: number | null
  episode_number?: number | null
}): string {
  return `${candidate.library_cache_id}:${candidate.season_number ?? ''}:${candidate.episode_number ?? ''}`
}

/** The manually picked candidate in a bulk Identify row, keyed the same way as the list. */
export type IdentifyMatchSelection = { key: string; label: string }

/** Names what a candidate percentage measures: fit to the parse, not arr's parse certainty. */
export function candidateConfidenceLabel(confidence: number): string {
  return `match confidence ${Math.round(confidence * 100)}%`
}

/** Names what arr's parse percentage measures: certainty about the release name itself. */
export function parseConfidenceLabel(confidence: number): string {
  return `parse confidence ${Math.round(confidence * 100)}%`
}

/**
 * Coordinates a single episode pick sends alongside `library_cache_id`: the
 * candidate's own season and episode. A movie/coordinate-less candidate sends
 * none.
 */
export function pickCoordinates(item: {
  season_number?: number | null
  episode_number?: number | null
}): ReprocessCoordinates | undefined {
  if (item.season_number == null || item.episode_number == null) return undefined
  return { season_number: item.season_number, episode_numbers: [item.episode_number] }
}

/**
 * The ids arr resolved, in the order the identify sentence names them. An
 * absent id is not "id 0", so only what arr actually reported is listed.
 */
export function parseIdEvidence(parse: ImportIdentifyParse): string[] {
  const ids: string[] = []
  if (parse.tmdb_id) ids.push(`tmdb ${parse.tmdb_id}`)
  if (parse.tvdb_id) ids.push(`tvdb ${parse.tvdb_id}`)
  if (parse.imdb_id) ids.push(`imdb ${parse.imdb_id}`)
  return ids
}

/**
 * How a candidate was found, in the operator's words; unknown values stay raw.
 * `translation` is the language-less label; `translation (<iso2>)` carries the
 * matched language and is rendered as-is by `evidenceLabel`.
 */
export const matchedByLabel: Record<string, string> = {
  parse_id: 'arr id',
  parse: 'arr title',
  translation: 'translation',
  lookup: 'arr lookup',
  mirror: 'library search',
}

export function evidenceLabel(matchedBy: string): string {
  return matchedByLabel[matchedBy] ?? (matchedBy.trim() === '' ? 'unknown' : matchedBy)
}
