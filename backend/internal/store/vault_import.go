// Store layer for Vault Import (Part B, B1): readiness, mirror lookups,
// mirror-only title search, collision queries and the per-row transactional
// import that rebuilds vault_media / vault_sets / audio_tracks from a scanned
// canonical vault file.
//
// Nothing here reads or writes the filesystem, runs ffprobe or parses a
// filename: the caller supplies the already-probed, already-parsed record. An
// import creates rows only — no existing track or set is updated, and no new
// table exists.
package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// VaultImportReadiness is the arr-mirror half of the Vault Import
// precondition. A later failed sync does not clear it: it deliberately ignores
// arr_instances.last_sync_ok / last_sync_error and only asks whether an enabled
// connection and any cached library row exist.
type VaultImportReadiness struct {
	ArrConfigured bool
	LibrarySynced bool
}

// Ready reports whether both mirror preconditions hold.
func (r VaultImportReadiness) Ready() bool {
	return r.ArrConfigured && r.LibrarySynced
}

// VaultImportReadiness checks the arr mirror precondition: at least one enabled
// arr_instances row (a removed/disabled connection does not count) and at least
// one arr_library_cache row. Sync success/error fields are intentionally
// ignored, so a later failed sync with cached rows stays ready.
func (s *Store) VaultImportReadiness(ctx context.Context) (VaultImportReadiness, error) {
	var r VaultImportReadiness
	if err := s.DB.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM arr_instances WHERE enabled = 1)`).
		Scan(&r.ArrConfigured); err != nil {
		return VaultImportReadiness{}, fmt.Errorf("store: check vault import arr readiness: %w", err)
	}
	if err := s.DB.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM arr_library_cache)`).
		Scan(&r.LibrarySynced); err != nil {
		return VaultImportReadiness{}, fmt.Errorf("store: check vault import library readiness: %w", err)
	}
	return r, nil
}

// VaultImportReady is the boolean convenience over VaultImportReadiness.
func (s *Store) VaultImportReady(ctx context.Context) (bool, error) {
	r, err := s.VaultImportReadiness(ctx)
	if err != nil {
		return false, err
	}
	return r.Ready(), nil
}

// VaultImportMirrorRow is the mirror metadata a scan or manual match resolves
// for one vault media identity. MediaType uses the vault vocabulary ("movie" or
// "series"); an episode lookup always returns "series" and a movie lookup
// "movie" so the caller can build a VaultMediaRecord directly.
type VaultImportMirrorRow struct {
	CacheID              int64  `json:"cache_id"`
	MediaType            string `json:"media_type"`
	SeriesID             int64  `json:"series_id"`
	Title                string `json:"title"`
	Year                 int    `json:"year"`
	TMDBID               int64  `json:"tmdb_id"`
	TVDBID               int64  `json:"tvdb_id"`
	IMDBID               string `json:"imdb_id"`
	OriginalLanguageISO2 string `json:"original_language_iso2"`
	TargetFilePath       string `json:"target_file_path"`
	MediaFolderPath      string `json:"media_folder_path"`
}

const vaultImportMirrorColumns = `
	arr_library_cache.id, COALESCE(arr_library_cache.series_id, 0),
	arr_library_cache.title, COALESCE(arr_library_cache.year, 0),
	COALESCE(arr_library_cache.tmdb_id, 0), COALESCE(arr_library_cache.tvdb_id, 0),
	COALESCE(arr_library_cache.imdb_id, ''),
	COALESCE(arr_library_cache.original_language_iso2, ''),
	COALESCE(arr_library_cache.target_file_path, ''),
	COALESCE(arr_library_cache.media_folder_path, '')`

