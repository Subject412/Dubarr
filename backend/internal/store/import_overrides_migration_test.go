package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// columnNullable reports whether table.column exists and allows NULL. It reads
// PRAGMA table_info so the assertion is against the schema SQLite actually
// built, not an assumed shape.
func columnNullable(t *testing.T, db *sql.DB, table, column string) bool {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatalf("pragma table_info(%s): %v", table, err)
	}
	defer rows.Close()
	found := false
	nullable := false
	for rows.Next() {
		var (
			cid        int
			name, typ  string
			notNull    int
			defaultVal sql.NullString
			pk         int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultVal, &pk); err != nil {
			t.Fatalf("scan table_info(%s): %v", table, err)
		}
		if name == column {
			found = true
			nullable = notNull == 0
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table_info(%s): %v", table, err)
	}
	if !found {
		t.Fatalf("%s.%s does not exist", table, column)
	}
	return nullable
}

// TestMigration0026AddsManualOverridesAndAirDate applies 0026 to a COPY of a
// database built with every earlier revision, so the pre-0026 fixture stays
// untouched. It pins the additive columns, their NULL default on existing rows,
// the picker index, preserved sentinels and the no-op re-run.
func TestMigration0026AddsManualOverridesAndAirDate(t *testing.T) {
	db := openPreMigrationsDB(t, 26) // every revision below 0026

	for _, col := range []struct{ table, column string }{
		{"import_queue", "override_series_id"},
		{"import_queue", "override_season_number"},
		{"import_queue", "override_episode_numbers_json"},
		{"arr_library_cache", "air_date"},
	} {
		if columnExists(t, db, col.table, col.column) {
			t.Fatalf("baseline already has %s.%s; it was not built pre-0026", col.table, col.column)
		}
	}
	var idxCount int
	if err := db.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_arr_cache_series_coord'`,
	).Scan(&idxCount); err != nil {
		t.Fatalf("look for pre-0026 index: %v", err)
	}
	if idxCount != 0 {
		t.Fatal("baseline already has idx_arr_cache_series_coord; it was not built pre-0026")
	}

	res, err := db.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES ('main', 'radarr', 'http://radarr.invalid', x'00', '0000', 1)`)
	if err != nil {
		t.Fatalf("seed arr instance: %v", err)
	}
	instanceID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("instance id: %v", err)
	}
	res, err = db.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, original_title, year, imdb_id, eligibility_status)
		 VALUES (?, 'movie', 501, 'Sentinel Movie', 'Original Sentinel', 2001, 'tt0000501', 'eligible')`,
		instanceID)
	if err != nil {
		t.Fatalf("seed pre-0026 cache row: %v", err)
	}
	cacheID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("cache id: %v", err)
	}
	res, err = db.Exec(
		`INSERT INTO import_queue
		 (source_file_path, filename, file_size, status, matched_library_cache_id,
		  parse_confidence, parsed_raw_json)
		 VALUES ('/watch/sentinel.mkv', 'sentinel.mkv', 1234, 'pending_approval', ?,
		         'exact', '{"identity":{"title":"Sentinel"}}')`,
		cacheID)
	if err != nil {
		t.Fatalf("seed pre-0026 queue row: %v", err)
	}
	queueID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("queue id: %v", err)
	}

	// Migrate a copy, never the seeded source.
	copyPath := filepath.Join(t.TempDir(), "copy.db")
	if _, err := db.Exec(`VACUUM INTO ?`, copyPath); err != nil {
		t.Fatalf("copy database: %v", err)
	}
	copied, err := sql.Open("sqlite", dsn(copyPath))
	if err != nil {
		t.Fatalf("open copied db: %v", err)
	}
	defer copied.Close()
	copied.SetMaxOpenConns(1)

	version, err := migrate(copied, embeddedMigrations)
	if err != nil {
		t.Fatalf("migrate copy: %v", err)
	}
	if want := latestMigrationVersion(t); version != want {
		t.Fatalf("migrated copy version = %d, want %d", version, want)
	}
	var recorded int
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 26`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 26: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 26 = %d, want 1", recorded)
	}
	var name string
	if err := copied.QueryRow(
		`SELECT name FROM schema_migrations WHERE version = 26`).Scan(&name); err != nil {
		t.Fatalf("read migration 26 name: %v", err)
	}
	if name != "manual_overrides" {
		t.Errorf("migration 26 name = %q, want manual_overrides", name)
	}

	newColumns := []struct{ table, column string }{
		{"import_queue", "override_series_id"},
		{"import_queue", "override_season_number"},
		{"import_queue", "override_episode_numbers_json"},
		{"arr_library_cache", "air_date"},
	}
	for _, col := range newColumns {
		if !columnExists(t, copied, col.table, col.column) {
			t.Errorf("%s.%s missing after 0026", col.table, col.column)
		} else if !columnNullable(t, copied, col.table, col.column) {
			t.Errorf("%s.%s is NOT NULL after 0026, want nullable", col.table, col.column)
		}
	}

	if err := copied.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_arr_cache_series_coord'`,
	).Scan(&idxCount); err != nil {
		t.Fatalf("look for idx_arr_cache_series_coord: %v", err)
	}
	if idxCount != 1 {
		t.Errorf("idx_arr_cache_series_coord count = %d, want 1", idxCount)
	}

	// Existing rows keep their sentinels and start with NULL in the new columns.
	var (
		filename, status, parseConfidence, parsedRaw string
		matchedCacheID                               int64
		overrideSeries, overrideSeason               sql.NullInt64
		overrideEpisodes                             sql.NullString
	)
	if err := copied.QueryRow(
		`SELECT filename, status, matched_library_cache_id, parse_confidence, parsed_raw_json,
		        override_series_id, override_season_number, override_episode_numbers_json
		 FROM import_queue WHERE id = ?`, queueID).
		Scan(&filename, &status, &matchedCacheID, &parseConfidence, &parsedRaw,
			&overrideSeries, &overrideSeason, &overrideEpisodes); err != nil {
		t.Fatalf("read migrated queue row: %v", err)
	}
	if filename != "sentinel.mkv" || status != "pending_approval" ||
		matchedCacheID != cacheID || parseConfidence != "exact" ||
		parsedRaw != `{"identity":{"title":"Sentinel"}}` {
		t.Errorf("queue sentinels changed: filename=%q status=%q match=%d confidence=%q raw=%q",
			filename, status, matchedCacheID, parseConfidence, parsedRaw)
	}
	if overrideSeries.Valid || overrideSeason.Valid || overrideEpisodes.Valid {
		t.Errorf("existing queue row new columns = (%+v, %+v, %+v), want NULL",
			overrideSeries, overrideSeason, overrideEpisodes)
	}

	var (
		title, original, imdb string
		year                  int
		airDate               sql.NullString
	)
	if err := copied.QueryRow(
		`SELECT title, original_title, year, imdb_id, air_date
		 FROM arr_library_cache WHERE id = ?`, cacheID).
		Scan(&title, &original, &year, &imdb, &airDate); err != nil {
		t.Fatalf("read migrated cache row: %v", err)
	}
	if title != "Sentinel Movie" || original != "Original Sentinel" ||
		year != 2001 || imdb != "tt0000501" {
		t.Errorf("cache sentinels changed: title=%q original=%q year=%d imdb=%q",
			title, original, year, imdb)
	}
	if airDate.Valid {
		t.Errorf("existing cache row air_date = %q, want NULL", airDate.String)
	}

	// The new columns are writable (season 0 is a real specials value).
	if _, err := copied.Exec(
		`UPDATE import_queue
		 SET override_series_id = 264, override_season_number = 0,
		     override_episode_numbers_json = '[3,4]'
		 WHERE id = ?`, queueID); err != nil {
		t.Fatalf("write queue overrides: %v", err)
	}
	if _, err := copied.Exec(
		`UPDATE arr_library_cache SET air_date = '2020-01-02' WHERE id = ?`, cacheID); err != nil {
		t.Fatalf("write cache air_date: %v", err)
	}
	if err := copied.QueryRow(
		`SELECT override_series_id, override_season_number, override_episode_numbers_json
		 FROM import_queue WHERE id = ?`, queueID).
		Scan(&overrideSeries, &overrideSeason, &overrideEpisodes); err != nil {
		t.Fatalf("read written queue overrides: %v", err)
	}
	if !overrideSeries.Valid || overrideSeries.Int64 != 264 ||
		!overrideSeason.Valid || overrideSeason.Int64 != 0 ||
		!overrideEpisodes.Valid || overrideEpisodes.String != "[3,4]" {
		t.Errorf("written queue overrides = (%+v, %+v, %+v)",
			overrideSeries, overrideSeason, overrideEpisodes)
	}
	if err := copied.QueryRow(
		`SELECT air_date FROM arr_library_cache WHERE id = ?`, cacheID).Scan(&airDate); err != nil {
		t.Fatalf("read written air_date: %v", err)
	}
	if !airDate.Valid || airDate.String != "2020-01-02" {
		t.Errorf("written air_date = %+v, want 2020-01-02", airDate)
	}

	// A second pass records nothing further and preserves the written values.
	again, err := migrate(copied, embeddedMigrations)
	if err != nil {
		t.Fatalf("re-running migrations: %v", err)
	}
	if again != version {
		t.Errorf("second pass version = %d, want %d", again, version)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 26`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 26 after restart: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 26 after restart = %d, want 1", recorded)
	}
	if err := copied.QueryRow(
		`SELECT override_series_id, override_season_number, override_episode_numbers_json
		 FROM import_queue WHERE id = ?`, queueID).
		Scan(&overrideSeries, &overrideSeason, &overrideEpisodes); err != nil {
		t.Fatalf("read queue overrides after restart: %v", err)
	}
	if !overrideSeries.Valid || overrideSeries.Int64 != 264 ||
		!overrideSeason.Valid || overrideSeason.Int64 != 0 ||
		!overrideEpisodes.Valid || overrideEpisodes.String != "[3,4]" {
		t.Errorf("queue overrides after restart = (%+v, %+v, %+v)",
			overrideSeries, overrideSeason, overrideEpisodes)
	}
}
