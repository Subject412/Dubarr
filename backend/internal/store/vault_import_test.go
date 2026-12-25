package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
)

func vaultImportNewStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, context.Background()
}

func vaultImportInstance(t *testing.T, s *Store, ctx context.Context, name, kind string, enabled bool) int64 {
	t.Helper()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, ?, 'http://arr.invalid', x'00', '0000', ?)`, name, kind, enabled)
	if err != nil {
		t.Fatalf("insert arr instance %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("arr instance id: %v", err)
	}
	return id
}

type vaultImportCacheRow struct {
	instanceID    int64
	mediaType     string
	seriesID      int64
	tmdbID        int64
	tvdbID        int64
	imdbID        string
	title         string
	originalTitle string
	origLang      string
	year          int
	season        *int
	episode       *int
	episodeTitle  string
	mediaFolder   string
	targetFile    string
	lastSeenAt    string
}

func vaultImportCache(t *testing.T, s *Store, ctx context.Context, row vaultImportCacheRow) int64 {
	t.Helper()
	var next int64
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(external_item_id), 0) + 1 FROM arr_library_cache
		  WHERE arr_instance_id = ? AND media_type = ?`,
		row.instanceID, row.mediaType).Scan(&next); err != nil {
		t.Fatalf("next external item id: %v", err)
	}
	res, err := s.DB.ExecContext(ctx, `
		INSERT INTO arr_library_cache
		    (arr_instance_id, media_type, external_item_id, series_id, tmdb_id, tvdb_id,
		     imdb_id, title, original_title, original_language_iso2, year,
		     season_number, episode_number, episode_title, media_folder_path,
		     target_file_path, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		row.instanceID, row.mediaType, next, nullableID(row.seriesID), nullableID(row.tmdbID),
		nullableID(row.tvdbID), nullableText(row.imdbID), row.title,
		nullableText(row.originalTitle), nullableText(row.origLang), nullableInt(row.year),
		nullableOptionalInt(row.season), nullableOptionalInt(row.episode),
		nullableText(row.episodeTitle), nullableText(row.mediaFolder),
		nullableText(row.targetFile), nullableText(row.lastSeenAt))
	if err != nil {
		t.Fatalf("insert cache row %s: %v", row.title, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("cache row id: %v", err)
	}
	return id
}

func vaultImportCount(t *testing.T, s *Store, ctx context.Context, table string) int {
	t.Helper()
	var n int
	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

type vaultImportStoredMedia struct {
	ID               int64
	MediaType        string
	Title            string
	Year             sql.NullInt64
	TMDBID           sql.NullInt64
	TVDBID           sql.NullInt64
	IMDBID           sql.NullString
	OriginalLanguage sql.NullString
	Folder           string
}

func vaultImportReadMedia(t *testing.T, s *Store, ctx context.Context, id int64) vaultImportStoredMedia {
	t.Helper()
	var m vaultImportStoredMedia
	if err := s.DB.QueryRowContext(ctx, `
		SELECT id, media_type, title, year, tmdb_id, tvdb_id, imdb_id,
		       original_language_iso2, vault_folder_path
		  FROM vault_media WHERE id = ?`, id).Scan(
		&m.ID, &m.MediaType, &m.Title, &m.Year, &m.TMDBID, &m.TVDBID,
		&m.IMDBID, &m.OriginalLanguage, &m.Folder); err != nil {
		t.Fatalf("read vault media %d: %v", id, err)
	}
	return m
}

type vaultImportStoredSet struct {
	ID            int64
	GroupUUID     string
	VaultMediaID  int64
	Season        sql.NullInt64
	Episode       sql.NullInt64
	State         string
	ImportQueueID sql.NullInt64
	SourceLabel   sql.NullString
}

func vaultImportReadSet(t *testing.T, s *Store, ctx context.Context, id int64) vaultImportStoredSet {
	t.Helper()
	var set vaultImportStoredSet
	if err := s.DB.QueryRowContext(ctx, `
		SELECT id, group_uuid, vault_media_id, season_number, episode_number, state,
		       import_queue_id, source_label
		  FROM vault_sets WHERE id = ?`, id).Scan(
		&set.ID, &set.GroupUUID, &set.VaultMediaID, &set.Season, &set.Episode,
		&set.State, &set.ImportQueueID, &set.SourceLabel); err != nil {
		t.Fatalf("read vault set %d: %v", id, err)
	}
	return set
}

type vaultImportStoredTrack struct {
	ID                 int64
	VaultMediaID       int64
	Season             sql.NullInt64
	Episode            sql.NullInt64
	GroupUUID          string
	LangISO2           string
	LangISO3           sql.NullString
	Variant            string
	IsOriginalLang     int
	FilePath           string
	SHA256             string
	Codec              string
	Channels           string
	ChannelCount       int
	BitrateBPS         sql.NullInt64
	SampleRate         sql.NullInt64
	SourceFPS          sql.NullFloat64
	DurationMS         sql.NullInt64
	SourceReleaseName  sql.NullString
	Notes              sql.NullString
	ImportQueueID      sql.NullInt64
	SetID              sql.NullInt64
	TrackRole          string
	SourceCodec        sql.NullString
	SourceChannelCount sql.NullInt64
}

func vaultImportReadTrack(t *testing.T, s *Store, ctx context.Context, id int64) vaultImportStoredTrack {
	t.Helper()
	var tr vaultImportStoredTrack
	if err := s.DB.QueryRowContext(ctx, `
		SELECT id, vault_media_id, season_number, episode_number, group_uuid,
		       lang_iso2, lang_iso3, variant, is_original_lang, file_path, sha256,
		       codec, channels, channel_count, bitrate_bps, sample_rate, source_fps,
		       duration_ms, source_release_name, notes, import_queue_id, set_id,
		       track_role, source_codec, source_channel_count
		  FROM audio_tracks WHERE id = ?`, id).Scan(
		&tr.ID, &tr.VaultMediaID, &tr.Season, &tr.Episode, &tr.GroupUUID,
		&tr.LangISO2, &tr.LangISO3, &tr.Variant, &tr.IsOriginalLang, &tr.FilePath,
		&tr.SHA256, &tr.Codec, &tr.Channels, &tr.ChannelCount, &tr.BitrateBPS,
		&tr.SampleRate, &tr.SourceFPS, &tr.DurationMS, &tr.SourceReleaseName,
		&tr.Notes, &tr.ImportQueueID, &tr.SetID, &tr.TrackRole, &tr.SourceCodec,
		&tr.SourceChannelCount); err != nil {
		t.Fatalf("read audio track %d: %v", id, err)
	}
	return tr
}

func vaultImportMovieRecord() VaultImportRecord {
	return VaultImportRecord{
		Media: VaultMediaRecord{
			MediaType:            "movie",
			Title:                "Spirited Away",
			Year:                 2001,
			TMDBID:               129,
			IMDBID:               "tt0245429",
			OriginalLanguageISO2: "ja",
			FolderPath:           "movies/Spirited Away (2001) [tmdb-129]",
		},
		LangISO2:     "pl",
		Variant:      "dubbing",
		FilePath:     "movies/Spirited Away (2001) [tmdb-129] [imdb-tt0245429] [Dubbing] [Archival].pl.mka",
		SHA256:       "sha-spirited",
		Codec:        "eac3",
		Channels:     "5.1",
		ChannelCount: 6,
	}
}

func TestVaultImportReadiness(t *testing.T) {
	t.Run("fresh database not ready", func(t *testing.T) {
		s, ctx := vaultImportNewStore(t)
		r, err := s.VaultImportReadiness(ctx)
		if err != nil {
			t.Fatalf("VaultImportReadiness: %v", err)
		}
		if r.ArrConfigured || r.LibrarySynced || r.Ready() {
			t.Errorf("fresh readiness = %+v, want all false", r)
		}
		if ready, err := s.VaultImportReady(ctx); err != nil || ready {
			t.Errorf("VaultImportReady = (%v, %v), want (false, nil)", ready, err)
		}
	})

	t.Run("disabled instance does not count", func(t *testing.T) {
		s, ctx := vaultImportNewStore(t)
		inst := vaultImportInstance(t, s, ctx, "Removed", "radarr", false)
		vaultImportCache(t, s, ctx, vaultImportCacheRow{
			instanceID: inst, mediaType: "movie", tmdbID: 9, title: "Cached From Removed",
		})
		r, err := s.VaultImportReadiness(ctx)
		if err != nil {
			t.Fatalf("VaultImportReadiness: %v", err)
		}
		if r.ArrConfigured {
			t.Errorf("ArrConfigured = true with only a disabled instance")
		}
		if !r.LibrarySynced {
			t.Errorf("LibrarySynced = false with a cached row")
		}
		if r.Ready() {
			t.Errorf("Ready() = true with no enabled instance")
		}
	})

	t.Run("enabled instance without cache not ready", func(t *testing.T) {
		s, ctx := vaultImportNewStore(t)
		vaultImportInstance(t, s, ctx, "Radarr", "radarr", true)
		r, err := s.VaultImportReadiness(ctx)
		if err != nil {
			t.Fatalf("VaultImportReadiness: %v", err)
		}
		if !r.ArrConfigured || r.LibrarySynced || r.Ready() {
			t.Errorf("readiness = %+v, want ArrConfigured=true LibrarySynced=false", r)
		}
	})

	t.Run("failed last sync with cached rows stays ready", func(t *testing.T) {
		s, ctx := vaultImportNewStore(t)
		inst := vaultImportInstance(t, s, ctx, "Radarr", "radarr", true)
		vaultImportCache(t, s, ctx, vaultImportCacheRow{
			instanceID: inst, mediaType: "movie", tmdbID: 129, title: "Spirited Away",
		})
		if _, err := s.DB.ExecContext(ctx,
			`UPDATE arr_instances SET last_sync_ok = 0, last_sync_error = 'arr timed out' WHERE id = ?`,
			inst); err != nil {
			t.Fatalf("mark last sync failed: %v", err)
		}
		r, err := s.VaultImportReadiness(ctx)
		if err != nil {
			t.Fatalf("VaultImportReadiness: %v", err)
		}
		if !r.Ready() {
			t.Errorf("readiness = %+v, want ready despite failed last sync", r)
		}
		if ready, err := s.VaultImportReady(ctx); err != nil || !ready {
			t.Errorf("VaultImportReady = (%v, %v), want (true, nil)", ready, err)
		}
	})
}

func TestVaultImportMirrorLookups(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	enabled1 := vaultImportInstance(t, s, ctx, "Radarr 1", "radarr", true)
	enabled2 := vaultImportInstance(t, s, ctx, "Radarr 2", "radarr", true)
	disabled := vaultImportInstance(t, s, ctx, "Removed", "radarr", false)

	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled1, mediaType: "movie", tmdbID: 100, imdbID: "tt0000100",
		title: "Old", origLang: "en", year: 1999,
		mediaFolder: "/media/movies/Old", targetFile: "/media/movies/Old.mkv",
		lastSeenAt: "2026-01-01 00:00:00",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled1, mediaType: "movie", tmdbID: 100, imdbID: "tt0000100",
		title: "Never Seen", year: 1999,
		lastSeenAt: "",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled1, mediaType: "movie", tmdbID: 100, imdbID: " tt0000100 ",
		title: "New", origLang: "en", year: 2000,
		mediaFolder: "/media/movies/New", targetFile: "/media/movies/New.mkv",
		lastSeenAt: "2026-02-01 00:00:00",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled2, mediaType: "movie", tmdbID: 100, imdbID: "tt0000100",
		title: "Tie", origLang: "en", year: 2000,
		mediaFolder: "/media/movies/Tie", targetFile: "/media/movies/Tie.mkv",
		lastSeenAt: "2026-02-01 00:00:00",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: disabled, mediaType: "movie", tmdbID: 100, imdbID: "tt0000100",
		title: "Disabled", origLang: "en", year: 2020,
		lastSeenAt: "2026-12-01 00:00:00",
	})

	row, found, err := s.VaultImportMovieByTMDB(ctx, 100)
	if err != nil || !found {
		t.Fatalf("VaultImportMovieByTMDB = (found=%v, err=%v)", found, err)
	}
	if row.Title != "Tie" || row.MediaType != "movie" || row.TMDBID != 100 ||
		row.Year != 2000 || row.IMDBID != "tt0000100" ||
		row.OriginalLanguageISO2 != "en" ||
		row.TargetFilePath != "/media/movies/Tie.mkv" ||
		row.MediaFolderPath != "/media/movies/Tie" {
		t.Errorf("movie row = %+v", row)
	}
	if _, found, err := s.VaultImportMovieByTMDB(ctx, 999); err != nil || found {
		t.Errorf("missing movie = (found=%v, err=%v), want (false, nil)", found, err)
	}
	if _, found, err := s.VaultImportMovieByTMDB(ctx, 0); err != nil || found {
		t.Errorf("zero tmdb movie = (found=%v, err=%v), want (false, nil)", found, err)
	}

	season1, episode1 := 1, 1
	season2 := 1
	episode2 := 2
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled1, mediaType: "episode", seriesID: 3, tvdbID: 200,
		title: "Show", origLang: "en", year: 2010, season: &season1, episode: &episode1,
		imdbID: "tt0000200", mediaFolder: "/tv/Show", targetFile: "/tv/Show/S01E01.mkv",
		lastSeenAt: "2026-01-01 00:00:00",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled2, mediaType: "episode", seriesID: 3, tvdbID: 200,
		title: "Show", origLang: "en", year: 2010, season: &season1, episode: &episode1,
		imdbID: "tt0000200", mediaFolder: "/tv/Show2", targetFile: "/tv/Show2/S01E01.mkv",
		lastSeenAt: "2026-03-01 00:00:00",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled1, mediaType: "episode", seriesID: 3, tvdbID: 200,
		title: "Show", season: &season2, episode: &episode2,
		lastSeenAt: "2026-09-01 00:00:00",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: disabled, mediaType: "episode", seriesID: 3, tvdbID: 200,
		title: "Show Disabled", season: &season1, episode: &episode1,
		lastSeenAt: "2026-12-01 00:00:00",
	})

	episode, found, err := s.VaultImportEpisodeByTVDB(ctx, 200, 1, 1)
	if err != nil || !found {
		t.Fatalf("VaultImportEpisodeByTVDB = (found=%v, err=%v)", found, err)
	}
	if episode.Title != "Show" || episode.MediaType != "series" || episode.TVDBID != 200 ||
		episode.SeriesID != 3 || episode.MediaFolderPath != "/tv/Show2" ||
		episode.TargetFilePath != "/tv/Show2/S01E01.mkv" || episode.IMDBID != "tt0000200" {
		t.Errorf("episode row = %+v", episode)
	}
	if _, found, err := s.VaultImportEpisodeByTVDB(ctx, 200, 1, 3); err != nil || found {
		t.Errorf("missing episode = (found=%v, err=%v), want (false, nil)", found, err)
	}
	if _, found, err := s.VaultImportEpisodeByTVDB(ctx, 0, 1, 1); err != nil || found {
		t.Errorf("zero tvdb episode = (found=%v, err=%v), want (false, nil)", found, err)
	}

	series, found, err := s.VaultImportSeriesByTVDB(ctx, 200)
	if err != nil || !found {
		t.Fatalf("VaultImportSeriesByTVDB = (found=%v, err=%v)", found, err)
	}
	if series.MediaType != "series" || series.TVDBID != 200 || series.Title != "Show" ||
		series.SeriesID != 3 {
		t.Errorf("series row = %+v", series)
	}
	if _, found, err := s.VaultImportSeriesByTVDB(ctx, 999); err != nil || found {
		t.Errorf("missing series = (found=%v, err=%v), want (false, nil)", found, err)
	}
}

func TestVaultImportSearchTitles(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	enabled := vaultImportInstance(t, s, ctx, "Enabled", "radarr", true)
	disabled := vaultImportInstance(t, s, ctx, "Disabled", "radarr", false)

	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled, mediaType: "movie", tmdbID: 329865, imdbID: "tt2543164",
		title: "Arrival", year: 2016,
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled, mediaType: "movie", tmdbID: 808, title: "Shrek", year: 2001,
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: disabled, mediaType: "movie", tmdbID: 1, title: "Arrival Disabled",
		year: 2016,
	})
	season, episode := 1, 1
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled, mediaType: "episode", seriesID: 3, tvdbID: 81189,
		title: "The Office", originalTitle: "Biuro", year: 2005, season: &season,
		episode: &episode, imdbID: "tt0386676",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: enabled, mediaType: "episode", seriesID: 3, tvdbID: 81189,
		title: "The Office", year: 2005, season: &season, episode: &episode,
		imdbID: "tt0386676",
	})
	vaultImportCache(t, s, ctx, vaultImportCacheRow{
		instanceID: disabled, mediaType: "episode", seriesID: 9, tvdbID: 999,
		title: "Arrival Show", year: 2016, season: &season, episode: &episode,
	})

	items, err := s.SearchVaultImportTitles(ctx, "arr", 50)
	if err != nil {
		t.Fatalf("SearchVaultImportTitles: %v", err)
	}
	if len(items) != 1 || items[0].Title != "Arrival" || items[0].MediaType != "movie" ||
		items[0].TMDBID != 329865 || items[0].IMDBID != "tt2543164" {
		t.Errorf("search arr = %+v", items)
	}

	items, err = s.SearchVaultImportTitles(ctx, "", 50)
	if err != nil {
		t.Fatalf("SearchVaultImportTitles blank: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("blank search = %+v, want 3 items", items)
	}
	if items[0].Title != "Arrival" || items[0].MediaType != "movie" ||
		items[1].Title != "Shrek" || items[1].MediaType != "movie" ||
		items[2].Title != "The Office" || items[2].MediaType != "series" ||
		items[2].SeriesID != 3 || items[2].TVDBID != 81189 ||
		items[2].IMDBID != "tt0386676" {
		t.Errorf("ordered blank search = %+v", items)
	}

	items, err = s.SearchVaultImportTitles(ctx, "biuro", 50)
	if err != nil {
		t.Fatalf("SearchVaultImportTitles original title: %v", err)
	}
	if len(items) != 1 || items[0].MediaType != "series" || items[0].Title != "The Office" {
		t.Errorf("original title search = %+v", items)
	}

	items, err = s.SearchVaultImportTitles(ctx, "", 1)
	if err != nil {
		t.Fatalf("SearchVaultImportTitles limit: %v", err)
	}
	if len(items) != 1 || items[0].Title != "Arrival" {
		t.Errorf("limited search = %+v", items)
	}

	items, err = s.SearchVaultImportTitles(ctx, "no-such-title", 50)
	if err != nil {
		t.Fatalf("SearchVaultImportTitles no match: %v", err)
	}
	if items == nil || len(items) != 0 {
		t.Errorf("no-match search = %#v, want empty non-nil slice", items)
	}
}

func TestVaultImportCollisionQueries(t *testing.T) {
	s, ctx := vaultImportNewStore(t)

	mediaID, err := s.EnsureVaultMedia(ctx, VaultMediaRecord{
		MediaType: "movie", Title: "Arrival", TMDBID: 329865, FolderPath: "/vault/Arrival",
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia: %v", err)
	}
	relativeID, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "g-rel", LangISO2: "pl", Variant: "dubbing",
		FilePath: "movies/Arrival.pl.mka", SHA256: "sha-rel", Codec: "eac3",
		Channels: "5.1", ChannelCount: 6,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack relative: %v", err)
	}
	legacyID, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "g-legacy", LangISO2: "en", Variant: "original",
		FilePath: "/vault/legacy/Arrival.en.mka", SHA256: "sha-leg", Codec: "eac3",
		Channels: "5.1", ChannelCount: 6,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack legacy: %v", err)
	}

	owner, found, err := s.VaultImportTrackByPath(ctx, "movies/Arrival.pl.mka", "")
	if err != nil || !found || owner.TrackID != relativeID || owner.FilePath != "movies/Arrival.pl.mka" {
		t.Errorf("relative path owner = (%+v, %v, %v), want track %d", owner, found, err, relativeID)
	}
	owner, found, err = s.VaultImportTrackByPath(ctx, "", "/vault/legacy/Arrival.en.mka")
	if err != nil || !found || owner.TrackID != legacyID {
		t.Errorf("legacy absolute path owner = (%+v, %v, %v), want track %d", owner, found, err, legacyID)
	}
	owner, found, err = s.VaultImportTrackByPath(ctx, "movies/new.mka", "movies/Arrival.pl.mka")
	if err != nil || !found || owner.TrackID != relativeID {
		t.Errorf("legacy-argument match = (%+v, %v, %v), want track %d", owner, found, err, relativeID)
	}
	if _, found, err := s.VaultImportTrackByPath(ctx, "movies/missing.mka", ""); err != nil || found {
		t.Errorf("missing path = (found=%v, err=%v), want (false, nil)", found, err)
	}
	if _, found, err := s.VaultImportTrackByPath(ctx, "", ""); err != nil || found {
		t.Errorf("empty path = (found=%v, err=%v), want (false, nil)", found, err)
	}

	season, episode := 2, 5
	states := []VaultSetState{
		VaultSetActive, VaultSetInstalling, VaultSetRetiring,
		VaultSetSuperseded, VaultSetNeedsAttention,
	}
	variants := []string{"dubbing", "lektor", "original", "standard", "commentary"}
	for i, state := range states {
		setID := vaultImportInsertSet(t, s, ctx, VaultSetCreate{
			GroupUUID: "member-state-" + string(state), VaultMediaID: mediaID,
			SeasonNumber: &season, EpisodeNumber: &episode, State: VaultSetActive,
		})
		if _, err := s.DB.ExecContext(ctx,
			`UPDATE vault_sets SET state = ? WHERE id = ?`, string(state), setID); err != nil {
			t.Fatalf("force set %d state %s: %v", setID, state, err)
		}
		vaultImportInsertMember(t, s, ctx, setID, mediaID, &season, &episode, "pl", variants[i])
	}

	for i, state := range states {
		key := VaultSetMemberKey{
			VaultMediaID: mediaID, SeasonNumber: &season, EpisodeNumber: &episode,
			LangISO2: "pl", Variant: variants[i],
		}
		owner, found, err := s.VaultImportMemberOwner(ctx, key)
		if err != nil || !found {
			t.Fatalf("VaultImportMemberOwner %s = (found=%v, err=%v)", state, found, err)
		}
		if owner.SetState != state || owner.SetID <= 0 || owner.TrackID <= 0 {
			t.Errorf("member owner %s = %+v", state, owner)
		}
	}
	if _, found, err := s.VaultImportMemberOwner(ctx, VaultSetMemberKey{
		VaultMediaID: mediaID, SeasonNumber: &season, EpisodeNumber: &episode,
		LangISO2: "pl", Variant: "dubbing",
	}); err != nil || !found {
		t.Errorf("active member owner = (found=%v, err=%v)", found, err)
	}
	if _, found, err := s.VaultImportMemberOwner(ctx, VaultSetMemberKey{
		VaultMediaID: mediaID, SeasonNumber: &season, EpisodeNumber: &episode,
		LangISO2: "de", Variant: "dubbing",
	}); err != nil || found {
		t.Errorf("unknown member key = (found=%v, err=%v), want (false, nil)", found, err)
	}

	// A detached legacy row is outside the member index and never an owner.
	if _, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, GroupUUID: "g-legacy-row", LangISO2: "pl",
		Variant: "commentary", FilePath: "movies/legacy-row.pl.mka", SHA256: "sha-legacy-row",
		Codec: "eac3", Channels: "2.0", ChannelCount: 2,
	}); err != nil {
		t.Fatalf("RecordVaultTrack detached: %v", err)
	}

	existing, found, err := s.VaultImportMediaIDByIdentity(ctx, "movie", 329865, 0)
	if err != nil || !found || existing != mediaID {
		t.Errorf("media identity = (%d, %v, %v), want (%d, true, nil)", existing, found, err, mediaID)
	}
	if _, found, err := s.VaultImportMediaIDByIdentity(ctx, "movie", 999, 0); err != nil || found {
		t.Errorf("missing media identity = (found=%v, err=%v), want (false, nil)", found, err)
	}
	if _, _, err := s.VaultImportMediaIDByIdentity(ctx, "episode", 1, 0); err == nil {
		t.Errorf("invalid media type accepted")
	}
}

func vaultImportInsertSet(t *testing.T, s *Store, ctx context.Context, c VaultSetCreate) int64 {
	t.Helper()
	rec, err := s.CreateVaultSet(ctx, c)
	if err != nil {
		t.Fatalf("CreateVaultSet %s: %v", c.GroupUUID, err)
	}
	return rec.ID
}

func vaultImportInsertMember(t *testing.T, s *Store, ctx context.Context, setID, mediaID int64, season, episode *int, lang, variant string) int64 {
	t.Helper()
	if _, err := s.RecordVaultTrack(ctx, VaultTrackRecord{
		VaultMediaID: mediaID, SeasonNumber: season, EpisodeNumber: episode,
		GroupUUID: "group-" + variant, LangISO2: lang, Variant: variant,
		FilePath: "/vault/" + variant + "-" + lang + ".mka", SHA256: "sha-" + variant,
		Codec: "eac3", Channels: "2.0", ChannelCount: 2, SetID: setID,
	}); err != nil {
		t.Fatalf("RecordVaultTrack member %s/%s: %v", lang, variant, err)
	}
	return setID
}

func TestVaultImportCreatesOrphanMovieRows(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	rec := vaultImportMovieRecord()
	rec.TrackRole = TrackRoleReference

	res, err := s.ImportVaultTrack(ctx, rec)
	if err != nil {
		t.Fatalf("ImportVaultTrack: %v", err)
	}
	if res.TrackID <= 0 || res.VaultMediaID <= 0 || res.SetID <= 0 || res.GroupUUID == "" {
		t.Fatalf("result = %+v", res)
	}

	media := vaultImportReadMedia(t, s, ctx, res.VaultMediaID)
	if media.MediaType != "movie" || media.Title != "Spirited Away" ||
		!media.Year.Valid || media.Year.Int64 != 2001 ||
		!media.TMDBID.Valid || media.TMDBID.Int64 != 129 ||
		media.TVDBID.Valid ||
		!media.IMDBID.Valid || media.IMDBID.String != "tt0245429" ||
		!media.OriginalLanguage.Valid || media.OriginalLanguage.String != "ja" ||
		media.Folder != "movies/Spirited Away (2001) [tmdb-129]" {
		t.Errorf("stored media = %+v", media)
	}

	set := vaultImportReadSet(t, s, ctx, res.SetID)
	if set.GroupUUID != res.GroupUUID || set.VaultMediaID != res.VaultMediaID ||
		set.Season.Valid || set.Episode.Valid || set.State != string(VaultSetActive) ||
		set.ImportQueueID.Valid || set.SourceLabel.Valid {
		t.Errorf("stored set = %+v", set)
	}

	track := vaultImportReadTrack(t, s, ctx, res.TrackID)
	if track.VaultMediaID != res.VaultMediaID || track.Season.Valid || track.Episode.Valid ||
		track.GroupUUID != res.GroupUUID || track.LangISO2 != "pl" ||
		track.LangISO3.Valid || track.Variant != "dubbing" || track.IsOriginalLang != 0 ||
		track.FilePath != rec.FilePath || track.SHA256 != "sha-spirited" ||
		track.Codec != "eac3" || track.Channels != "5.1" || track.ChannelCount != 6 ||
		track.BitrateBPS.Valid || track.SampleRate.Valid || track.SourceFPS.Valid ||
		!track.DurationMS.Valid || track.DurationMS.Int64 != 0 ||
		track.SourceReleaseName.Valid || track.Notes.Valid || track.ImportQueueID.Valid ||
		!track.SetID.Valid || track.SetID.Int64 != res.SetID ||
		track.TrackRole != string(TrackRoleReference) || track.SourceCodec.Valid ||
		track.SourceChannelCount.Valid {
		t.Errorf("stored track = %+v", track)
	}

	if got := vaultImportCount(t, s, ctx, "vault_media"); got != 1 {
		t.Errorf("vault_media count = %d, want 1", got)
	}
	if got := vaultImportCount(t, s, ctx, "vault_sets"); got != 1 {
		t.Errorf("vault_sets count = %d, want 1", got)
	}
	if got := vaultImportCount(t, s, ctx, "audio_tracks"); got != 1 {
		t.Errorf("audio_tracks count = %d, want 1", got)
	}
}

func TestVaultImportReusesMatchedMediaAndFillsIMDB(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	existingID, err := s.EnsureVaultMedia(ctx, VaultMediaRecord{
		MediaType: "movie", Title: "Matched", Year: 2000, TMDBID: 55,
		OriginalLanguageISO2: "en", FolderPath: "/vault/Matched",
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia: %v", err)
	}

	rec := vaultImportMovieRecord()
	rec.Media = VaultMediaRecord{
		MediaType: "movie", Title: "Mirror Title", Year: 1999, TMDBID: 55,
		IMDBID: "tt1234567", OriginalLanguageISO2: "fr", FolderPath: "/vault/Other",
	}
	res1, err := s.ImportVaultTrack(ctx, rec)
	if err != nil {
		t.Fatalf("ImportVaultTrack first: %v", err)
	}
	if res1.VaultMediaID != existingID {
		t.Errorf("reused media id = %d, want %d", res1.VaultMediaID, existingID)
	}
	media := vaultImportReadMedia(t, s, ctx, existingID)
	if media.Title != "Matched" || !media.Year.Valid || media.Year.Int64 != 2000 ||
		!media.TMDBID.Valid || media.TMDBID.Int64 != 55 ||
		!media.IMDBID.Valid || media.IMDBID.String != "tt1234567" ||
		!media.OriginalLanguage.Valid || media.OriginalLanguage.String != "en" ||
		media.Folder != "/vault/Matched" {
		t.Errorf("matched media after fill = %+v", media)
	}

	rec2 := rec
	rec2.Media.IMDBID = "tt9999999"
	rec2.Variant = "lektor"
	rec2.FilePath = "movies/Matched [Lektor].pl.mka"
	res2, err := s.ImportVaultTrack(ctx, rec2)
	if err != nil {
		t.Fatalf("ImportVaultTrack second: %v", err)
	}
	if res2.VaultMediaID != existingID {
		t.Errorf("second media id = %d, want %d", res2.VaultMediaID, existingID)
	}
	media = vaultImportReadMedia(t, s, ctx, existingID)
	if !media.IMDBID.Valid || media.IMDBID.String != "tt1234567" {
		t.Errorf("non-empty imdb id was overwritten: %+v", media.IMDBID)
	}
	if res1.SetID == res2.SetID || res1.GroupUUID == res2.GroupUUID {
		t.Errorf("imports shared set/group: %+v vs %+v", res1, res2)
	}
	if got := vaultImportCount(t, s, ctx, "vault_media"); got != 1 {
		t.Errorf("vault_media count = %d, want 1", got)
	}
	if got := vaultImportCount(t, s, ctx, "vault_sets"); got != 2 {
		t.Errorf("vault_sets count = %d, want 2", got)
	}
	for _, id := range []int64{res1.SetID, res2.SetID} {
		var members int
		if err := s.DB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM audio_tracks WHERE set_id = ?`, id).Scan(&members); err != nil {
			t.Fatalf("count members of set %d: %v", id, err)
		}
		if members != 1 {
			t.Errorf("set %d member count = %d, want 1", id, members)
		}
	}
}

