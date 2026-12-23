package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

// TestMigration0024RenamesDonorColumns applies 0024 to a COPY of a database
// built with every earlier revision, so the pre-0024 fixture stays untouched.
// It pins that the upgrade is a lossless plain RENAME COLUMN of the two
// donor-named columns: the old names are gone, the new names exist, the
// sentinel values survive untouched, and re-running is a no-op.
func TestMigration0024RenamesDonorColumns(t *testing.T) {
	db := openPreMigrationsDB(t, 24) // every revision below 0024

	if !columnExists(t, db, "vault_sets", "donor_label") {
		t.Fatal("baseline is missing vault_sets.donor_label; it was not built pre-0024")
	}
	if !columnExists(t, db, "sync_hints", "donor_shift_ms") {
		t.Fatal("baseline is missing sync_hints.donor_shift_ms; it was not built pre-0024")
	}
	if columnExists(t, db, "vault_sets", "source_label") {
		t.Fatal("baseline already has vault_sets.source_label; it was not built pre-0024")
	}
	if columnExists(t, db, "sync_hints", "source_shift_ms") {
		t.Fatal("baseline already has sync_hints.source_shift_ms; it was not built pre-0024")
	}

	// Seed one vault_sets row and one sync_hints row carrying sentinel values.
	res, err := db.Exec(
		`INSERT INTO vault_media (media_type, title, vault_folder_path)
		 VALUES ('movie', 'Sentinel', '/vault/Sentinel')`)
	if err != nil {
		t.Fatalf("insert vault media: %v", err)
	}
	mediaID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("vault media id: %v", err)
	}
	res, err = db.Exec(
		`INSERT INTO vault_sets (group_uuid, vault_media_id, state, donor_label)
		 VALUES ('sentinel-group', ?, 'active', 'Source.Sentinel.mkv')`,
		mediaID)
	if err != nil {
		t.Fatalf("insert the pre-0024 vault set: %v", err)
	}
	setID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("vault set id: %v", err)
	}

	res, err = db.Exec(
		`INSERT INTO audio_tracks
		 (vault_media_id, group_uuid, lang_iso2, file_path, sha256, codec, channels, channel_count)
		 VALUES (?, 'g1', 'pl', '/vault/Sentinel/Sentinel.pl.mka', 'sha', 'eac3', '2.0', 2)`,
		mediaID)
	if err != nil {
		t.Fatalf("insert the pre-0024 track: %v", err)
	}
	trackID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("track id: %v", err)
	}
	res, err = db.Exec(
		`INSERT INTO sync_mux_jobs
		 (target_track_id, target_video_path, target_lang_iso2, status)
		 VALUES (?, '/media/Sentinel/Sentinel.mkv', 'pl', 'needs_review')`,
		trackID)
	if err != nil {
		t.Fatalf("insert the pre-0024 job: %v", err)
	}
	jobID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("job id: %v", err)
	}
	res, err = db.Exec(
		`INSERT INTO sync_hints (sync_job_id, film_time_ms, donor_shift_ms)
		 VALUES (?, 42000, -1250)`, jobID)
	if err != nil {
		t.Fatalf("insert the pre-0024 hint: %v", err)
	}
	hintID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("hint id: %v", err)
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
		if m.Version == 24 {
			target, found = m, true
		}
	}
	if !found {
		t.Fatal("migration 0024 is not embedded; the file must be migrations/0024_<name>.sql")
	}
	if target.Name != "rename_donor_to_source" {
		t.Errorf("migration 24 name = %q, want %q", target.Name, "rename_donor_to_source")
	}

	version, err := migrate(copied, embeddedMigrations)
	if err != nil {
		t.Fatalf("migrate copy: %v", err)
	}
	if want := latestMigrationVersion(t); version != want {
		t.Fatalf("migrated copy version = %d, want %d", version, want)
	}
	var recorded int
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 24`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 24: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 24 = %d, want 1", recorded)
	}

	for _, col := range []string{"source_label"} {
		if !columnExists(t, copied, "vault_sets", col) {
			t.Errorf("vault_sets.%s missing after 0024", col)
		}
	}
	for _, col := range []string{"source_shift_ms"} {
		if !columnExists(t, copied, "sync_hints", col) {
			t.Errorf("sync_hints.%s missing after 0024", col)
		}
	}
	if columnExists(t, copied, "vault_sets", "donor_label") {
		t.Error("vault_sets.donor_label survived 0024")
	}
	if columnExists(t, copied, "sync_hints", "donor_shift_ms") {
		t.Error("sync_hints.donor_shift_ms survived 0024")
	}

	// The pre-0024 rows survive with their values intact under the new names.
	var label string
	if err := copied.QueryRow(
		`SELECT COALESCE(source_label, '') FROM vault_sets WHERE id = ?`, setID,
	).Scan(&label); err != nil {
		t.Fatalf("read the migrated vault set: %v", err)
	}
	if label != "Source.Sentinel.mkv" {
		t.Errorf("vault_sets.source_label = %q, want %q", label, "Source.Sentinel.mkv")
	}
	var shift int64
	if err := copied.QueryRow(
		`SELECT source_shift_ms FROM sync_hints WHERE id = ?`, hintID,
	).Scan(&shift); err != nil {
		t.Fatalf("read the migrated hint: %v", err)
	}
	if shift != -1250 {
		t.Errorf("sync_hints.source_shift_ms = %d, want -1250", shift)
	}

	// A second pass records nothing further.
	again, err := migrate(copied, embeddedMigrations)
	if err != nil {
		t.Fatalf("re-running migrations: %v", err)
	}
	if again != version {
		t.Errorf("second pass version = %d, want %d", again, version)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 24`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 24 after restart: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 24 after restart = %d, want 1", recorded)
	}
}
