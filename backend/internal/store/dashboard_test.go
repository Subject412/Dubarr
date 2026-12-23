package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

func openDashboardTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func insertDashboardInstance(t *testing.T, st *Store, name, kind string, enabled bool) int64 {
	t.Helper()
	flag := 0
	if enabled {
		flag = 1
	}
	res, err := st.DB.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, ?, 'http://arr.invalid', x'00', '0000', ?)`, name, kind, flag)
	if err != nil {
		t.Fatalf("insert arr instance %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("arr instance id: %v", err)
	}
	return id
}

func insertDashboardCacheRow(t *testing.T, st *Store, instanceID int64, mediaType string, externalID int64,
	seriesID sql.NullInt64, original string, audio []string, monitored bool) {
	t.Helper()
	audioJSON, err := json.Marshal(audio)
	if err != nil {
		t.Fatalf("marshal audio languages: %v", err)
	}
	monitoredFlag := 0
	if monitored {
		monitoredFlag = 1
	}
	if _, err := st.DB.Exec(
		`INSERT INTO arr_library_cache
		   (arr_instance_id, media_type, external_item_id, series_id, title,
		    original_language_iso2, audio_languages_json, monitored)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		instanceID, mediaType, externalID, seriesID, fmt.Sprintf("Title %d", externalID),
		original, string(audioJSON), monitoredFlag); err != nil {
		t.Fatalf("insert cache row %d: %v", externalID, err)
	}
}