// vaultImportMirrorLookup reads the deterministic survivor among enabled
// mirror rows: newest last_seen_at first, never-observed last, then highest
// cache id. where is a fixed predicate chosen by the exported lookup, never
// caller text.
func (s *Store) vaultImportMirrorLookup(ctx context.Context, mediaType, where string, args ...any) (VaultImportMirrorRow, bool, error) {
	query := `SELECT ` + vaultImportMirrorColumns + `
		  FROM arr_library_cache
		 ` + where + `
		   AND ` + libraryInstanceEnabledSQL + `
		 ORDER BY arr_library_cache.last_seen_at IS NULL,
		          arr_library_cache.last_seen_at DESC,
		          arr_library_cache.id DESC
		 LIMIT 1`
	var (
		row  VaultImportMirrorRow
		imdb string
	)
	err := s.DB.QueryRowContext(ctx, query, args...).Scan(
		&row.CacheID, &row.SeriesID, &row.Title, &row.Year,
		&row.TMDBID, &row.TVDBID, &imdb, &row.OriginalLanguageISO2,
		&row.TargetFilePath, &row.MediaFolderPath)
	if errors.Is(err, sql.ErrNoRows) {
		return VaultImportMirrorRow{}, false, nil
	}
	if err != nil {
		return VaultImportMirrorRow{}, false,
			fmt.Errorf("store: look up vault import %s mirror row: %w", mediaType, err)
	}
	row.MediaType = mediaType
	row.IMDBID = strings.TrimSpace(imdb)
	return row, true, nil
}

// VaultImportMovieByTMDB resolves a movie in the enabled arr mirror by tmdb id.
// found=false is the orphan case; a non-positive id can never match.
func (s *Store) VaultImportMovieByTMDB(ctx context.Context, tmdbID int64) (VaultImportMirrorRow, bool, error) {
	if tmdbID <= 0 {
		return VaultImportMirrorRow{}, false, nil
	}
	return s.vaultImportMirrorLookup(ctx, "movie",
		`WHERE arr_library_cache.media_type = 'movie' AND arr_library_cache.tmdb_id = ?`,
		tmdbID)
}

// VaultImportEpisodeByTVDB resolves one episode in the enabled arr mirror by
// series tvdb id plus season and episode numbers. All three coordinates are
// required; a missing/mismatched coordinate is the orphan case.
func (s *Store) VaultImportEpisodeByTVDB(ctx context.Context, tvdbID int64, season, episode int) (VaultImportMirrorRow, bool, error) {
	if tvdbID <= 0 {
		return VaultImportMirrorRow{}, false, nil
	}
	return s.vaultImportMirrorLookup(ctx, "series",
		`WHERE arr_library_cache.media_type = 'episode'
		   AND arr_library_cache.tvdb_id = ?
		   AND arr_library_cache.season_number = ?
		   AND arr_library_cache.episode_number = ?`,
		tvdbID, season, episode)
}

// VaultImportSeriesByTVDB resolves series metadata for a manual match by its
// tvdb id, independent of episode coordinates (a picked series need not carry
// the filename's season/episode). The newest enabled episode row supplies the
// metadata; found=false when the series is not in the enabled mirror.
func (s *Store) VaultImportSeriesByTVDB(ctx context.Context, tvdbID int64) (VaultImportMirrorRow, bool, error) {
	if tvdbID <= 0 {
		return VaultImportMirrorRow{}, false, nil
	}
	return s.vaultImportMirrorLookup(ctx, "series",
		`WHERE arr_library_cache.media_type = 'episode' AND arr_library_cache.tvdb_id = ?`,
		tvdbID)
}