func TestVaultImportCreatesEpisodeRowsAndFreshGroups(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	season, episode := 2, 3
	rec := VaultImportRecord{
		Media: VaultMediaRecord{
			MediaType: "series", Title: "The Office", Year: 2005, TVDBID: 81189,
			IMDBID: "tt0386676", OriginalLanguageISO2: "en",
			FolderPath: "TV/The Office [tvdb-81189]",
		},
		SeasonNumber:  &season,
		EpisodeNumber: &episode,
		LangISO2:      "pl",
		Variant:       "lektor",
		FilePath:      "TV/The Office [tvdb-81189]/The Office - S02E03 [tvdb-81189] [Lektor] [Archival].pl.mka",
		SHA256:        "sha-office",
		Codec:         "ac3",
		Channels:      "2.0",
		ChannelCount:  2,
		BitrateBPS:    640000,
		SampleRate:    48000,
		SourceFPS:     23.976,
		DurationMS:    1234,
	}
	res, err := s.ImportVaultTrack(ctx, rec)
	if err != nil {
		t.Fatalf("ImportVaultTrack episode: %v", err)
	}
	media := vaultImportReadMedia(t, s, ctx, res.VaultMediaID)
	if media.MediaType != "series" || media.TVDBID.Valid == false || media.TVDBID.Int64 != 81189 ||
		media.TMDBID.Valid || !media.Year.Valid || media.Year.Int64 != 2005 ||
		!media.IMDBID.Valid || media.IMDBID.String != "tt0386676" {
		t.Errorf("stored series media = %+v", media)
	}
	set := vaultImportReadSet(t, s, ctx, res.SetID)
	if !set.Season.Valid || set.Season.Int64 != 2 || !set.Episode.Valid || set.Episode.Int64 != 3 {
		t.Errorf("stored episode set = %+v", set)
	}
	track := vaultImportReadTrack(t, s, ctx, res.TrackID)
	if !track.Season.Valid || track.Season.Int64 != 2 ||
		!track.Episode.Valid || track.Episode.Int64 != 3 ||
		track.TrackRole != string(TrackRoleArchival) ||
		!track.BitrateBPS.Valid || track.BitrateBPS.Int64 != 640000 ||
		!track.SampleRate.Valid || track.SampleRate.Int64 != 48000 ||
		!track.SourceFPS.Valid || track.SourceFPS.Float64 != 23.976 ||
		!track.DurationMS.Valid || track.DurationMS.Int64 != 1234 ||
		track.GroupUUID != res.GroupUUID {
		t.Errorf("stored episode track = %+v", track)
	}

	rec2 := rec
	rec2.Variant = "dubbing"
	rec2.FilePath = "TV/The Office [tvdb-81189]/The Office - S02E03 [tvdb-81189] [Dubbing] [Archival].pl.mka"
	rec2.SourceFPS = 0
	rec2.BitrateBPS = 0
	rec2.SampleRate = 0
	res2, err := s.ImportVaultTrack(ctx, rec2)
	if err != nil {
		t.Fatalf("ImportVaultTrack second episode: %v", err)
	}
	if res2.VaultMediaID != res.VaultMediaID {
		t.Errorf("series identity not reused: %d vs %d", res2.VaultMediaID, res.VaultMediaID)
	}
	if res2.SetID == res.SetID || res2.GroupUUID == res.GroupUUID {
		t.Errorf("episode imports shared set/group: %+v vs %+v", res2, res)
	}
	if set2 := vaultImportReadSet(t, s, ctx, res2.SetID); set2.GroupUUID != res2.GroupUUID ||
		set2.VaultMediaID != res.VaultMediaID {
		t.Errorf("second episode set = %+v", set2)
	}
	if got := vaultImportCount(t, s, ctx, "vault_media"); got != 1 {
		t.Errorf("vault_media count = %d, want 1", got)
	}
	if got := vaultImportCount(t, s, ctx, "vault_sets"); got != 2 {
		t.Errorf("vault_sets count = %d, want 2", got)
	}
}

