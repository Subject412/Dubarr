import {
  ApiError,
  type VaultImportApplyMatch,
  type VaultImportApplyResult,
  type VaultImportApplyRow,
  type VaultImportMatchItem,
  type VaultImportOverride,
  type VaultImportRow,
} from './api'

/** Where a readiness reason's link hint sends the operator. */
export type ImportLink = {
  label: string
  to: string
}

const IMPORT_LINKS: Readonly<Record<string, ImportLink>> = {
  'settings-connections': { label: 'Settings → Connections', to: '/settings?section=arr.radarr' },
  'library-refresh': { label: 'Library Refresh', to: '/library/radarr' },
  'settings-storage': { label: 'Settings → Storage paths', to: '/settings?section=storage.paths' },
}

export function importLinkFor(hint: string | undefined): ImportLink | null {
  if (!hint) return null
  return IMPORT_LINKS[hint] ?? null
}

export type ImportBadgeTone = 'neutral' | 'success' | 'warning' | 'danger' | 'accent' | 'violet'

/** The closed row-status vocabulary translated for the preview table. */
export type ImportRowStatusMeta = {
  label: string
  tone: ImportBadgeTone
}

const ROW_STATUS: Readonly<Record<string, ImportRowStatusMeta>> = {
  matched: { label: 'Matched', tone: 'accent' },
  not_in_mirror: { label: 'Not in mirror', tone: 'warning' },
  manual: { label: 'Manual match', tone: 'violet' },
  already_in_vault: { label: 'Already in vault', tone: 'neutral' },
  duplicate_conflict: { label: 'Duplicate conflict', tone: 'danger' },
  unimportable: { label: 'Unimportable', tone: 'danger' },
}

export function importRowStatusMeta(status: string): ImportRowStatusMeta {
  return ROW_STATUS[status] ?? { label: status || 'Unknown', tone: 'neutral' }
}

/** The closed reason-code vocabulary translated; parser prose falls through. */
const ROW_REASON: Readonly<Record<string, string>> = {
  path_exists: 'This file path is already in the vault.',
  member_exists: 'A vault set already holds this media, language and variant.',
  match_not_in_mirror: 'The picked match is not in the enabled library mirror; pick another title.',
  match_media_type_mismatch: 'Pick a match with the same media kind as the filename.',
  duplicate_conflict: 'Another scanned file resolves to the same vault member.',
}

export function importRowReasonText(row: VaultImportRow): string {
  if (!row.reason) return ''
  return ROW_REASON[row.reason] ?? row.reason
}

/** The one warning the preview carries, in the operator's words. */
export const IMPORT_WARNING_FILENAME_DISAGREES = 'filename disagrees — Organise will rename'

export function importWarningText(warning: string): string {
  if (warning === 'filename_disagrees') return IMPORT_WARNING_FILENAME_DISAGREES
  return warning
}

export function importMediaTypeLabel(mediaType: string): string {
  if (mediaType === 'movie') return 'Film'
  if (mediaType === 'series') return 'Series'
  return mediaType || '—'
}

const APPLY_CODE_TEXT: Readonly<Record<string, string>> = {
  changed_since_preview: 'The file changed since the preview; scan again.',
  unimportable: 'The filename is not canonical.',
  probe_failed: 'ffprobe could not read an audio track.',
  ambiguous_audio: 'ffprobe found more than one audio track.',
  read_failed: 'The file could not be read.',
  path_exists: 'The path is already in the vault.',
  member_exists: 'A vault set already holds this media, language and variant.',
  match_not_in_mirror: 'The chosen match is not in the enabled library mirror.',
  import_failed: 'The row could not be imported.',
}

export function importApplyCodeText(code: string | undefined): string {
  if (!code) return 'The file could not be imported.'
  return APPLY_CODE_TEXT[code] ?? code
}

export type ImportApplyResultMeta = {
  label: string
  tone: ImportBadgeTone
  detail: string
}

export function importApplyResultMeta(result: VaultImportApplyResult): ImportApplyResultMeta {
  if (result.status === 'imported') {
    return {
      label: 'Imported',
      tone: 'success',
      detail: result.track_id ? `Track #${result.track_id}` : '',
    }
  }
  return {
    label: 'Failed',
    tone: 'danger',
    detail: result.message || importApplyCodeText(result.code),
  }
}

export function importApplyMatchFor(
  override: VaultImportOverride | undefined,
): VaultImportApplyMatch | null {
  if (!override) return null
  const match: VaultImportApplyMatch = { media_type: override.media_type }
  if (override.tmdb_id && override.tmdb_id > 0) match.tmdb_id = override.tmdb_id
  if (override.tvdb_id && override.tvdb_id > 0) match.tvdb_id = override.tvdb_id
  return match
}

/** The selected rows as POST /api/vault/import/apply expects them. */
export function buildImportApplyRows(
  rows: readonly VaultImportRow[],
  selected: ReadonlySet<string>,
  overrides: Readonly<Record<string, VaultImportOverride>>,
): VaultImportApplyRow[] {
  return rows
    .filter((row) => row.selectable && selected.has(row.path))
    .map((row) => ({
      path: row.path,
      size: row.size,
      mtime_ns: row.mtime_ns,
      match: importApplyMatchFor(overrides[row.path]),
    }))
}

/** One picked mirror candidate as the override sent back to scan/apply. */
export function overrideForCandidate(
  path: string,
  parsedMediaType: string,
  item: VaultImportMatchItem,
): VaultImportOverride {
  if (parsedMediaType === 'movie') {
    return { path, media_type: 'movie', tmdb_id: item.tmdb_id }
  }
  return { path, media_type: 'series', tvdb_id: item.tvdb_id }
}

const CODE_LINKS: Readonly<Record<string, string>> = {
  arr_not_configured: 'settings-connections',
  library_not_synced: 'library-refresh',
  vault_not_configured: 'settings-storage',
}

export type ImportFailureView = {
  message: string
  link?: string
}

/**
 * Translate a scan/apply/status failure. The 409 envelope carries a link hint
 * in its payload; a bare code still maps to the same destination.
 */
export function importFailureView(error: unknown): ImportFailureView {
  const fallback = 'Vault Import request failed.'
  if (error instanceof ApiError) {
    let link: string | undefined
    const payload = error.payload
    if (payload && typeof payload === 'object' && 'link' in payload) {
      const raw = (payload as { link?: unknown }).link
      if (typeof raw === 'string' && raw !== '') link = raw
    }
    if (!link && error.code) link = CODE_LINKS[error.code]
    return { message: error.message || fallback, link }
  }
  if (error instanceof Error) return { message: error.message || fallback }
  return { message: fallback }
}