// VaultImportSearchItem is one mirror-only manual-match picker candidate,
// shaped for GET /api/vault/import/search-titles. Series are aggregated by
// series_id; movies contribute one row each.
type VaultImportSearchItem struct {
	MediaType string `json:"media_type"`
	TMDBID    int64  `json:"tmdb_id"`
	TVDBID    int64  `json:"tvdb_id"`
	SeriesID  int64  `json:"series_id"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	IMDBID    string `json:"imdb_id"`
}

// SearchVaultImportTitles searches the enabled arr mirror only — never the arr
// network — by title or original_title, case-insensitively. A blank query lists
// the first limit items in the same deterministic order. Movies yield one item
// per movie row; series yield one item per distinct series_id over episode
// rows. The limit is capped at MatchTitleSearchLimit and applied once over the
// merged order.
func (s *Store) SearchVaultImportTitles(ctx context.Context, q string, limit int) ([]VaultImportSearchItem, error) {
	if limit <= 0 || limit > MatchTitleSearchLimit {
		limit = MatchTitleSearchLimit
	}
	term := strings.TrimSpace(q)
	likeClause := ""
	var likeArgs []any
	if term != "" {
		pattern := likeContainsPattern(term)
		likeClause = ` AND (arr_library_cache.title LIKE ?` + likeEscapeSQL +
			` OR COALESCE(arr_library_cache.original_title, '') LIKE ?` + likeEscapeSQL + `)`
		likeArgs = append(likeArgs, pattern, pattern)
	}
	args := make([]any, 0, len(likeArgs)*2+1)
	args = append(args, likeArgs...)
	args = append(args, likeArgs...)
	args = append(args, limit)

	rows, err := s.DB.QueryContext(ctx, `
		SELECT media_type, tmdb_id, tvdb_id, series_id, title, year, imdb_id
		FROM (
			SELECT 'movie' AS media_type,
			       COALESCE(arr_library_cache.tmdb_id, 0) AS tmdb_id,
			       COALESCE(arr_library_cache.tvdb_id, 0) AS tvdb_id,
			       0 AS series_id,
			       arr_library_cache.title AS title,
			       COALESCE(arr_library_cache.year, 0) AS year,
			       COALESCE(arr_library_cache.imdb_id, '') AS imdb_id
			FROM arr_library_cache
			WHERE arr_library_cache.media_type = 'movie'
			  AND `+libraryInstanceEnabledSQL+likeClause+`
			UNION ALL
			SELECT 'series', COALESCE(MIN(arr_library_cache.tmdb_id), 0),
			       COALESCE(MIN(arr_library_cache.tvdb_id), 0),
			       arr_library_cache.series_id, MIN(arr_library_cache.title),
			       COALESCE(MIN(arr_library_cache.year), 0),
			       COALESCE(MIN(arr_library_cache.imdb_id), '')
			FROM arr_library_cache
			WHERE arr_library_cache.media_type = 'episode'
			  AND arr_library_cache.series_id IS NOT NULL
			  AND arr_library_cache.series_id > 0
			  AND `+libraryInstanceEnabledSQL+likeClause+`
			GROUP BY arr_library_cache.series_id
		)
		ORDER BY title COLLATE `+unicodeNoCaseCollation+`, year, media_type,
		         series_id, tmdb_id, tvdb_id
		LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: search vault import titles: %w", err)
	}
	defer rows.Close()

	out := []VaultImportSearchItem{}
	for rows.Next() {
		var item VaultImportSearchItem
		if err := rows.Scan(&item.MediaType, &item.TMDBID, &item.TVDBID,
			&item.SeriesID, &item.Title, &item.Year, &item.IMDBID); err != nil {
			return nil, fmt.Errorf("store: scan vault import search item: %w", err)
		}
		item.IMDBID = strings.TrimSpace(item.IMDBID)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate vault import search items: %w", err)
	}
	return out, nil
}

// vaultImportDB is the subset of *sql.DB and *sql.Tx the collision and import
// helpers need, so the same checks run standalone and inside the import tx.
type vaultImportDB interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// VaultImportPathOwner is the existing audio_tracks row that owns a path.
type VaultImportPathOwner struct {
	TrackID  int64
	FilePath string
}

// VaultImportTrackByPath reports the existing audio track whose stored
// file_path equals the vault-relative path or the legacy absolute path.
// Empty arguments are ignored; both empty means no collision.
func (s *Store) VaultImportTrackByPath(ctx context.Context, relativePath, legacyAbsolutePath string) (VaultImportPathOwner, bool, error) {
	return vaultImportTrackByPath(ctx, s.DB, relativePath, legacyAbsolutePath)
}