func TestVaultImportDuplicateMemberRollsBack(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	first := vaultImportMovieRecord()
	first.Media.IMDBID = ""
	res, err := s.ImportVaultTrack(ctx, first)
	if err != nil {
		t.Fatalf("ImportVaultTrack first: %v", err)
	}
	media := vaultImportReadMedia(t, s, ctx, res.VaultMediaID)
	if media.IMDBID.Valid {
		t.Fatalf("seed media imdb = %q, want NULL", media.IMDBID.String)
	}

	second := first
	second.Media.IMDBID = "tt7777777"
	second.FilePath = "movies/other-copy.pl.mka"
	if _, err := s.ImportVaultTrack(ctx, second); !errors.Is(err, ErrVaultSetMemberExists) {
		t.Fatalf("duplicate member error = %v, want ErrVaultSetMemberExists", err)
	}

	if got := vaultImportCount(t, s, ctx, "vault_media"); got != 1 {
		t.Errorf("vault_media count = %d, want 1", got)
	}
	if got := vaultImportCount(t, s, ctx, "vault_sets"); got != 1 {
		t.Errorf("vault_sets count = %d, want 1", got)
	}
	if got := vaultImportCount(t, s, ctx, "audio_tracks"); got != 1 {
		t.Errorf("audio_tracks count = %d, want 1", got)
	}
	media = vaultImportReadMedia(t, s, ctx, res.VaultMediaID)
	if media.IMDBID.Valid {
		t.Errorf("rollback left imdb fill behind: %q", media.IMDBID.String)
	}
	if owner, found, err := s.VaultImportTrackByPath(ctx, second.FilePath, ""); err != nil || found {
		t.Errorf("rolled-back path %q found=%v err=%v owner=%+v", second.FilePath, found, err, owner)
	}
}

