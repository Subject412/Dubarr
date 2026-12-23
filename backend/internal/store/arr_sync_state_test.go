package store

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
	"time"
)

// seedArrSyncInstance creates the arr_instances row a sync state hangs off.
func seedArrSyncInstance(t *testing.T, s *Store, ctx context.Context, name string) int64 {
	t.Helper()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, 'sonarr', 'http://sonarr.invalid', x'00', '0000', 1)`, name)
	if err != nil {
		t.Fatalf("insert arr instance %q: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("arr instance id: %v", err)
	}
	return id
}

func openArrSyncStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

// TestArrSyncStateRoundTrip pins the persisted cursor contract: a missing row
// reads as (zero, false, nil), a zero LastFullSyncAt is stored as NULL, a
// non-zero one is stored in UTC at the schema resolution, saves upsert all
// columns, batches stay isolated per instance and validation/FK fail before a
// write.
func TestArrSyncStateRoundTrip(t *testing.T) {
	s := openArrSyncStore(t)
	ctx := context.Background()
	instanceID := seedArrSyncInstance(t, s, ctx, "Sonarr A")
	otherID := seedArrSyncInstance(t, s, ctx, "Sonarr B")

	got, ok, err := s.ArrSyncState(ctx, instanceID)
	if err != nil {
		t.Fatalf("read missing state: %v", err)
	}
	if ok {
		t.Fatal("missing state read as present")
	}
	if !got.LastFullSyncAt.IsZero() || got.BaseURL != "" || got.SonarrHistoryID != 0 || got.MetadataDigest != "" {
		t.Errorf("missing state = %+v, want zero", got)
	}

	for _, badID := range []int64{0, -3} {
		if _, _, err := s.ArrSyncState(ctx, badID); err == nil {
			t.Errorf("ArrSyncState(instance %d) succeeded, want validation error", badID)
		}
		if err := s.SaveArrSyncState(ctx, badID, ArrSyncState{BaseURL: "http://sonarr.invalid"}); err == nil {
			t.Errorf("SaveArrSyncState(instance %d) succeeded, want validation error", badID)
		}
	}

	// Zero LastFullSyncAt stores SQL NULL and reads back as zero time.
	zeroFull := ArrSyncState{
		BaseURL:         "http://sonarr.invalid",
		SonarrHistoryID: 17,
		MetadataDigest:  "digest-a",
	}
	if err := s.SaveArrSyncState(ctx, instanceID, zeroFull); err != nil {
		t.Fatalf("save initial state: %v", err)
	}
	var isNull int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT last_full_sync_at IS NULL FROM arr_sync_state WHERE arr_instance_id = ?`,
		instanceID).Scan(&isNull); err != nil {
		t.Fatalf("check NULL last_full_sync_at: %v", err)
	}
	if isNull != 1 {
		t.Errorf("last_full_sync_at IS NULL = %d, want 1 for zero LastFullSyncAt", isNull)
	}
	got, ok, err = s.ArrSyncState(ctx, instanceID)
	if err != nil {
		t.Fatalf("read zero timestamp state: %v", err)
	}
	if !ok || got != zeroFull {
		t.Errorf("read state = %+v ok=%v, want %+v ok=true", got, ok, zeroFull)
	}

	// Non-zero LastFullSyncAt is written in UTC sqliteTimestampLayout.
	loc := time.FixedZone("plus2", 2*60*60)
	fullAt := time.Date(2026, 12, 22, 12, 11, 12, 0, loc) // 10:11:12 UTC
	saved := ArrSyncState{
		BaseURL:         "http://sonarr.invalid",
		SonarrHistoryID: 42,
		LastFullSyncAt:  fullAt,
		MetadataDigest:  "digest-b",
	}
	if err := s.SaveArrSyncState(ctx, instanceID, saved); err != nil {
		t.Fatalf("save full state: %v", err)
	}
	var rawTimestamp string
	if err := s.DB.QueryRowContext(ctx,
		`SELECT CAST(last_full_sync_at AS TEXT) FROM arr_sync_state WHERE arr_instance_id = ?`,
		instanceID).Scan(&rawTimestamp); err != nil {
		t.Fatalf("read stored timestamp: %v", err)
	}
	if rawTimestamp != "2026-12-22 10:11:12" {
		t.Errorf("stored last_full_sync_at = %q, want 2026-12-22 10:11:12 UTC", rawTimestamp)
	}
	got, ok, err = s.ArrSyncState(ctx, instanceID)
	if err != nil || !ok {
		t.Fatalf("read full state: %+v ok=%v err=%v", got, ok, err)
	}
	wantTime := time.Date(2026, 12, 22, 10, 11, 12, 0, time.UTC)
	if !got.LastFullSyncAt.Equal(wantTime) || got.LastFullSyncAt.Location() != time.UTC {
		t.Errorf("LastFullSyncAt = %v (%v), want %v UTC", got.LastFullSyncAt, got.LastFullSyncAt.Location(), wantTime)
	}
	saved.LastFullSyncAt = wantTime
	if !reflect.DeepEqual(got, saved) {
		t.Errorf("read full state = %+v, want %+v", got, saved)
	}

	// A time whose seconds are zero still persists with explicit seconds.
	onMinute := saved
	onMinute.SonarrHistoryID = 43
	onMinute.LastFullSyncAt = time.Date(2026, 12, 22, 10, 11, 0, 0, time.UTC)
	if err := s.SaveArrSyncState(ctx, instanceID, onMinute); err != nil {
		t.Fatalf("save on-minute state: %v", err)
	}
	if err := s.DB.QueryRowContext(ctx,
		`SELECT CAST(last_full_sync_at AS TEXT) FROM arr_sync_state WHERE arr_instance_id = ?`,
		instanceID).Scan(&rawTimestamp); err != nil {
		t.Fatalf("read on-minute timestamp: %v", err)
	}
	if rawTimestamp != "2026-12-22 10:11:00" {
		t.Errorf("stored on-minute last_full_sync_at = %q, want 2026-12-22 10:11:00", rawTimestamp)
	}

	// Upsert updates every column back to zero/NULL.
	if err := s.SaveArrSyncState(ctx, instanceID, zeroFull); err != nil {
		t.Fatalf("upsert state back to zero timestamp: %v", err)
	}
	got, ok, err = s.ArrSyncState(ctx, instanceID)
	if err != nil || !ok || got != zeroFull {
		t.Errorf("state after upsert = %+v ok=%v err=%v, want %+v", got, ok, err, zeroFull)
	}

	// Negative history ids are rejected without touching the stored row.
	bad := saved
	bad.SonarrHistoryID = -1
	if err := s.SaveArrSyncState(ctx, instanceID, bad); err == nil {
		t.Fatal("SaveArrSyncState accepted negative SonarrHistoryID")
	}
	got, ok, err = s.ArrSyncState(ctx, instanceID)
	if err != nil || !ok || got != zeroFull {
		t.Errorf("state after rejected save = %+v ok=%v err=%v, want unchanged %+v", got, ok, err, zeroFull)
	}

	// Instances are isolated.
	if err := s.SaveArrSyncState(ctx, otherID, saved); err != nil {
		t.Fatalf("save other instance state: %v", err)
	}
	got, ok, err = s.ArrSyncState(ctx, otherID)
	if err != nil || !ok || !reflect.DeepEqual(got, saved) {
		t.Errorf("other instance state = %+v ok=%v err=%v, want %+v", got, ok, err, saved)
	}
	got, _, _ = s.ArrSyncState(ctx, instanceID)
	if got != zeroFull {
		t.Errorf("first instance state after other save = %+v, want %+v", got, zeroFull)
	}

	// Foreign key rejects a state for an instance that does not exist.
	if err := s.SaveArrSyncState(ctx, 999999, saved); err == nil {
		t.Fatal("SaveArrSyncState accepted a nonexistent instance id")
	}

	// Deleting the instance cascades its state row.
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM arr_instances WHERE id = ?`, instanceID); err != nil {
		t.Fatalf("delete instance: %v", err)
	}
	if _, ok, err := s.ArrSyncState(ctx, instanceID); err != nil || ok {
		t.Errorf("state after instance delete ok=%v err=%v, want ok=false nil", ok, err)
	}
	var count int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT count(*) FROM arr_sync_state WHERE arr_instance_id = ?`, instanceID).Scan(&count); err != nil {
		t.Fatalf("count cascaded state: %v", err)
	}
	if count != 0 {
		t.Errorf("state rows after cascade = %d, want 0", count)
	}
}