func vaultImportTrackByPath(ctx context.Context, q vaultImportDB, relativePath, legacyAbsolutePath string) (VaultImportPathOwner, bool, error) {
	paths := make([]string, 0, 2)
	for _, p := range []string{relativePath, legacyAbsolutePath} {
		if p == "" {
			continue
		}
		duplicate := false
		for _, seen := range paths {
			if seen == p {
				duplicate = true
				break
			}
		}
		if !duplicate {
			paths = append(paths, p)
		}
	}
	if len(paths) == 0 {
		return VaultImportPathOwner{}, false, nil
	}
	args := make([]any, len(paths))
	for i, p := range paths {
		args[i] = p
	}
	var owner VaultImportPathOwner
	err := q.QueryRowContext(ctx,
		`SELECT id, file_path FROM audio_tracks
		  WHERE file_path IN (`+placeholders(len(paths))+`)
		  ORDER BY id LIMIT 1`, args...).
		Scan(&owner.TrackID, &owner.FilePath)
	if errors.Is(err, sql.ErrNoRows) {
		return VaultImportPathOwner{}, false, nil
	}
	if err != nil {
		return VaultImportPathOwner{}, false, fmt.Errorf("store: look up vault import track path: %w", err)
	}
	return owner, true, nil
}

// VaultImportMemberOwner is the set (in any state) that owns a member key,
// plus the member track itself so the scan can report existing_track_id.
type VaultImportMemberOwner struct {
	SetID    int64
	SetState VaultSetState
	TrackID  int64
}

// VaultImportMemberOwner reuses VaultSetMemberOwner for the set and adds the
// owning member track's id. found=false means no set in any state owns the key;
// a detached legacy row (set_id NULL) is outside the index and never an owner.
func (s *Store) VaultImportMemberOwner(ctx context.Context, key VaultSetMemberKey) (VaultImportMemberOwner, bool, error) {
	set, found, err := s.VaultSetMemberOwner(ctx, key)
	if err != nil || !found {
		return VaultImportMemberOwner{}, false, err
	}
	var trackID int64
	err = s.DB.QueryRowContext(ctx,
		`SELECT id FROM audio_tracks
		  WHERE set_id = ? AND vault_media_id = ?
		    AND COALESCE(season_number, -1) = COALESCE(?, -1)
		    AND COALESCE(episode_number, -1) = COALESCE(?, -1)
		    AND lang_iso2 = ? AND variant = ?
		  ORDER BY id LIMIT 1`,
		set.ID, key.VaultMediaID, nullableOptionalInt(key.SeasonNumber),
		nullableOptionalInt(key.EpisodeNumber), key.LangISO2, key.Variant).
		Scan(&trackID)
	if errors.Is(err, sql.ErrNoRows) {
		trackID = 0
	} else if err != nil {
		return VaultImportMemberOwner{}, false,
			fmt.Errorf("store: read vault import member owner track: %w", err)
	}
	return VaultImportMemberOwner{SetID: set.ID, SetState: set.State, TrackID: trackID}, true, nil
}

// VaultImportMediaIDByIdentity returns the existing vault_media row for the
// identity (media_type, tmdb_id, tvdb_id), with 0 ids matched as SQL NULL. It
// never inserts.
func (s *Store) VaultImportMediaIDByIdentity(ctx context.Context, mediaType string, tmdbID, tvdbID int64) (int64, bool, error) {
	if mediaType != "movie" && mediaType != "series" {
		return 0, false, fmt.Errorf("store: vault media type %q is not movie/series", mediaType)
	}
	var id int64
	err := s.DB.QueryRowContext(ctx,
		`SELECT id FROM vault_media
		  WHERE media_type = ? AND tmdb_id IS ? AND tvdb_id IS ?`,
		mediaType, nullableID(tmdbID), nullableID(tvdbID)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("store: read vault import media id by identity: %w", err)
	}
	return id, true, nil
}