func TestVaultImportDuplicatePathRollsBack(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	first := vaultImportMovieRecord()
	res, err := s.ImportVaultTrack(ctx, first)
	if err != nil {
		t.Fatalf("ImportVaultTrack first: %v", err)
	}

	dup := vaultImportMovieRecord()
	dup.Media.Title = "Another Movie"
	dup.Media.TMDBID = 999
	dup.Media.IMDBID = ""
	dup.LangISO2 = "en"
	dup.Variant = "original"
	dup.FilePath = first.FilePath
	if _, err := s.ImportVaultTrack(ctx, dup); !errors.Is(err, ErrVaultImportPathExists) {
		t.Fatalf("duplicate relative path error = %v, want ErrVaultImportPathExists", err)
	} else if !strings.Contains(err.Error(), first.FilePath) {
		t.Errorf("duplicate path error %q does not name path", err)
	}
	if _, found, err := s.VaultImportMediaIDByIdentity(ctx, "movie", 999, 0); err != nil || found {
		t.Errorf("duplicate path inserted media: found=%v err=%v", found, err)
	}

	legacy := vaultImportMovieRecord()
	legacy.Media.Title = "Legacy Movie"
	legacy.Media.TMDBID = 1000
	legacy.Media.IMDBID = ""
	legacy.LangISO2 = "en"
	legacy.Variant = "original"
	legacy.FilePath = "/vault/legacy/Old Movie.en.mka"
	legacyRes, err := s.ImportVaultTrack(ctx, legacy)
	if err != nil {
		t.Fatalf("ImportVaultTrack legacy: %v", err)
	}

	dupLegacy := vaultImportMovieRecord()
	dupLegacy.Media.Title = "New Movie"
	dupLegacy.Media.TMDBID = 1001
	dupLegacy.Media.IMDBID = ""
	dupLegacy.LangISO2 = "en"
	dupLegacy.Variant = "original"
	dupLegacy.FilePath = "movies/new-movie.en.mka"
	dupLegacy.LegacyFilePath = legacy.FilePath
	if _, err := s.ImportVaultTrack(ctx, dupLegacy); !errors.Is(err, ErrVaultImportPathExists) {
		t.Fatalf("legacy absolute path error = %v, want ErrVaultImportPathExists", err)
	}

	dupRelativeAsLegacy := vaultImportMovieRecord()
	dupRelativeAsLegacy.Media.Title = "Another New Movie"
	dupRelativeAsLegacy.Media.TMDBID = 1002
	dupRelativeAsLegacy.Media.IMDBID = ""
	dupRelativeAsLegacy.LangISO2 = "en"
	dupRelativeAsLegacy.Variant = "original"
	dupRelativeAsLegacy.FilePath = "movies/another-new-movie.en.mka"
	dupRelativeAsLegacy.LegacyFilePath = first.FilePath
	if _, err := s.ImportVaultTrack(ctx, dupRelativeAsLegacy); !errors.Is(err, ErrVaultImportPathExists) {
		t.Fatalf("relative path via legacy argument error = %v, want ErrVaultImportPathExists", err)
	}

	if got := vaultImportCount(t, s, ctx, "vault_media"); got != 2 {
		t.Errorf("vault_media count = %d, want 2", got)
	}
	if got := vaultImportCount(t, s, ctx, "vault_sets"); got != 2 {
		t.Errorf("vault_sets count = %d, want 2", got)
	}
	if got := vaultImportCount(t, s, ctx, "audio_tracks"); got != 2 {
		t.Errorf("audio_tracks count = %d, want 2", got)
	}
	if res.SetID == legacyRes.SetID {
		t.Errorf("legacy import reused set %d", res.SetID)
	}
}