// TestArrSyncStateStoredTimestampParsing pins decoding of NULL, empty,
// whole-second, fractional-second, RFC3339 and malformed stored DATETIME
// values: only a malformed stored timestamp is an error, and it is never
// silently read as a zero time.
func TestArrSyncStateStoredTimestampParsing(t *testing.T) {
	s := openArrSyncStore(t)
	ctx := context.Background()
	instanceID := seedArrSyncInstance(t, s, ctx, "Sonarr clock")
	if err := s.SaveArrSyncState(ctx, instanceID, ArrSyncState{BaseURL: "http://sonarr.invalid"}); err != nil {
		t.Fatalf("seed state row: %v", err)
	}

	setRaw := func(t *testing.T, raw sql.NullString) {
		t.Helper()
		if _, err := s.DB.ExecContext(ctx,
			`UPDATE arr_sync_state SET last_full_sync_at = ? WHERE arr_instance_id = ?`,
			raw, instanceID); err != nil {
			t.Fatalf("set last_full_sync_at %+v: %v", raw, err)
		}
	}

	for _, tc := range []struct {
		name string
		raw  sql.NullString
		want time.Time
	}{
		{name: "null", raw: sql.NullString{}},
		{name: "empty", raw: sql.NullString{String: "", Valid: true}},
		{
			name: "whole seconds",
			raw:  sql.NullString{String: "2026-12-22 10:11:12", Valid: true},
			want: time.Date(2026, 12, 22, 10, 11, 12, 0, time.UTC),
		},
		{
			name: "fractional seconds",
			raw:  sql.NullString{String: "2026-12-22 10:11:12.5", Valid: true},
			want: time.Date(2026, 12, 22, 10, 11, 12, 500_000_000, time.UTC),
		},
		{
			name: "rfc3339",
			raw:  sql.NullString{String: "2026-12-22T10:11:12Z", Valid: true},
			want: time.Date(2026, 12, 22, 10, 11, 12, 0, time.UTC),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setRaw(t, tc.raw)
			got, ok, err := s.ArrSyncState(ctx, instanceID)
			if err != nil {
				t.Fatalf("ArrSyncState: %v", err)
			}
			if !ok {
				t.Fatal("state row not found")
			}
			if tc.want.IsZero() {
				if !got.LastFullSyncAt.IsZero() {
					t.Errorf("LastFullSyncAt = %v, want zero", got.LastFullSyncAt)
				}
				return
			}
			if !got.LastFullSyncAt.Equal(tc.want) || got.LastFullSyncAt.Location() != time.UTC {
				t.Errorf("LastFullSyncAt = %v (%v), want %v UTC", got.LastFullSyncAt, got.LastFullSyncAt.Location(), tc.want)
			}
		})
	}

	t.Run("invalid timestamp errors", func(t *testing.T) {
		setRaw(t, sql.NullString{String: "not-a-timestamp", Valid: true})
		got, ok, err := s.ArrSyncState(ctx, instanceID)
		if err == nil {
			t.Fatalf("ArrSyncState accepted malformed timestamp and returned %+v ok=%v", got, ok)
		}
		if ok {
			t.Errorf("ok = true with malformed timestamp, want false alongside the error")
		}
	})
}