// VaultImportRecord is one scanned file's rebuilt catalogue record. The caller
// supplies the parsed/probed fields; the store creates one fresh active set,
// one member track and (when absent) the vault_media row in one transaction.
// LangISO3, import_queue_id, source_release_name, notes and source provenance
// are always stored NULL by import; Movie records carry nil coordinates and
// episode records carry both season and episode from the filename.
type VaultImportRecord struct {
	Media          VaultMediaRecord
	SeasonNumber   *int
	EpisodeNumber  *int
	LangISO2       string
	Variant        string
	TrackRole      TrackRole
	IsOriginalLang bool
	// FilePath is the vault-relative path stored on the track. LegacyFilePath is
	// an optional legacy absolute form checked for a path collision in the same
	// transaction; it is never stored.
	FilePath       string
	LegacyFilePath string
	SHA256         string
	Codec          string
	Channels       string
	ChannelCount   int
	BitrateBPS     int
	SampleRate     int
	SourceFPS      float64
	DurationMS     int64
}

// VaultImportResult names the rows one ImportVaultTrack call created or reused.
type VaultImportResult struct {
	TrackID      int64
	VaultMediaID int64
	SetID        int64
	GroupUUID    string
}

// ErrVaultImportPathExists reports that an audio_tracks row already owns the
// imported path (relative or legacy absolute). The returned error also names
// the path and winning track id.
var ErrVaultImportPathExists = errors.New("store: vault import path already exists")

// validateVaultImportRecord checks the non-SQL invariants before a transaction
// starts. The role uses the store-owned TrackRole validation; coordinates are
// nil for a movie and both present for an episode.
func validateVaultImportRecord(rec VaultImportRecord) (TrackRole, error) {
	if rec.Media.MediaType != "movie" && rec.Media.MediaType != "series" {
		return "", fmt.Errorf("store: vault import media type %q is not movie/series", rec.Media.MediaType)
	}
	if rec.Media.Title == "" {
		return "", errors.New("store: vault import media title is required")
	}
	role := rec.TrackRole.Effective()
	if !role.Valid() {
		return "", fmt.Errorf("store: vault import track role %q is not %q or %q",
			rec.TrackRole, TrackRoleArchival, TrackRoleReference)
	}
	if rec.LangISO2 == "" {
		return "", errors.New("store: vault import track needs a language")
	}
	if rec.FilePath == "" {
		return "", errors.New("store: vault import track needs a file path")
	}
	switch rec.Media.MediaType {
	case "movie":
		if rec.SeasonNumber != nil || rec.EpisodeNumber != nil {
			return "", errors.New("store: a vault import movie track cannot carry season/episode")
		}
	case "series":
		if rec.SeasonNumber == nil || rec.EpisodeNumber == nil {
			return "", errors.New("store: a vault import episode track needs season and episode")
		}
		if *rec.SeasonNumber < 0 || *rec.EpisodeNumber <= 0 {
			return "", fmt.Errorf("store: vault import episode coordinates %d/%d are invalid",
				*rec.SeasonNumber, *rec.EpisodeNumber)
		}
	}
	return role, nil
}

