package store

import (
	"database/sql"
	"path/filepath"
	"reflect"
	"testing"
)

type arrSyncColumnInfo struct {
	typ     string
	notNull bool
	dflt    sql.NullString
	pk      int
}

func arrSyncTableInfo(t *testing.T, db *sql.DB, table string) map[string]arrSyncColumnInfo {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		t.Fatalf("pragma table_info(%s): %v", table, err)
	}
	defer rows.Close()
	cols := make(map[string]arrSyncColumnInfo)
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
		cols[name] = arrSyncColumnInfo{typ: typ, notNull: notNull != 0, dflt: defaultVal, pk: pk}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table_info(%s): %v", table, err)
	}
	return cols
}

// TestMigration0028AddsArrSyncState applies 0028 to a COPY of a database built
// with every earlier revision, so the pre-0028 fixture stays untouched. It pins
// the two additive tables, their columns/types/defaults, runtime defaults,
// foreign-key rejection and cascade, preserved instance/cache sentinels, and
// the idempotent second migrate.
func TestMigration0028AddsArrSyncState(t *testing.T) {
	db := openPreMigrationsDB(t, 28) // every revision below 0028

	for _, table := range []string{"arr_sync_state", "arr_series_sync_state"} {
		if tableExists(t, db, table) {
			t.Fatalf("baseline already has %s; it was not built pre-0028", table)
		}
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
	res, err = db.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, eligibility_status)
		 VALUES (?, 'episode', 901, 'Sentinel Episode', 'eligible')`, instanceID)
	if err != nil {
		t.Fatalf("seed cache sentinel: %v", err)
	}
	cacheID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("cache id: %v", err)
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
	if version < 28 {
		t.Fatalf("migrated copy version = %d, want at least 28", version)
	}
	var recorded int
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 28`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 28: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 28 = %d, want 1", recorded)
	}
	var name string
	if err := copied.QueryRow(
		`SELECT name FROM schema_migrations WHERE version = 28`).Scan(&name); err != nil {
		t.Fatalf("read migration 28 name: %v", err)
	}
	if name != "arr_sync_state" {
		t.Errorf("migration 28 name = %q, want arr_sync_state", name)
	}

	for _, table := range []string{"arr_sync_state", "arr_series_sync_state"} {
		if !tableExists(t, copied, table) {
			t.Fatalf("%s missing after 0028", table)
		}
	}

	wantEmptyDefault := sql.NullString{String: "''", Valid: true}
	wantZeroDefault := sql.NullString{String: "0", Valid: true}
	wantCurrentDefault := sql.NullString{String: "CURRENT_TIMESTAMP", Valid: true}
	for _, tc := range []struct {
		table string
		want  map[string]arrSyncColumnInfo
	}{
		{
			table: "arr_sync_state",
			want: map[string]arrSyncColumnInfo{
				"arr_instance_id":   {typ: "INTEGER", notNull: false, dflt: sql.NullString{}, pk: 1},
				"base_url":          {typ: "TEXT", notNull: true, dflt: wantEmptyDefault, pk: 0},
				"sonarr_history_id": {typ: "INTEGER", notNull: true, dflt: wantZeroDefault, pk: 0},
				"last_full_sync_at": {typ: "DATETIME", notNull: false, dflt: sql.NullString{}, pk: 0},
				"metadata_digest":   {typ: "TEXT", notNull: true, dflt: wantEmptyDefault, pk: 0},
			},
		},
		{
			table: "arr_series_sync_state",
			want: map[string]arrSyncColumnInfo{
				"arr_instance_id": {typ: "INTEGER", notNull: true, dflt: sql.NullString{}, pk: 1},
				"series_id":       {typ: "INTEGER", notNull: true, dflt: sql.NullString{}, pk: 2},
				"fingerprint":     {typ: "TEXT", notNull: true, dflt: sql.NullString{}, pk: 0},
				"updated_at":      {typ: "DATETIME", notNull: true, dflt: wantCurrentDefault, pk: 0},
			},
		},
	} {
		got := arrSyncTableInfo(t, copied, tc.table)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s columns = %+v, want %+v", tc.table, got, tc.want)
		}
	}

	// Existing instance and cache sentinels survive the migration.
	var (
		instName, instBaseURL string
		cacheTitle            string
	)
	if err := copied.QueryRow(
		`SELECT name, base_url FROM arr_instances WHERE id = ?`, instanceID).
		Scan(&instName, &instBaseURL); err != nil {
		t.Fatalf("read instance sentinel: %v", err)
	}
	if instName != "main" || instBaseURL != "http://sonarr.invalid" {
		t.Errorf("instance sentinel = (%q, %q), want preserved", instName, instBaseURL)
	}
	if err := copied.QueryRow(
		`SELECT title FROM arr_library_cache WHERE id = ?`, cacheID).Scan(&cacheTitle); err != nil {
		t.Fatalf("read cache sentinel: %v", err)
	}
	if cacheTitle != "Sentinel Episode" {
		t.Errorf("cache sentinel title = %q, want preserved", cacheTitle)
	}

	// Explicit state values round-trip through the migrated tables.
	if _, err := copied.Exec(
		`INSERT INTO arr_sync_state
		 (arr_instance_id, base_url, sonarr_history_id, last_full_sync_at, metadata_digest)
		 VALUES (?, 'http://sonarr.invalid', 4242, '2026-12-22 10:11:12', 'digest-sentinel')`,
		instanceID); err != nil {
		t.Fatalf("insert arr_sync_state: %v", err)
	}
	if _, err := copied.Exec(
		`INSERT INTO arr_series_sync_state (arr_instance_id, series_id, fingerprint, updated_at)
		 VALUES (?, 101, 'fp-101', '2026-12-22 10:11:12')`, instanceID); err != nil {
		t.Fatalf("insert arr_series_sync_state: %v", err)
	}
	var (
		baseURL, digest, fullAt string
		historyID               int64
		fingerprint             string
	)
	if err := copied.QueryRow(
		`SELECT base_url, sonarr_history_id, CAST(last_full_sync_at AS TEXT), metadata_digest
		 FROM arr_sync_state WHERE arr_instance_id = ?`, instanceID).
		Scan(&baseURL, &historyID, &fullAt, &digest); err != nil {
		t.Fatalf("read inserted arr_sync_state: %v", err)
	}
	if baseURL != "http://sonarr.invalid" || historyID != 4242 ||
		fullAt != "2026-12-22 10:11:12" || digest != "digest-sentinel" {
		t.Errorf("arr_sync_state values = (%q, %d, %q, %q), want inserted sentinels",
			baseURL, historyID, fullAt, digest)
	}
	if err := copied.QueryRow(
		`SELECT fingerprint FROM arr_series_sync_state
		 WHERE arr_instance_id = ? AND series_id = 101`, instanceID).Scan(&fingerprint); err != nil {
		t.Fatalf("read inserted arr_series_sync_state: %v", err)
	}
	if fingerprint != "fp-101" {
		t.Errorf("series fingerprint = %q, want fp-101", fingerprint)
	}

	// Runtime defaults on a second instance: empty strings, 0, NULL, now().
	res, err = copied.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES ('defaults', 'sonarr', 'http://defaults.invalid', x'00', '0000', 1)`)
	if err != nil {
		t.Fatalf("insert second instance: %v", err)
	}
	secondID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("second instance id: %v", err)
	}
	if _, err := copied.Exec(
		`INSERT INTO arr_sync_state (arr_instance_id) VALUES (?)`, secondID); err != nil {
		t.Fatalf("insert default arr_sync_state: %v", err)
	}
	if _, err := copied.Exec(
		`INSERT INTO arr_series_sync_state (arr_instance_id, series_id, fingerprint)
		 VALUES (?, 7, 'fp-default')`, secondID); err != nil {
		t.Fatalf("insert default arr_series_sync_state: %v", err)
	}
	var (
		defaultBaseURL, defaultDigest, defaultUpdated string
		defaultHistoryID                              int64
		defaultLastFullNull                           int
	)
	if err := copied.QueryRow(
		`SELECT base_url, sonarr_history_id, last_full_sync_at IS NULL, metadata_digest
		 FROM arr_sync_state WHERE arr_instance_id = ?`, secondID).
		Scan(&defaultBaseURL, &defaultHistoryID, &defaultLastFullNull, &defaultDigest); err != nil {
		t.Fatalf("read default arr_sync_state: %v", err)
	}
	if defaultBaseURL != "" || defaultHistoryID != 0 || defaultLastFullNull != 1 || defaultDigest != "" {
		t.Errorf("arr_sync_state defaults = (%q, %d, isnull=%d, %q), want empty/0/NULL/empty",
			defaultBaseURL, defaultHistoryID, defaultLastFullNull, defaultDigest)
	}
	if err := copied.QueryRow(
		`SELECT updated_at FROM arr_series_sync_state
		 WHERE arr_instance_id = ? AND series_id = 7`, secondID).Scan(&defaultUpdated); err != nil {
		t.Fatalf("read default updated_at: %v", err)
	}
	if _, ok := ParseTimestamp(defaultUpdated); !ok {
		t.Errorf("default updated_at = %q, want a parseable CURRENT_TIMESTAMP", defaultUpdated)
	}

	// Foreign keys are enforced and reject states for nonexistent instances.
	var fk int
	if err := copied.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatalf("PRAGMA foreign_keys: %v", err)
	}
	if fk != 1 {
		t.Fatalf("foreign_keys = %d, want 1 for FK checks", fk)
	}
	if _, err := copied.Exec(
		`INSERT INTO arr_sync_state (arr_instance_id) VALUES (999999)`); err == nil {
		t.Error("arr_sync_state accepted a nonexistent arr_instance_id, want FK error")
	}
	if _, err := copied.Exec(
		`INSERT INTO arr_series_sync_state (arr_instance_id, series_id, fingerprint)
		 VALUES (999999, 1, 'fp')`); err == nil {
		t.Error("arr_series_sync_state accepted a nonexistent arr_instance_id, want FK error")
	}

	// A second migrate is a no-op and preserves the state rows and sentinels.
	again, err := migrate(copied, embeddedMigrations)
	if err != nil {
		t.Fatalf("re-running migrations: %v", err)
	}
	if again != version {
		t.Errorf("second pass version = %d, want %d", again, version)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM schema_migrations WHERE version = 28`).Scan(&recorded); err != nil {
		t.Fatalf("count schema_migrations version 28 after restart: %v", err)
	}
	if recorded != 1 {
		t.Errorf("schema_migrations rows for version 28 after restart = %d, want 1", recorded)
	}
	var stateCount, seriesCount int
	if err := copied.QueryRow(`SELECT count(*) FROM arr_sync_state`).Scan(&stateCount); err != nil {
		t.Fatalf("count arr_sync_state after restart: %v", err)
	}
	if err := copied.QueryRow(`SELECT count(*) FROM arr_series_sync_state`).Scan(&seriesCount); err != nil {
		t.Fatalf("count arr_series_sync_state after restart: %v", err)
	}
	if stateCount != 2 || seriesCount != 2 {
		t.Errorf("state rows after second migrate = %d / %d, want 2 / 2", stateCount, seriesCount)
	}
	if err := copied.QueryRow(
		`SELECT base_url, sonarr_history_id, CAST(last_full_sync_at AS TEXT), metadata_digest
		 FROM arr_sync_state WHERE arr_instance_id = ?`, instanceID).
		Scan(&baseURL, &historyID, &fullAt, &digest); err != nil {
		t.Fatalf("read arr_sync_state after restart: %v", err)
	}
	if baseURL != "http://sonarr.invalid" || historyID != 4242 ||
		fullAt != "2026-12-22 10:11:12" || digest != "digest-sentinel" {
		t.Errorf("arr_sync_state after restart = (%q, %d, %q, %q), want preserved",
			baseURL, historyID, fullAt, digest)
	}
	if err := copied.QueryRow(
		`SELECT title FROM arr_library_cache WHERE id = ?`, cacheID).Scan(&cacheTitle); err != nil {
		t.Fatalf("read cache sentinel after restart: %v", err)
	}
	if cacheTitle != "Sentinel Episode" {
		t.Errorf("cache sentinel after restart = %q, want preserved", cacheTitle)
	}

	// Deleting an instance cascades both new tables for that instance only.
	if _, err := copied.Exec(`DELETE FROM arr_instances WHERE id = ?`, instanceID); err != nil {
		t.Fatalf("delete first instance: %v", err)
	}
	var firstStates, firstSeries, secondStates, secondSeries int
	if err := copied.QueryRow(
		`SELECT count(*) FROM arr_sync_state WHERE arr_instance_id = ?`, instanceID).Scan(&firstStates); err != nil {
		t.Fatalf("count cascaded arr_sync_state: %v", err)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM arr_series_sync_state WHERE arr_instance_id = ?`, instanceID).Scan(&firstSeries); err != nil {
		t.Fatalf("count cascaded arr_series_sync_state: %v", err)
	}
	if firstStates != 0 || firstSeries != 0 {
		t.Errorf("rows after instance delete = state %d / series %d, want 0 / 0", firstStates, firstSeries)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM arr_sync_state WHERE arr_instance_id = ?`, secondID).Scan(&secondStates); err != nil {
		t.Fatalf("count second instance state: %v", err)
	}
	if err := copied.QueryRow(
		`SELECT count(*) FROM arr_series_sync_state WHERE arr_instance_id = ?`, secondID).Scan(&secondSeries); err != nil {
		t.Fatalf("count second instance series: %v", err)
	}
	if secondStates != 1 || secondSeries != 1 {
		t.Errorf("second instance rows after first delete = state %d / series %d, want 1 / 1",
			secondStates, secondSeries)
	}
}