// TestArrSyncStateAndSeriesPersistAcrossOpen pins that both state kinds
// survive a new Store over the same data directory, through the API contract
// and at the SQL level (no restart reset).
func TestArrSyncStateAndSeriesPersistAcrossOpen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	ctx := context.Background()
	instanceID := seedArrSyncInstance(t, s, ctx, "Sonarr persistent")

	wantState := ArrSyncState{
		BaseURL:         "http://sonarr.invalid",
		SonarrHistoryID: 77,
		LastFullSyncAt:  time.Date(2026, 12, 22, 9, 8, 7, 0, time.UTC),
		MetadataDigest:  "digest-persisted",
	}
	if err := s.SaveArrSyncState(ctx, instanceID, wantState); err != nil {
		t.Fatalf("save state: %v", err)
	}
	wantSeries := map[int64]string{10: "fp-10", 20: "fp-20", 30: "fp-30"}
	if err := s.ReplaceArrSeriesStates(ctx, instanceID, wantSeries); err != nil {
		t.Fatalf("replace series states: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	reopened, err := Open(dir)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()

	gotState, ok, err := reopened.ArrSyncState(ctx, instanceID)
	if err != nil {
		t.Fatalf("read reopened state: %v", err)
	}
	if !ok || !reflect.DeepEqual(gotState, wantState) {
		t.Errorf("reopened state = %+v ok=%v, want %+v ok=true", gotState, ok, wantState)
	}
	gotSeries, err := reopened.ArrSeriesStates(ctx, instanceID)
	if err != nil {
		t.Fatalf("read reopened series states: %v", err)
	}
	if !reflect.DeepEqual(gotSeries, wantSeries) {
		t.Errorf("reopened series states = %v, want %v", gotSeries, wantSeries)
	}

	var stateRows, seriesRows int
	if err := reopened.DB.QueryRowContext(ctx, `SELECT count(*) FROM arr_sync_state`).Scan(&stateRows); err != nil {
		t.Fatalf("count state rows: %v", err)
	}
	if err := reopened.DB.QueryRowContext(ctx, `SELECT count(*) FROM arr_series_sync_state`).Scan(&seriesRows); err != nil {
		t.Fatalf("count series rows: %v", err)
	}
	if stateRows != 1 || seriesRows != len(wantSeries) {
		t.Errorf("SQL rows after reopen = state %d / series %d, want 1 / %d", stateRows, seriesRows, len(wantSeries))
	}
}

// TestArrSeriesStatesReplace pins the full-replace contract: an empty map
// clears, replacements remove omitted series, validation rejects before any
// write, foreign keys are enforced, instances are isolated and cascade deletes
// the series rows.
func TestArrSeriesStatesReplace(t *testing.T) {
	s := openArrSyncStore(t)
	ctx := context.Background()
	instanceID := seedArrSyncInstance(t, s, ctx, "Sonarr replace")
	otherID := seedArrSyncInstance(t, s, ctx, "Sonarr isolated")

	got, err := s.ArrSeriesStates(ctx, instanceID)
	if err != nil {
		t.Fatalf("read empty series states: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("empty series states = %#v, want non-nil empty map", got)
	}

	for _, badID := range []int64{0, -1} {
		if _, err := s.ArrSeriesStates(ctx, badID); err == nil {
			t.Errorf("ArrSeriesStates(%d) succeeded, want validation error", badID)
		}
		if err := s.ReplaceArrSeriesStates(ctx, badID, map[int64]string{1: "fp"}); err == nil {
			t.Errorf("ReplaceArrSeriesStates(%d) succeeded, want validation error", badID)
		}
		if err := s.UpdateArrSeriesStates(ctx, badID, map[int64]string{1: "fp"}, nil); err == nil {
			t.Errorf("UpdateArrSeriesStates(%d) succeeded, want validation error", badID)
		}
	}

	if err := s.ReplaceArrSeriesStates(ctx, instanceID, map[int64]string{
		1: "fp-1",
		2: "fp-2",
		3: "fp-3",
	}); err != nil {
		t.Fatalf("initial replace: %v", err)
	}
	if err := s.ReplaceArrSeriesStates(ctx, otherID, map[int64]string{1: "other-fp-1"}); err != nil {
		t.Fatalf("other instance replace: %v", err)
	}

	// Reject invalid replace inputs before touching stored rows.
	for _, bad := range []map[int64]string{
		{0: "fp"},
		{-5: "fp"},
		{4: ""},
		{4: "ok", 5: ""},
	} {
		if err := s.ReplaceArrSeriesStates(ctx, instanceID, bad); err == nil {
			t.Errorf("ReplaceArrSeriesStates accepted invalid map %v", bad)
		}
	}
	got, err = s.ArrSeriesStates(ctx, instanceID)
	if err != nil {
		t.Fatalf("read after rejected replace: %v", err)
	}
	wantAfterReject := map[int64]string{1: "fp-1", 2: "fp-2", 3: "fp-3"}
	if !reflect.DeepEqual(got, wantAfterReject) {
		t.Errorf("series states after rejected replace = %v, want %v", got, wantAfterReject)
	}

	// Replace drops omitted series and writes updated_at.
	if err := s.ReplaceArrSeriesStates(ctx, instanceID, map[int64]string{
		2: "fp-2b",
		3: "fp-3b",
		4: "fp-4",
	}); err != nil {
		t.Fatalf("replace second set: %v", err)
	}
	got, err = s.ArrSeriesStates(ctx, instanceID)
	if err != nil {
		t.Fatalf("read replaced states: %v", err)
	}
	wantReplaced := map[int64]string{2: "fp-2b", 3: "fp-3b", 4: "fp-4"}
	if !reflect.DeepEqual(got, wantReplaced) {
		t.Errorf("replaced series states = %v, want %v", got, wantReplaced)
	}
	var updatedRaw sql.NullString
	if err := s.DB.QueryRowContext(ctx,
		`SELECT updated_at FROM arr_series_sync_state
		  WHERE arr_instance_id = ? AND series_id = 2`, instanceID).Scan(&updatedRaw); err != nil {
		t.Fatalf("read updated_at: %v", err)
	}
	if _, ok := ParseTimestamp(updatedRaw.String); !updatedRaw.Valid || !ok {
		t.Errorf("updated_at = %+v, want a parseable timestamp", updatedRaw)
	}

	// Other instance's state is untouched.
	otherStates, err := s.ArrSeriesStates(ctx, otherID)
	if err != nil {
		t.Fatalf("read other instance states: %v", err)
	}
	if !reflect.DeepEqual(otherStates, map[int64]string{1: "other-fp-1"}) {
		t.Errorf("other instance series states = %v, want {1: other-fp-1}", otherStates)
	}

	// Empty replace clears the instance's rows only.
	if err := s.ReplaceArrSeriesStates(ctx, instanceID, map[int64]string{}); err != nil {
		t.Fatalf("clear series states: %v", err)
	}
	got, err = s.ArrSeriesStates(ctx, instanceID)
	if err != nil {
		t.Fatalf("read cleared states: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("cleared series states = %#v, want non-nil empty map", got)
	}
	otherStates, _ = s.ArrSeriesStates(ctx, otherID)
	if len(otherStates) != 1 {
		t.Errorf("other instance states after clear = %v, want untouched", otherStates)
	}

	// Foreign key rejects series state for a nonexistent instance.
	if err := s.ReplaceArrSeriesStates(ctx, 999999, map[int64]string{1: "fp"}); err == nil {
		t.Fatal("ReplaceArrSeriesStates accepted a nonexistent instance id")
	}

	// Deleting the instance cascades its series states.
	if err := s.ReplaceArrSeriesStates(ctx, instanceID, map[int64]string{1: "fp-1"}); err != nil {
		t.Fatalf("seed for cascade: %v", err)
	}
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM arr_instances WHERE id = ?`, otherID); err != nil {
		t.Fatalf("delete other instance: %v", err)
	}
	got, err = s.ArrSeriesStates(ctx, otherID)
	if err != nil {
		t.Fatalf("read cascaded other states: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Errorf("other series states after cascade = %#v, want non-nil empty", got)
	}
	var count int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT count(*) FROM arr_series_sync_state WHERE arr_instance_id = ?`, otherID).Scan(&count); err != nil {
		t.Fatalf("count cascaded series rows: %v", err)
	}
	if count != 0 {
		t.Errorf("cascaded series rows = %d, want 0", count)
	}
	remaining, _ := s.ArrSeriesStates(ctx, instanceID)
	if !reflect.DeepEqual(remaining, map[int64]string{1: "fp-1"}) {
		t.Errorf("remaining instance series states = %v, want {1: fp-1}", remaining)
	}
}

// TestArrSeriesStatesUpdate pins the incremental contract: upserts and deletes
// apply atomically, empty inputs are a no-op with no writes, overlapping
// delete+upsert resolves to the upsert, validation rejects before any write,
// nonexistent instance upserts fail the FK and other instances stay isolated.
func TestArrSeriesStatesUpdate(t *testing.T) {
	s := openArrSyncStore(t)
	ctx := context.Background()
	instanceID := seedArrSyncInstance(t, s, ctx, "Sonarr update")
	otherID := seedArrSyncInstance(t, s, ctx, "Sonarr other")

	if err := s.ReplaceArrSeriesStates(ctx, instanceID, map[int64]string{
		1: "fp-1", 2: "fp-2", 3: "fp-3",
	}); err != nil {
		t.Fatalf("seed series states: %v", err)
	}
	if err := s.ReplaceArrSeriesStates(ctx, otherID, map[int64]string{2: "other-fp-2"}); err != nil {
		t.Fatalf("seed other instance: %v", err)
	}

	// Empty inputs are a no-op and do not write.
	var beforeRaw sql.NullString
	if err := s.DB.QueryRowContext(ctx,
		`SELECT updated_at FROM arr_series_sync_state
		  WHERE arr_instance_id = ? AND series_id = 2`, instanceID).Scan(&beforeRaw); err != nil {
		t.Fatalf("read updated_at before no-op: %v", err)
	}
	if err := s.UpdateArrSeriesStates(ctx, instanceID, nil, nil); err != nil {
		t.Fatalf("empty update: %v", err)
	}
	if err := s.UpdateArrSeriesStates(ctx, instanceID, map[int64]string{}, []int64{}); err != nil {
		t.Fatalf("empty map/slice update: %v", err)
	}
	var afterRaw sql.NullString
	if err := s.DB.QueryRowContext(ctx,
		`SELECT updated_at FROM arr_series_sync_state
		  WHERE arr_instance_id = ? AND series_id = 2`, instanceID).Scan(&afterRaw); err != nil {
		t.Fatalf("read updated_at after no-op: %v", err)
	}
	if beforeRaw != afterRaw {
		t.Errorf("empty update changed updated_at %q -> %q", beforeRaw.String, afterRaw.String)
	}

	// Delete 1 and 3, update 2 and insert 4.
	if err := s.UpdateArrSeriesStates(ctx, instanceID,
		map[int64]string{2: "fp-2-updated", 4: "fp-4"},
		[]int64{1, 3}); err != nil {
		t.Fatalf("update series states: %v", err)
	}
	got, err := s.ArrSeriesStates(ctx, instanceID)
	if err != nil {
		t.Fatalf("read updated series states: %v", err)
	}
	want := map[int64]string{2: "fp-2-updated", 4: "fp-4"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("series states after update = %v, want %v", got, want)
	}

	// Deleting an id that does not exist is harmless.
	if err := s.UpdateArrSeriesStates(ctx, instanceID, nil, []int64{999}); err != nil {
		t.Fatalf("delete absent id: %v", err)
	}
	got, _ = s.ArrSeriesStates(ctx, instanceID)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("series states after absent delete = %v, want %v", got, want)
	}

	// An id in both deletes and upserts resolves to the upsert.
	if err := s.UpdateArrSeriesStates(ctx, instanceID,
		map[int64]string{2: "fp-2-wins", 5: "fp-5"},
		[]int64{2, 5}); err != nil {
		t.Fatalf("overlapping update: %v", err)
	}
	got, _ = s.ArrSeriesStates(ctx, instanceID)
	want = map[int64]string{2: "fp-2-wins", 4: "fp-4", 5: "fp-5"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("series states after overlap = %v, want %v", got, want)
	}

	// Validation rejects the whole call before any write.
	for _, tc := range []struct {
		name    string
		upserts map[int64]string
		deletes []int64
	}{
		{name: "zero upsert id", upserts: map[int64]string{0: "fp", 6: "fp-6"}, deletes: []int64{4}},
		{name: "negative upsert id", upserts: map[int64]string{-2: "fp"}, deletes: []int64{4}},
		{name: "empty upsert fingerprint", upserts: map[int64]string{6: "", 7: "fp-7"}, deletes: []int64{4}},
		{name: "zero delete id", upserts: map[int64]string{6: "fp-6"}, deletes: []int64{4, 0}},
		{name: "negative delete id", upserts: nil, deletes: []int64{-1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := s.UpdateArrSeriesStates(ctx, instanceID, tc.upserts, tc.deletes); err == nil {
				t.Fatal("UpdateArrSeriesStates accepted invalid input")
			}
			after, err := s.ArrSeriesStates(ctx, instanceID)
			if err != nil {
				t.Fatalf("read after rejected update: %v", err)
			}
			if !reflect.DeepEqual(after, want) {
				t.Errorf("series states after rejected update = %v, want unchanged %v", after, want)
			}
		})
	}

	// Other instance's rows are untouched.
	otherStates, err := s.ArrSeriesStates(ctx, otherID)
	if err != nil {
		t.Fatalf("read other instance states: %v", err)
	}
	if !reflect.DeepEqual(otherStates, map[int64]string{2: "other-fp-2"}) {
		t.Errorf("other instance series states = %v, want unchanged", otherStates)
	}

	// Upserts for a nonexistent instance fail on the foreign key and roll back.
	if err := s.UpdateArrSeriesStates(ctx, 999999, map[int64]string{1: "fp"}, nil); err == nil {
		t.Fatal("UpdateArrSeriesStates accepted a nonexistent instance id")
	}
	got, _ = s.ArrSeriesStates(ctx, instanceID)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("series states after failed FK update = %v, want unchanged %v", got, want)
	}
}