func TestDashboardArrInstancesReturnsHealthAndDisabledFlag(t *testing.T) {
	st := openDashboardTestStore(t)
	ctx := context.Background()

	// Empty store still returns a non-nil slice.
	empty, err := st.DashboardArrInstances(ctx)
	if err != nil {
		t.Fatalf("DashboardArrInstances empty: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty DashboardArrInstances = %#v, want non-nil empty", empty)
	}

	enabledID := insertDashboardInstance(t, st, "Radarr", "radarr", true)
	disabledID := insertDashboardInstance(t, st, "Old Sonarr", "sonarr", false)
	insertDashboardCacheRow(t, st, enabledID, "movie", 1, sql.NullInt64{}, "ja", []string{"ja", "pl"}, true)
	if _, err := st.DB.Exec(
		`UPDATE arr_instances
		    SET last_sync_at = '2026-01-02 03:04:05', last_attempt_at = '2026-01-03 04:05:06',
		        last_sync_ok = 1, last_sync_error = NULL WHERE id = ?`, enabledID); err != nil {
		t.Fatalf("update instance health: %v", err)
	}

	rows, err := st.DashboardArrInstances(ctx)
	if err != nil {
		t.Fatalf("DashboardArrInstances: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	byID := map[int64]DashboardArrInstance{}
	for _, row := range rows {
		byID[row.ID] = row
	}
	radarr := byID[enabledID]
	if radarr.Kind != "radarr" || radarr.Name != "Radarr" || !radarr.Enabled {
		t.Errorf("radarr identity = %+v", radarr)
	}
	if !radarr.LastSyncAt.Valid || radarr.LastSyncAt.String == "" ||
		!radarr.LastAttemptAt.Valid || radarr.LastAttemptAt.String == "" ||
		!radarr.LastOK.Valid || !radarr.LastOK.Bool || radarr.LastError.Valid {
		t.Errorf("radarr health = %+v", radarr)
	}
	if radarr.ItemsSeen != 1 {
		t.Errorf("radarr items_seen = %d, want 1", radarr.ItemsSeen)
	}
	if got := byID[disabledID]; got.Enabled || got.Kind != "sonarr" {
		t.Errorf("disabled row = %+v, want Enabled=false sonarr", got)
	}
}

// TestDashboardArrInstancesMatchesArrLibraryHealth proves both health reads
// share one projection and ordering: same rows (disabled included in its place),
// same health fields and cache counts, and cache_items is the sum of them.
func TestDashboardArrInstancesMatchesArrLibraryHealth(t *testing.T) {
	st := openDashboardTestStore(t)
	ctx := context.Background()

	radarrB := insertDashboardInstance(t, st, "beta Radarr", "radarr", true)
	radarrA := insertDashboardInstance(t, st, "Alpha Radarr", "radarr", true)
	disabled := insertDashboardInstance(t, st, "Old Sonarr", "sonarr", false)
	insertDashboardCacheRow(t, st, radarrA, "movie", 1, sql.NullInt64{}, "ja", []string{"ja"}, true)
	insertDashboardCacheRow(t, st, radarrA, "movie", 2, sql.NullInt64{}, "en", []string{"en"}, false)
	insertDashboardCacheRow(t, st, disabled, "episode", 3, sql.NullInt64{Int64: 9, Valid: true}, "en", []string{"en"}, true)
	if _, err := st.DB.Exec(
		`UPDATE arr_instances
		    SET last_sync_at = '2026-01-02 03:04:05', last_attempt_at = '2026-01-03 04:05:06',
		        last_sync_ok = 1, last_sync_error = NULL WHERE id = ?`, radarrA); err != nil {
		t.Fatalf("update radarr health: %v", err)
	}
	if _, err := st.DB.Exec(
		`UPDATE arr_instances
		    SET last_attempt_at = '2026-01-04 05:06:07', last_sync_ok = 0,
		        last_sync_error = 'sonarr timeout' WHERE id = ?`, disabled); err != nil {
		t.Fatalf("update disabled health: %v", err)
	}

	dash, err := st.DashboardArrInstances(ctx)
	if err != nil {
		t.Fatalf("DashboardArrInstances: %v", err)
	}
	health, cacheItems, err := st.ArrLibraryHealth(ctx)
	if err != nil {
		t.Fatalf("ArrLibraryHealth: %v", err)
	}
	if len(dash) != 3 || len(health) != 3 {
		t.Fatalf("rows dashboard=%d health=%d, want 3 each", len(dash), len(health))
	}
	wantOrder := []int64{radarrA, radarrB, disabled}
	var sum int64
	for i, row := range dash {
		if row.ID != wantOrder[i] {
			t.Errorf("dashboard row %d id = %d, want %d (kind, lower(name), id)", i, row.ID, wantOrder[i])
		}
		h := health[i]
		if row.Kind != h.Kind || row.Name != h.Name || row.Enabled != h.Enabled ||
			row.LastSyncAt != h.LastSyncAt || row.LastAttemptAt != h.LastAttemptAt ||
			row.LastOK != h.LastOK || row.LastError != h.LastError ||
			row.ItemsSeen != h.ItemsSeen {
			t.Errorf("row %d disagrees: dashboard=%+v health=%+v", i, row, h)
		}
		sum += h.ItemsSeen
	}
	if cacheItems != sum || cacheItems != 3 {
		t.Errorf("cache_items = %d, sum = %d, want 3", cacheItems, sum)
	}
	if disabledRow := health[2]; disabledRow.Enabled || disabledRow.ItemsSeen != 1 ||
		!disabledRow.LastError.Valid || disabledRow.LastError.String != "sonarr timeout" {
		t.Errorf("disabled row = %+v, want enabled=false with its cache count and error", disabledRow)
	}
}

func TestDashboardCoverageRowsExcludesDisabledAndDecodesAudio(t *testing.T) {
	st := openDashboardTestStore(t)
	ctx := context.Background()

	enabledID := insertDashboardInstance(t, st, "Radarr", "radarr", true)
	disabledID := insertDashboardInstance(t, st, "Sonarr", "sonarr", false)
	insertDashboardCacheRow(t, st, enabledID, "movie", 10, sql.NullInt64{}, "ja", []string{"ja", "pol"}, true)
	insertDashboardCacheRow(t, st, enabledID, "episode", 11, sql.NullInt64{Int64: 77, Valid: true}, "en", []string{}, false)
	insertDashboardCacheRow(t, st, disabledID, "movie", 12, sql.NullInt64{}, "de", []string{"de"}, true)

	rows, err := st.DashboardCoverageRows(ctx)
	if err != nil {
		t.Fatalf("DashboardCoverageRows: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2 (disabled instance excluded): %+v", len(rows), rows)
	}
	byType := map[string]DashboardCoverageRow{}
	for _, row := range rows {
		if row.ArrInstanceID != enabledID {
			t.Errorf("row belongs to instance %d, want %d", row.ArrInstanceID, enabledID)
		}
		byType[row.MediaType] = row
	}
	movie := byType["movie"]
	if movie.MediaType != "movie" || movie.OriginalLanguageISO2 != "ja" || !movie.Monitored ||
		movie.SeriesID != 0 || !reflect.DeepEqual(movie.AudioLanguages, []string{"ja", "pol"}) {
		t.Errorf("movie row = %+v", movie)
	}
	episode := byType["episode"]
	if episode.MediaType != "episode" || episode.SeriesID != 77 || episode.OriginalLanguageISO2 != "en" ||
		episode.Monitored || episode.AudioLanguages == nil || len(episode.AudioLanguages) != 0 {
		t.Errorf("episode row = %+v", episode)
	}

	// A malformed audio_languages_json is an error, matching the library reads.
	if _, err := st.DB.Exec(`UPDATE arr_library_cache SET audio_languages_json = 'not-json'
	 WHERE arr_instance_id = ? AND media_type = 'movie'`, enabledID); err != nil {
		t.Fatalf("corrupt audio languages: %v", err)
	}
	if _, err := st.DashboardCoverageRows(ctx); err == nil {
		t.Error("DashboardCoverageRows with malformed audio JSON succeeded, want error")
	}
}

func TestDashboardCoverageRowsEmpty(t *testing.T) {
	st := openDashboardTestStore(t)
	rows, err := st.DashboardCoverageRows(context.Background())
	if err != nil {
		t.Fatalf("DashboardCoverageRows: %v", err)
	}
	if rows == nil || len(rows) != 0 {
		t.Fatalf("rows = %#v, want non-nil empty", rows)
	}
}

func TestDashboardVaultTrackPaths(t *testing.T) {
	st := openDashboardTestStore(t)
	ctx := context.Background()

	empty, err := st.DashboardVaultTrackPaths(ctx)
	if err != nil {
		t.Fatalf("DashboardVaultTrackPaths empty: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("empty paths = %#v, want non-nil empty", empty)
	}

	res, err := st.DB.Exec(
		`INSERT INTO vault_media (media_type, title, vault_folder_path) VALUES ('movie', 'Film', '/vault')`)
	if err != nil {
		t.Fatalf("insert vault media: %v", err)
	}
	mediaID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("vault media id: %v", err)
	}
	want := []string{
		"movies/Film/Film [Dubbing EAC3 5.1].pl.mka",
		"/legacy/absolute/Film.en.mka",
	}
	for i, path := range want {
		if _, err := st.DB.Exec(
			`INSERT INTO audio_tracks
			   (vault_media_id, group_uuid, lang_iso2, variant, file_path, sha256, codec, channels, channel_count)
			 VALUES (?, ?, ?, 'dubbing', ?, ?, 'eac3', '5.1', 6)`,
			mediaID, fmt.Sprintf("group-%d", i), []string{"pl", "en"}[i], path,
			fmt.Sprintf("sha-%d", i)); err != nil {
			t.Fatalf("insert track %d: %v", i, err)
		}
	}

	got, err := st.DashboardVaultTrackPaths(ctx)
	if err != nil {
		t.Fatalf("DashboardVaultTrackPaths: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("paths = %v, want %v", got, want)
	}
}
