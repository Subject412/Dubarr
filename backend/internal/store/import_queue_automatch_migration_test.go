package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMigration0027AddsAutoMatchAttempts applies 0027 to a COPY of a database
// built with every earlier revision, so the pre-0027 fixture stays untouched.
// It pins the additive columns, their default 0/NULL on existing rows, the
// preserved sentinels, the eligibility index and the no-op re-run.
func TestMigration0027AddsAutoMatchAttempts(t *testing.T) {
	db := openPreMigrationsDB(t, 27) // every revision below 0027

	for _, column := range []string{"auto_match_attempts", "auto_match_last_attempt_at"} {
		if columnExists(t, db, "import_queue", column) {
			t.Fatalf("baseline already has import_queue.%s; it was not built pre-0027", column)
		}
	}
	var idxCount int
	if err := db.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_import_queue_auto_match'`,
	).Scan(&idxCount); err != nil {
		t.Fatalf("look for pre-0027 index: %v", err)
	}
	if idxCount != 0 {
		t.Fatal("baseline already has idx_import_queue_auto_match; it was not built pre-0027")
	}

	res, err := db.Exec(
		`INSERT INTO import_queue
		 (source_file_path, filename, file_size, status, parse_confidence, parsed_raw_json)
		 VALUES ('/watch/sentinel.mkv', 'sentinel.mkv', 1234, 'pending_approval',
		         'unmatched', '{"identity":{"title":"Sentinel"}}')`)
	if err != nil {
		t.Fatalf("seed pre-0027 queue row: %v", err)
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
	if version < 27 {
		t.Fatalf("migrated copy version = %d, want at least 27", version)
	}
	var recorded int
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 27`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 27: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 27 = %d, want 1", recorded)
	}
	var name string
	if err := copied.QueryRow(
		`SELECT name FROM schema_migrations WHERE version = 27`).Scan(&name); err != nil {
		t.Fatalf("read migration 27 name: %v", err)
	}
	if name != "auto_match_attempts" {
		t.Errorf("migration 27 name = %q, want auto_match_attempts", name)
	}

	for _, column := range []string{"auto_match_attempts", "auto_match_last_attempt_at"} {
		if !columnExists(t, copied, "import_queue", column) {
			t.Errorf("import_queue.%s missing after 0027", column)
		}
	}
	if columnNullable(t, copied, "import_queue", "auto_match_attempts") {
		t.Error("import_queue.auto_match_attempts is nullable after 0027, want NOT NULL")
	}
	if !columnNullable(t, copied, "import_queue", "auto_match_last_attempt_at") {
		t.Error("import_queue.auto_match_last_attempt_at is NOT NULL after 0027, want nullable")
	}

	if err := copied.QueryRow(
		`SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'idx_import_queue_auto_match'`,
	).Scan(&idxCount); err != nil {
		t.Fatalf("look for idx_import_queue_auto_match: %v", err)
	}
	if idxCount != 1 {
		t.Errorf("idx_import_queue_auto_match count = %d, want 1", idxCount)
	}

	// Existing rows keep their sentinels and start with 0 / NULL.
	var (
		filename, status, parseConfidence, parsedRaw string
		fileSize                                     int64
		attempts                                     int
		lastAttempt                                  string
	)
	if err := copied.QueryRow(
		`SELECT filename, file_size, status, parse_confidence, parsed_raw_json,
		        auto_match_attempts, COALESCE(auto_match_last_attempt_at, '')
		 FROM import_queue WHERE id = ?`, queueID).
		Scan(&filename, &fileSize, &status, &parseConfidence, &parsedRaw,
			&attempts, &lastAttempt); err != nil {
		t.Fatalf("read migrated queue row: %v", err)
	}
	if filename != "sentinel.mkv" || fileSize != 1234 || status != "pending_approval" ||
		parseConfidence != "unmatched" || parsedRaw != `{"identity":{"title":"Sentinel"}}` {
		t.Errorf("queue sentinels changed: filename=%q size=%d status=%q confidence=%q raw=%q",
			filename, fileSize, status, parseConfidence, parsedRaw)
	}
	if attempts != 0 {
		t.Errorf("existing row auto_match_attempts = %d, want default 0", attempts)
	}
	if lastAttempt != "" {
		t.Errorf("existing row auto_match_last_attempt_at = %q, want NULL", lastAttempt)
	}

	// The new columns are writable.
	if _, err := copied.Exec(
		`UPDATE import_queue
		 SET auto_match_attempts = 4, auto_match_last_attempt_at = '2026-02-03 04:05:06'
		 WHERE id = ?`, queueID); err != nil {
		t.Fatalf("write queue auto-match schedule: %v", err)
	}
	if err := copied.QueryRow(
		`SELECT auto_match_attempts, COALESCE(auto_match_last_attempt_at, '')
		 FROM import_queue WHERE id = ?`, queueID).Scan(&attempts, &lastAttempt); err != nil {
		t.Fatalf("read written auto-match schedule: %v", err)
	}
	if attempts != 4 || lastAttempt != "2026-02-03 04:05:06" {
		t.Errorf("written schedule = (%d, %q), want (4, 2026-02-03 04:05:06)", attempts, lastAttempt)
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
		`SELECT count(*) FROM schema_migrations WHERE version = 27`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 27 after restart: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 27 after restart = %d, want 1", recorded)
	}
	if err := copied.QueryRow(
		`SELECT auto_match_attempts, COALESCE(auto_match_last_attempt_at, '')
		 FROM import_queue WHERE id = ?`, queueID).Scan(&attempts, &lastAttempt); err != nil {
		t.Fatalf("read auto-match schedule after restart: %v", err)
	}
	if attempts != 4 || lastAttempt != "2026-02-03 04:05:06" {
		t.Errorf("schedule after restart = (%d, %q), want (4, 2026-02-03 04:05:06)", attempts, lastAttempt)
	}
}
