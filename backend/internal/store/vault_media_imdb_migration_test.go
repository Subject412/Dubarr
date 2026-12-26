package store

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMigration0029PersistsVaultMediaIMDBAndRetiresNaming applies 0029 to a
// copy of a database built with every earlier revision. It pins the
// vault_media.imdb_id column, the arr-mirror backfill (movies by tmdb_id,
// series by tvdb_id from episode rows, newest cache row wins, empty/NULL
// values ignored), the untouched unrelated rows, deletion of the retired
// vault.naming setting while other settings remain, forward-only bookkeeping
// and the schema.sql mirror invariant.
func TestMigration0029PersistsVaultMediaIMDBAndRetiresNaming(t *testing.T) {
	db := openPreMigrationsDB(t, 29) // every revision below 0029

	if columnExists(t, db, "vault_media", "imdb_id") {
		t.Fatal("baseline already has vault_media.imdb_id; it was not built pre-0029")
	}

	res, err := db.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES ('main', 'sonarr', 'http://sonarr.invalid', x'00', '0000', 1)`)
	if err != nil {
		t.Fatalf("seed arr instance: %v", err)
	}
	instanceID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("instance id: %v", err)
	}

	insertMedia := func(mediaType, title string, tmdbID, tvdbID sql.NullInt64) int64 {
		t.Helper()
		res, err := db.Exec(
			`INSERT INTO vault_media (media_type, title, tmdb_id, tvdb_id, vault_folder_path)
			 VALUES (?, ?, ?, ?, ?)`,
			mediaType, title, tmdbID, tvdbID, "/vault/"+title)
		if err != nil {
			t.Fatalf("insert vault media %q: %v", title, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("vault media id %q: %v", title, err)
		}
		return id
	}
	insertCache := func(mediaType string, externalID int64, tmdbID, tvdbID sql.NullInt64, imdb sql.NullString) int64 {
		t.Helper()
		res, err := db.Exec(
			`INSERT INTO arr_library_cache
			 (arr_instance_id, media_type, external_item_id, tmdb_id, tvdb_id, imdb_id,
			  title, eligibility_status)
			 VALUES (?, ?, ?, ?, ?, ?, 'Seed', 'eligible')`,
			instanceID, mediaType, externalID, tmdbID, tvdbID, imdb)
		if err != nil {
			t.Fatalf("insert cache %s row %d: %v", mediaType, externalID, err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			t.Fatalf("cache id: %v", err)
		}
		return id
	}

	movieSingle := insertMedia("movie", "Movie Single", sql.NullInt64{Int64: 101, Valid: true}, sql.NullInt64{})
	movieNewest := insertMedia("movie", "Movie Newest", sql.NullInt64{Int64: 102, Valid: true}, sql.NullInt64{})
	movieEmptyIMDB := insertMedia("movie", "Movie Empty", sql.NullInt64{Int64: 103, Valid: true}, sql.NullInt64{})
	movieNoCache := insertMedia("movie", "Movie No Cache", sql.NullInt64{Int64: 104, Valid: true}, sql.NullInt64{})
	seriesNewest := insertMedia("series", "Series Newest", sql.NullInt64{}, sql.NullInt64{Int64: 201, Valid: true})
	seriesEmptyIMDB := insertMedia("series", "Series Empty", sql.NullInt64{}, sql.NullInt64{Int64: 202, Valid: true})
	seriesCrossKind := insertMedia("series", "Series Cross Kind", sql.NullInt64{}, sql.NullInt64{Int64: 203, Valid: true})
	unrelated := insertMedia("movie", "Unrelated", sql.NullInt64{Int64: 999, Valid: true}, sql.NullInt64{})

	// Movie backfill: single row, newest wins, empty/NULL ignored, no cache left NULL.
	insertCache("movie", 1001, sql.NullInt64{Int64: 101, Valid: true}, sql.NullInt64{}, sql.NullString{String: " TT0101001 ", Valid: true})

	insertCache("movie", 1002, sql.NullInt64{Int64: 102, Valid: true}, sql.NullInt64{}, sql.NullString{String: "ttOLD102", Valid: true})
	insertCache("movie", 1003, sql.NullInt64{Int64: 102, Valid: true}, sql.NullInt64{}, sql.NullString{String: "ttNEW102", Valid: true})

	insertCache("movie", 1004, sql.NullInt64{Int64: 103, Valid: true}, sql.NullInt64{}, sql.NullString{})
	insertCache("movie", 1005, sql.NullInt64{Int64: 103, Valid: true}, sql.NullInt64{}, sql.NullString{String: "   ", Valid: true})

	// Series backfill uses episode rows keyed by the series tvdb_id; newest wins.
	insertCache("episode", 1006, sql.NullInt64{}, sql.NullInt64{Int64: 201, Valid: true}, sql.NullString{String: "ttOLD201", Valid: true})
	insertCache("episode", 1007, sql.NullInt64{}, sql.NullInt64{Int64: 201, Valid: true}, sql.NullString{String: "ttNEW201", Valid: true})
	insertCache("episode", 1008, sql.NullInt64{}, sql.NullInt64{Int64: 202, Valid: true}, sql.NullString{String: "", Valid: true})
	// A movie cache row with the same number never backfills a series.
	insertCache("movie", 1009, sql.NullInt64{Int64: 203, Valid: true}, sql.NullInt64{}, sql.NullString{String: "ttMOVIE203", Valid: true})

	if _, err := db.Exec(
		`INSERT INTO settings (key, value) VALUES
		 ('vault.naming', '{"template":"legacy"}'),
		 ('storage.paths', '{"vault_dir":"/vault"}')`); err != nil {
		t.Fatalf("seed settings: %v", err)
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

	all, err := loadMigrations(embeddedMigrations)
	if err != nil {
		t.Fatalf("load migrations: %v", err)
	}
	var target migration
	found := false
	for _, m := range all {
		if m.Version == 29 {
			target, found = m, true
		}
	}
	if !found {
		t.Fatal("migration 0029 is not embedded; the file must be migrations/0029_vault_media_imdb_and_retire_naming.sql")
	}
	if target.Name != "vault_media_imdb_and_retire_naming" {
		t.Errorf("migration 29 name = %q, want %q", target.Name, "vault_media_imdb_and_retire_naming")
	}

	version, err := migrate(copied, embeddedMigrations)
	if err != nil {
		t.Fatalf("migrate copy: %v", err)
	}
	if want := latestMigrationVersion(t); version != want {
		t.Fatalf("migrated copy version = %d, want %d", version, want)
	}
	if version < 29 {
		t.Fatalf("migrated copy version = %d, want at least 29", version)
	}
	if !columnExists(t, copied, "vault_media", "imdb_id") {
		t.Fatal("vault_media.imdb_id missing after 0029")
	}
	var recorded int
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 29`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 29: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 29 = %d, want 1", recorded)
	}

	readIMDB := func(id int64) sql.NullString {
		t.Helper()
		var imdb sql.NullString
		if err := copied.QueryRow(
			`SELECT imdb_id FROM vault_media WHERE id = ?`, id).Scan(&imdb); err != nil {
			t.Fatalf("read vault_media %d imdb_id: %v", id, err)
		}
		return imdb
	}
	checkIMDB := func(id int64, want string) {
		t.Helper()
		got := readIMDB(id)
		if want == "" {
			if got.Valid && got.String != "" {
				t.Errorf("vault_media %d imdb_id = %q, want empty/NULL", id, got.String)
			}
			return
		}
		if !got.Valid || got.String != want {
			t.Errorf("vault_media %d imdb_id = %+v, want %q", id, got, want)
		}
	}

	checkIMDB(movieSingle, "tt0101001")
	checkIMDB(movieNewest, "ttnew102")
	checkIMDB(movieEmptyIMDB, "")
	checkIMDB(movieNoCache, "")
	checkIMDB(seriesNewest, "ttnew201")
	checkIMDB(seriesEmptyIMDB, "")
	checkIMDB(seriesCrossKind, "")
	checkIMDB(unrelated, "")

	// Unrelated vault_media rows keep their other columns intact.
	var title, folder string
	if err := copied.QueryRow(
		`SELECT title, vault_folder_path FROM vault_media WHERE id = ?`, unrelated).
		Scan(&title, &folder); err != nil {
		t.Fatalf("read unrelated vault media: %v", err)
	}
	if title != "Unrelated" || folder != "/vault/Unrelated" {
		t.Errorf("unrelated vault media = (%q, %q), want preserved", title, folder)
	}

	// The retired setting is gone; other settings survive.
	var namingRows int
	if err := copied.QueryRow(
		`SELECT count(*) FROM settings WHERE key = 'vault.naming'`).Scan(&namingRows); err != nil {
		t.Fatalf("count vault.naming: %v", err)
	}
	if namingRows != 0 {
		t.Errorf("vault.naming rows = %d, want 0", namingRows)
	}
	var pathsValue string
	if err := copied.QueryRow(
		`SELECT value FROM settings WHERE key = 'storage.paths'`).Scan(&pathsValue); err != nil {
		t.Fatalf("read storage.paths: %v", err)
	}
	if pathsValue != `{"vault_dir":"/vault"}` {
		t.Errorf("storage.paths = %q, want the seeded value", pathsValue)
	}

	// Forward-only: a restart does not re-apply 0029 or reset the backfill.
	again, err := migrate(copied, embeddedMigrations)
	if err != nil {
		t.Fatalf("re-running migrations: %v", err)
	}
	if again != version {
		t.Errorf("second pass version = %d, want %d", again, version)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 29`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 29 after restart: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 29 after restart = %d, want 1", recorded)
	}
	checkIMDB(movieNewest, "ttnew102")

	// schema.sql mirrors 0001_initial.sql and must not grow the forward-only column.
	wantSchema, err := os.ReadFile(filepath.Join("migrations", "0001_initial.sql"))
	if err != nil {
		t.Fatalf("read 0001_initial.sql: %v", err)
	}
	gotSchema, err := os.ReadFile(filepath.Join("..", "..", "schema.sql"))
	if err != nil {
		t.Fatalf("read backend/schema.sql: %v", err)
	}
	if !bytes.Equal(gotSchema, wantSchema) {
		t.Error("backend/schema.sql drifted from internal/store/migrations/0001_initial.sql")
	}
	start := bytes.Index(gotSchema, []byte("CREATE TABLE IF NOT EXISTS vault_media ("))
	end := bytes.Index(gotSchema[start:], []byte(");"))
	if start < 0 || end < 0 || bytes.Contains(gotSchema[start:start+end], []byte("imdb_id")) {
		t.Error("schema.sql vault_media mentions imdb_id; 0029 is a forward migration only")
	}
	if !strings.Contains(string(gotSchema), "CREATE TABLE IF NOT EXISTS vault_media (") {
		t.Error("schema.sql is missing vault_media")
	}
}
