package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMigration0025AddsLibraryTitles applies 0025 to a COPY of a database built
// with every earlier revision, so the pre-0025 fixture stays untouched. It pins
// the table shape, indexes, primary/original backfill (original skipped when it
// equals primary), cache rows preserved, no-op re-run, and FK cascade.
func TestMigration0025AddsLibraryTitles(t *testing.T) {
	db := openPreMigrationsDB(t, 25) // every revision below 0025

	if tableExists(t, db, "arr_library_titles") {
		t.Fatal("baseline already has arr_library_titles; it was not built pre-0025")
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
		 (arr_instance_id, media_type, external_item_id, title, original_title, year, eligibility_status)
		 VALUES (?, 'movie', 1, 'Sentinel Movie', 'Original Sentinel', 2001, 'eligible')`,
		instanceID)
	if err != nil {
		t.Fatalf("seed pre-0025 movie row: %v", err)
	}
	movieID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("movie id: %v", err)
	}
	res, err = db.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, original_title,
		  year, season_number, episode_number, eligibility_status)
		 VALUES (?, 'episode', 2, 'Sentinel Episode', 'sentinel episode', 2002, 1, 2, 'eligible')`,
		instanceID)
	if err != nil {
		t.Fatalf("seed pre-0025 episode row: %v", err)
	}
	episodeID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("episode id: %v", err)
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
		`SELECT count(*) FROM schema_migrations WHERE version = 25`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 25: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 25 = %d, want 1", recorded)
	}
	var name string
	if err := copied.QueryRow(
		`SELECT name FROM schema_migrations WHERE version = 25`).Scan(&name); err != nil {
		t.Fatalf("read migration 25 name: %v", err)
	}
	if name != "library_titles" {
		t.Errorf("migration 25 name = %q, want library_titles", name)
	}

	if !tableExists(t, copied, "arr_library_titles") {
		t.Fatal("arr_library_titles missing after 0025")
	}
	for _, col := range []string{
		"id", "library_cache_id", "language", "title", "normalised_title", "source",
	} {
		if !columnExists(t, copied, "arr_library_titles", col) {
			t.Errorf("arr_library_titles.%s missing after 0025", col)
		}
	}
	for _, index := range []string{
		"idx_arr_library_titles_norm",
		"idx_arr_library_titles_cache",
		"idx_arr_cache_movie_year",
		"idx_arr_cache_episode_coord",
	} {
		var count int
		if err := copied.QueryRow(
			`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, index,
		).Scan(&count); err != nil {
			t.Fatalf("look for index %s: %v", index, err)
		}
		if count != 1 {
			t.Errorf("index %s missing after 0025", index)
		}
	}

	type titleRow struct {
		language, title, normalised, source string
	}
	rows, err := copied.Query(
		`SELECT library_cache_id, language, title, normalised_title, source
		 FROM arr_library_titles`)
	if err != nil {
		t.Fatalf("read backfilled titles: %v", err)
	}
	backfilled := map[[2]any]titleRow{}
	for rows.Next() {
		var (
			cacheID int64
			row     titleRow
		)
		if err := rows.Scan(&cacheID, &row.language, &row.title, &row.normalised, &row.source); err != nil {
			t.Fatalf("scan backfilled title: %v", err)
		}
		backfilled[[2]any{cacheID, row.source}] = row
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate backfilled titles: %v", err)
	}
	_ = rows.Close()

	if len(backfilled) != 3 {
		t.Fatalf("backfilled title rows = %d, want 3: %+v", len(backfilled), backfilled)
	}
	if got := backfilled[[2]any{movieID, "primary"}]; got != (titleRow{"", "Sentinel Movie", "sentinel movie", "primary"}) {
		t.Errorf("movie primary backfill = %+v", got)
	}
	if got := backfilled[[2]any{movieID, "original"}]; got != (titleRow{"", "Original Sentinel", "original sentinel", "original"}) {
		t.Errorf("movie original backfill = %+v", got)
	}
	if got := backfilled[[2]any{episodeID, "primary"}]; got != (titleRow{"", "Sentinel Episode", "sentinel episode", "primary"}) {
		t.Errorf("episode primary backfill = %+v", got)
	}
	if _, ok := backfilled[[2]any{episodeID, "original"}]; ok {
		t.Error("episode original backfill exists though it equals the primary title")
	}

	// The cached rows survive untouched.
	var (
		title, original string
		cacheRows       int
	)
	if err := copied.QueryRow(
		`SELECT title, original_title FROM arr_library_cache WHERE id = ?`, movieID,
	).Scan(&title, &original); err != nil {
		t.Fatalf("read migrated movie row: %v", err)
	}
	if title != "Sentinel Movie" || original != "Original Sentinel" {
		t.Errorf("migrated movie row = %q / %q, want sentinels preserved", title, original)
	}
	if err := copied.QueryRow(`SELECT count(*) FROM arr_library_cache`).Scan(&cacheRows); err != nil {
		t.Fatalf("count cache rows: %v", err)
	}
	if cacheRows != 2 {
		t.Errorf("cache rows after 0025 = %d, want 2", cacheRows)
	}

	// A second pass records nothing further and writes no extra title rows.
	again, err := migrate(copied, embeddedMigrations)
	if err != nil {
		t.Fatalf("re-running migrations: %v", err)
	}
	if again != version {
		t.Errorf("second pass version = %d, want %d", again, version)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 25`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 25 after restart: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 25 after restart = %d, want 1", recorded)
	}
	var titleCount int
	if err := copied.QueryRow(`SELECT count(*) FROM arr_library_titles`).Scan(&titleCount); err != nil {
		t.Fatalf("count titles after second migrate: %v", err)
	}
	if titleCount != 3 {
		t.Errorf("title rows after second migrate = %d, want 3", titleCount)
	}

	// FK PRAGMA on: deleting a cache row cascades its title rows only.
	var fk int
	if err := copied.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("foreign_keys = %d, want 1 for the cascade check", fk)
	}
	if _, err := copied.Exec(`DELETE FROM arr_library_cache WHERE id = ?`, movieID); err != nil {
		t.Fatalf("delete cache row: %v", err)
	}
	var movieTitles, episodeTitles int
	if err := copied.QueryRow(
		`SELECT count(*) FROM arr_library_titles WHERE library_cache_id = ?`, movieID).Scan(&movieTitles); err != nil {
		t.Fatalf("count movie titles after cascade: %v", err)
	}
	if movieTitles != 0 {
		t.Errorf("movie title rows after cache delete = %d, want 0 (cascade)", movieTitles)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM arr_library_titles WHERE library_cache_id = ?`, episodeID).Scan(&episodeTitles); err != nil {
		t.Fatalf("count episode titles after cascade: %v", err)
	}
	if episodeTitles != 1 {
		t.Errorf("episode title rows after movie delete = %d, want 1", episodeTitles)
	}
}