// ImportVaultTrack rebuilds one vault file's catalogue rows in a single
// transaction: reuse vault_media by identity (filling an empty imdb_id) or
// insert it, re-check path uniqueness and member-key ownership, insert one
// fresh active single-member vault_sets row with a fresh group_uuid, then
// insert one audio_tracks row in that set and same group. Any failure rolls
// back the whole row — no media, set or track is left behind.
func (s *Store) ImportVaultTrack(ctx context.Context, rec VaultImportRecord) (VaultImportResult, error) {
	role, err := validateVaultImportRecord(rec)
	if err != nil {
		return VaultImportResult{}, err
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return VaultImportResult{}, fmt.Errorf("store: begin vault import: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once committed

	if owner, found, err := vaultImportTrackByPath(ctx, tx, rec.FilePath, rec.LegacyFilePath); err != nil {
		return VaultImportResult{}, err
	} else if found {
		return VaultImportResult{},
			fmt.Errorf("%w: %s (track %d)", ErrVaultImportPathExists, owner.FilePath, owner.TrackID)
	}

	mediaID, err := vaultImportEnsureMedia(ctx, tx, rec.Media)
	if err != nil {
		return VaultImportResult{}, err
	}

	key := VaultSetMemberKey{
		VaultMediaID:  mediaID,
		SeasonNumber:  rec.SeasonNumber,
		EpisodeNumber: rec.EpisodeNumber,
		LangISO2:      rec.LangISO2,
		Variant:       rec.Variant,
	}
	if ownerSetID, err := vaultImportMemberOwnerTx(ctx, tx, key); err != nil {
		return VaultImportResult{}, err
	} else if ownerSetID > 0 {
		return VaultImportResult{}, VaultSetMemberExistsError(key, ownerSetID)
	}

	groupUUID, err := newVaultImportGroupUUID()
	if err != nil {
		return VaultImportResult{}, fmt.Errorf("store: generate vault import group uuid: %w", err)
	}
	setRes, err := tx.ExecContext(ctx, `
		INSERT INTO vault_sets
		    (group_uuid, vault_media_id, season_number, episode_number, state)
		VALUES (?, ?, ?, ?, ?)`,
		groupUUID, mediaID, nullableOptionalInt(rec.SeasonNumber),
		nullableOptionalInt(rec.EpisodeNumber), string(VaultSetActive))
	if err != nil {
		return VaultImportResult{}, fmt.Errorf("store: insert vault import set: %w", err)
	}
	setID, err := setRes.LastInsertId()
	if err != nil {
		return VaultImportResult{}, fmt.Errorf("store: vault import set id: %w", err)
	}

	var sourceFPS any
	if rec.SourceFPS > 0 {
		sourceFPS = rec.SourceFPS
	}
	trackRes, err := tx.ExecContext(ctx, `
		INSERT INTO audio_tracks
		    (vault_media_id, season_number, episode_number, group_uuid, lang_iso2,
		     lang_iso3, variant, is_original_lang, file_path, sha256, codec, channels,
		     channel_count, bitrate_bps, sample_rate, source_fps, duration_ms,
		     source_release_name, notes, import_queue_id, set_id, track_role,
		     source_codec, source_channel_count)
		VALUES (?, ?, ?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL, NULL,
		        NULL, ?, ?, NULL, NULL)`,
		mediaID, nullableOptionalInt(rec.SeasonNumber), nullableOptionalInt(rec.EpisodeNumber),
		groupUUID, rec.LangISO2, rec.Variant, rec.IsOriginalLang, rec.FilePath,
		rec.SHA256, rec.Codec, rec.Channels, rec.ChannelCount,
		nullableInt(rec.BitrateBPS), nullableInt(rec.SampleRate), sourceFPS,
		rec.DurationMS, setID, string(role))
	if err != nil {
		// A concurrent writer could have claimed the member key or path between
		// the in-tx pre-check and this insert; re-read both so the caller gets
		// the typed collision instead of the raw constraint error.
		if ownerSetID, lookupErr := vaultImportMemberOwnerTx(ctx, tx, key); lookupErr == nil && ownerSetID > 0 {
			return VaultImportResult{}, VaultSetMemberExistsError(key, ownerSetID)
		}
		if owner, found, lookupErr := vaultImportTrackByPath(ctx, tx, rec.FilePath, rec.LegacyFilePath); lookupErr == nil && found {
			return VaultImportResult{},
				fmt.Errorf("%w: %s (track %d)", ErrVaultImportPathExists, owner.FilePath, owner.TrackID)
		}
		return VaultImportResult{}, fmt.Errorf("store: insert vault import track %s: %w", rec.FilePath, err)
	}
	trackID, err := trackRes.LastInsertId()
	if err != nil {
		return VaultImportResult{}, fmt.Errorf("store: vault import track id: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return VaultImportResult{}, fmt.Errorf("store: commit vault import: %w", err)
	}
	return VaultImportResult{
		TrackID:      trackID,
		VaultMediaID: mediaID,
		SetID:        setID,
		GroupUUID:    groupUUID,
	}, nil
}

// vaultImportEnsureMedia reuses vault_media by identity inside tx (filling an
// empty imdb_id without overwriting a non-empty one) or inserts it including
// imdb_id, folder, year and original language.
func vaultImportEnsureMedia(ctx context.Context, q vaultImportDB, m VaultMediaRecord) (int64, error) {
	tmdb, tvdb := nullableID(m.TMDBID), nullableID(m.TVDBID)
	var (
		id           int64
		existingIMDB string
	)
	err := q.QueryRowContext(ctx,
		`SELECT id, COALESCE(imdb_id, '') FROM vault_media
		  WHERE media_type = ? AND tmdb_id IS ? AND tvdb_id IS ?`,
		m.MediaType, tmdb, tvdb).Scan(&id, &existingIMDB)
	switch {
	case err == nil:
		if existingIMDB == "" && m.IMDBID != "" {
			if _, err := q.ExecContext(ctx,
				`UPDATE vault_media SET imdb_id = ?
				  WHERE id = ? AND (imdb_id IS NULL OR imdb_id = '')`,
				m.IMDBID, id); err != nil {
				return 0, fmt.Errorf("store: fill vault media imdb id for import: %w", err)
			}
		}
		return id, nil
	case !errors.Is(err, sql.ErrNoRows):
		return 0, fmt.Errorf("store: read vault media for import: %w", err)
	}
	res, err := q.ExecContext(ctx,
		`INSERT INTO vault_media
		    (media_type, title, year, tmdb_id, tvdb_id, imdb_id,
		     original_language_iso2, vault_folder_path)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		m.MediaType, m.Title, nullableInt(m.Year), tmdb, tvdb, nullableText(m.IMDBID),
		nullableText(m.OriginalLanguageISO2), m.FolderPath)
	if err != nil {
		return 0, fmt.Errorf("store: insert vault media for import: %w", err)
	}
	id, err = res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: vault media id for import: %w", err)
	}
	return id, nil
}

// vaultImportMemberOwnerTx returns the id of the earliest set owning key in
// any state, or 0 when the key is free. It is the in-transaction mirror of
// VaultSetMemberOwner's query.
func vaultImportMemberOwnerTx(ctx context.Context, q vaultImportDB, key VaultSetMemberKey) (int64, error) {
	if key.VaultMediaID <= 0 {
		return 0, errors.New("store: a member key needs a vault media id")
	}
	if key.LangISO2 == "" {
		return 0, errors.New("store: a member key needs a language")
	}
	var setID int64
	err := q.QueryRowContext(ctx, `
		SELECT s.id
		  FROM audio_tracks t
		  JOIN vault_sets s ON s.id = t.set_id
		 WHERE t.vault_media_id = ?
		   AND COALESCE(t.season_number, -1) = COALESCE(?, -1)
		   AND COALESCE(t.episode_number, -1) = COALESCE(?, -1)
		   AND t.lang_iso2 = ? AND t.variant = ?
		 ORDER BY s.id LIMIT 1`,
		key.VaultMediaID, nullableOptionalInt(key.SeasonNumber),
		nullableOptionalInt(key.EpisodeNumber), key.LangISO2, key.Variant).Scan(&setID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: check vault import member key %s/%s: %w",
			key.LangISO2, key.Variant, err)
	}
	return setID, nil
}

func newVaultImportGroupUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}