func TestVaultImportInsertFailureRollsBack(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	rec := vaultImportMovieRecord()
	rec.Variant = "bogus"
	if _, err := s.ImportVaultTrack(ctx, rec); err == nil {
		t.Fatal("ImportVaultTrack with invalid variant succeeded, want CHECK failure")
	}
	if got := vaultImportCount(t, s, ctx, "vault_media"); got != 0 {
		t.Errorf("vault_media count = %d after failed insert, want 0", got)
	}
	if got := vaultImportCount(t, s, ctx, "vault_sets"); got != 0 {
		t.Errorf("vault_sets count = %d after failed insert, want 0", got)
	}
	if got := vaultImportCount(t, s, ctx, "audio_tracks"); got != 0 {
		t.Errorf("audio_tracks count = %d after failed insert, want 0", got)
	}
	if _, found, err := s.VaultImportMediaIDByIdentity(ctx, "movie", rec.Media.TMDBID, 0); err != nil || found {
		t.Errorf("failed insert left media row: found=%v err=%v", found, err)
	}
}

func TestVaultImportRejectsInvalidRecords(t *testing.T) {
	s, ctx := vaultImportNewStore(t)
	season, episode := 1, 2
	negativeSeason := -1
	zeroEpisode := 0

	cases := []struct {
		name   string
		mutate func(*VaultImportRecord)
	}{
		{"invalid role", func(r *VaultImportRecord) { r.TrackRole = TrackRole("bogus") }},
		{"invalid media type", func(r *VaultImportRecord) { r.Media.MediaType = "episode" }},
		{"empty title", func(r *VaultImportRecord) { r.Media.Title = "" }},
		{"movie with coordinates", func(r *VaultImportRecord) {
			r.SeasonNumber = &season
			r.EpisodeNumber = &episode
		}},
		{"series missing episode", func(r *VaultImportRecord) {
			r.Media.MediaType = "series"
			r.Media.TVDBID = 1
			r.SeasonNumber = &season
			r.EpisodeNumber = nil
		}},
		{"series negative season", func(r *VaultImportRecord) {
			r.Media.MediaType = "series"
			r.Media.TVDBID = 1
			r.SeasonNumber = &negativeSeason
			r.EpisodeNumber = &episode
		}},
		{"series zero episode", func(r *VaultImportRecord) {
			r.Media.MediaType = "series"
			r.Media.TVDBID = 1
			r.SeasonNumber = &season
			r.EpisodeNumber = &zeroEpisode
		}},
		{"empty language", func(r *VaultImportRecord) { r.LangISO2 = "" }},
		{"empty path", func(r *VaultImportRecord) { r.FilePath = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := vaultImportMovieRecord()
			tc.mutate(&rec)
			if _, err := s.ImportVaultTrack(ctx, rec); err == nil {
				t.Fatalf("ImportVaultTrack accepted invalid record: %+v", rec)
			}
		})
	}
	if got := vaultImportCount(t, s, ctx, "vault_media"); got != 0 {
		t.Errorf("vault_media count = %d, want 0", got)
	}
	if got := vaultImportCount(t, s, ctx, "vault_sets"); got != 0 {
		t.Errorf("vault_sets count = %d, want 0", got)
	}
	if got := vaultImportCount(t, s, ctx, "audio_tracks"); got != 0 {
		t.Errorf("audio_tracks count = %d, want 0", got)
	}
}
