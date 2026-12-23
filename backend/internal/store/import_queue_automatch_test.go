package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// exactFixtureInstance inserts one arr instance row and returns its id.
func exactFixtureInstance(t *testing.T, s *Store, ctx context.Context, name, kind string) int64 {
	t.Helper()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4)
		 VALUES (?, ?, 'http://arr.invalid', x'00', '0000')`, name, kind)
	if err != nil {
		t.Fatalf("insert arr instance %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("instance id: %v", err)
	}
	return id
}

// exactFixtureExternalID gives every fixture row a distinct external_item_id:
// the cache carries UNIQUE(arr_instance_id, media_type, external_item_id), so
// two rows of one instance and kind cannot share the hardcoded value. The
// counter is per test-process; every test opens its own database.
var exactFixtureExternalID int64

// exactFixtureRow inserts one arr_library_cache row; season/episode are nil for
// a movie or for a malformed episode row without coordinates.
func exactFixtureRow(t *testing.T, s *Store, ctx context.Context, instanceID int64, mediaType, title string, year int, season, episode *int) int64 {
	t.Helper()
	exactFixtureExternalID++
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, original_language_iso2, year,
		  season_number, episode_number, target_file_path, audio_languages_json, eligibility_status)
		 VALUES (?, ?, ?, ?, 'en', ?, ?, ?, ?, '["en"]', 'eligible')`,
		instanceID, mediaType, exactFixtureExternalID, title, year, season, episode, fmt.Sprintf("/media/%s.mkv", title))
	if err != nil {
		t.Fatalf("insert library row %q: %v", title, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("library id: %v", err)
	}
	return id
}

func intPtr(v int) *int { return &v }

// TestExactLibraryMatches pins the extended exactness predicate: movie is
// title+year, episode is title+season/episode with the parsed year absent or
// the series year.
func TestExactLibraryMatches(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	radarrID := exactFixtureInstance(t, s, ctx, "main", "radarr")

	exactMovie := exactFixtureRow(t, s, ctx, radarrID, "movie", "Exact Movie", 2001, nil, nil)
	yearMiss := exactFixtureRow(t, s, ctx, radarrID, "movie", "Year Miss Movie", 1999, nil, nil)
	noYear := exactFixtureRow(t, s, ctx, radarrID, "movie", "No Year Movie", 2001, nil, nil)
	episodeNoYear := exactFixtureRow(t, s, ctx, radarrID, "episode", "Episode No Year", 2020, intPtr(1), intPtr(2))
	episodeYearEq := exactFixtureRow(t, s, ctx, radarrID, "episode", "Episode Year Eq", 2020, intPtr(1), intPtr(2))
	episodeYearMiss := exactFixtureRow(t, s, ctx, radarrID, "episode", "Episode Year Miss", 2019, intPtr(1), intPtr(2))
	episodeWrong := exactFixtureRow(t, s, ctx, radarrID, "episode", "Episode Wrong Coords", 2020, intPtr(1), intPtr(3))
	episodeNoCoords := exactFixtureRow(t, s, ctx, radarrID, "episode", "Episode No Coords", 2020, nil, nil)
	episodeZeroZero := exactFixtureRow(t, s, ctx, radarrID, "episode", "Episode Zero Zero", 2020, intPtr(0), intPtr(0))
	episodeSpecial := exactFixtureRow(t, s, ctx, radarrID, "episode", "Episode Special", 2020, intPtr(0), intPtr(7))

	tests := []struct {
		name      string
		mediaType string
		title     string
		year      int
		season    int
		episode   int
		want      []int64
		// absent names the fixture rows the predicate must reject. It is what
		// makes a negative case prove the named mismatch rather than "the
		// query found nothing".
		absent []int64
	}{
		{"movie title and year", "movie", "Exact Movie", 2001, 0, 0, []int64{exactMovie}, nil},
		{"movie title is case-insensitive", "movie", "exact movie", 2001, 0, 0, []int64{exactMovie}, nil},
		{"movie year differs", "movie", "Year Miss Movie", 2001, 0, 0, nil, []int64{yearMiss}},
		{"movie without parsed year cannot be exact", "movie", "No Year Movie", 0, 0, 0, nil, []int64{noYear}},
		{"episode without a parsed year matches the coordinates", "episode", "Episode No Year", 0, 1, 2, []int64{episodeNoYear}, nil},
		{"episode with the series year", "episode", "Episode Year Eq", 2020, 1, 2, []int64{episodeYearEq}, nil},
		{"episode with another series year", "episode", "Episode Year Miss", 2020, 1, 2, nil, []int64{episodeYearMiss}},
		{"episode with another coordinate", "episode", "Episode Wrong Coords", 2020, 1, 2, nil, []int64{episodeWrong}},
		{"episode cache row without coordinates", "episode", "Episode No Coords", 2020, 1, 2, nil, []int64{episodeNoCoords}},
		{"episode coordinate-less parse never matches", "episode", "Episode Zero Zero", 0, 0, 0, nil, []int64{episodeZeroZero}},
		{"episode special with season 0 and a real episode", "episode", "Episode Special", 0, 0, 7, []int64{episodeSpecial}, nil},
		{"blank title finds nothing", "movie", "   ", 2001, 0, 0, nil, nil},
		{"empty media type finds nothing", "", "Exact Movie", 2001, 0, 0, nil, []int64{exactMovie}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.ExactLibraryMatches(ctx, 0, tc.mediaType, tc.title, tc.year, tc.season, tc.episode)
			if err != nil {
				t.Fatalf("ExactLibraryMatches: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("hits = %+v, want %d", got, len(tc.want))
			}
			for i, want := range tc.want {
				if got[i].ID != want {
					t.Errorf("hit %d = %d, want %d", i, got[i].ID, want)
				}
			}
			for _, rejected := range tc.absent {
				for _, hit := range got {
					if hit.ID == rejected {
						t.Errorf("row %d was offered but the predicate names it as a mismatch", rejected)
					}
				}
			}
		})
	}
}

// TestExactLibraryMatchesNarrowsInstance proves a same-title row of another
// instance is not offered when the queue row resolved an instance.
func TestExactLibraryMatchesNarrowsInstance(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	first := exactFixtureInstance(t, s, ctx, "one", "radarr")
	second := exactFixtureInstance(t, s, ctx, "two", "radarr")
	want := exactFixtureRow(t, s, ctx, first, "movie", "Shared", 2001, nil, nil)
	exactFixtureRow(t, s, ctx, second, "movie", "Shared", 2001, nil, nil)

	got, err := s.ExactLibraryMatches(ctx, first, "movie", "Shared", 2001, 0, 0)
	if err != nil {
		t.Fatalf("ExactLibraryMatches: %v", err)
	}
	if len(got) != 1 || got[0].ID != want {
		t.Fatalf("hits = %+v, want only %d", got, want)
	}

	both, err := s.ExactLibraryMatches(ctx, 0, "movie", "Shared", 2001, 0, 0)
	if err != nil {
		t.Fatalf("ExactLibraryMatches unfiltered: %v", err)
	}
	if len(both) != 2 {
		t.Fatalf("unfiltered hits = %d, want 2", len(both))
	}
}

// TestExactLibraryMatchesIsNotTheCappedPool pins the reason the auto path has
// its own query: IdentifyCandidatePool stops at IdentifyPoolLimit rows ordered
// by title, so a competing exact candidate can be truncated out. The exact
// query has no cap and still finds the row.
func TestExactLibraryMatchesIsNotTheCappedPool(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	for i := 0; i < IdentifyPoolLimit+5; i++ {
		exactFixtureRow(t, s, ctx, instance, "movie", fmt.Sprintf("Aaa Filler %03d", i), 1900, nil, nil)
	}
	wantID := exactFixtureRow(t, s, ctx, instance, "movie", "Zzz Target", 2001, nil, nil)

	pool, err := s.IdentifyCandidatePool(ctx, instance, "movie", "")
	if err != nil {
		t.Fatalf("IdentifyCandidatePool: %v", err)
	}
	for _, row := range pool {
		if row.ID == wantID {
			t.Fatalf("the capped pool unexpectedly contains %d; the test no longer proves the cap", wantID)
		}
	}

	got, err := s.ExactLibraryMatches(ctx, instance, "movie", "Zzz Target", 2001, 0, 0)
	if err != nil {
		t.Fatalf("ExactLibraryMatches: %v", err)
	}
	if len(got) != 1 || got[0].ID != wantID {
		t.Fatalf("exact hits = %+v, want only %d", got, wantID)
	}
}

// TestSetImportCandidateExactMatchNeverOverwrites is the write-side guard: the
// automatic write only applies to a still-pending, still-unmatched row.
func TestSetImportCandidateExactMatchNeverOverwrites(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	first := exactFixtureRow(t, s, ctx, instance, "movie", "First", 2001, nil, nil)
	second := exactFixtureRow(t, s, ctx, instance, "movie", "Second", 2001, nil, nil)
	queueID := exactFixtureQueueRow(t, s, ctx, "/watch/First.mkv")

	applied, err := s.SetImportCandidateExactMatch(ctx, queueID, first)
	if err != nil || !applied {
		t.Fatalf("SetImportCandidateExactMatch: applied=%v err=%v", applied, err)
	}
	matched, confidence, status := exactFixtureQueueState(t, s, ctx, queueID)
	if !matched || matchedIDOf(t, s, ctx, queueID) != first {
		t.Fatalf("row not matched to %d (matched=%v)", first, matched)
	}
	if confidence != "exact" {
		t.Errorf("parse_confidence = %q, want exact", confidence)
	}
	if status != "pending_approval" {
		t.Errorf("status = %q, want pending_approval (approval stays the gate)", status)
	}

	applied, err = s.SetImportCandidateExactMatch(ctx, queueID, second)
	if err != nil {
		t.Fatalf("second SetImportCandidateExactMatch: %v", err)
	}
	if applied {
		t.Error("a second automatic match overwrote the first")
	}
	if matchedIDOf(t, s, ctx, queueID) != first {
		t.Error("the stored match changed")
	}
}

// TestManualMatchReplacesAnExactMatch pins the correction path: an automatic
// match may be replaced by a person's pick, and the provenance becomes manual.
func TestManualMatchReplacesAnExactMatch(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	automatic := exactFixtureRow(t, s, ctx, instance, "movie", "Automatic", 2001, nil, nil)
	replacement := exactFixtureRow(t, s, ctx, instance, "movie", "Replacement", 2001, nil, nil)
	queueID := exactFixtureQueueRow(t, s, ctx, "/watch/automatic.mkv")

	applied, err := s.SetImportCandidateExactMatch(ctx, queueID, automatic)
	if err != nil || !applied {
		t.Fatalf("SetImportCandidateExactMatch: applied=%v err=%v", applied, err)
	}
	if err := s.SetImportCandidateLibraryMatch(ctx, queueID, replacement); err != nil {
		t.Fatalf("SetImportCandidateLibraryMatch over an exact match: %v", err)
	}
	matched, confidence, status := exactFixtureQueueState(t, s, ctx, queueID)
	if !matched || matchedIDOf(t, s, ctx, queueID) != replacement {
		t.Fatalf("stored match = %d, want the replacement %d", matchedIDOf(t, s, ctx, queueID), replacement)
	}
	if confidence != "manual" {
		t.Errorf("parse_confidence = %q, want manual after the pick", confidence)
	}
	if status != "pending_approval" {
		t.Errorf("status = %q, want pending_approval", status)
	}
}

// TestManualMatchRefusesToReplaceAManualMatch keeps the operator's pick locked:
// a second different pick is still the conflict the route maps to 409.
func TestManualMatchRefusesToReplaceAManualMatch(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	first := exactFixtureRow(t, s, ctx, instance, "movie", "First", 2001, nil, nil)
	second := exactFixtureRow(t, s, ctx, instance, "movie", "Second", 2001, nil, nil)
	queueID := exactFixtureQueueRow(t, s, ctx, "/watch/first.mkv")

	if err := s.SetImportCandidateLibraryMatch(ctx, queueID, first); err != nil {
		t.Fatalf("first SetImportCandidateLibraryMatch: %v", err)
	}
	if err := s.SetImportCandidateLibraryMatch(ctx, queueID, second); !errors.Is(err, ErrImportCandidateMatchMismatch) {
		t.Fatalf("second SetImportCandidateLibraryMatch = %v, want ErrImportCandidateMatchMismatch", err)
	}
	if matchedIDOf(t, s, ctx, queueID) != first {
		t.Errorf("a manual match was replaced by %d", second)
	}
	if _, confidence, _ := exactFixtureQueueState(t, s, ctx, queueID); confidence != "manual" {
		t.Errorf("parse_confidence = %q, want manual", confidence)
	}
}

// exactFixtureQueueRow records one pending queue row and returns its id.
func exactFixtureQueueRow(t *testing.T, s *Store, ctx context.Context, source string) int64 {
	t.Helper()
	created, err := s.RecordImportCandidate(ctx, source, "release.mkv", 42)
	if err != nil || !created {
		t.Fatalf("RecordImportCandidate: created=%v err=%v", created, err)
	}
	id, found, err := s.ImportCandidateIDBySourcePath(ctx, source)
	if err != nil || !found {
		t.Fatalf("ImportCandidateIDBySourcePath: found=%v err=%v", found, err)
	}
	return id
}

// exactFixtureQueueState returns the stored match provenance and status.
func exactFixtureQueueState(t *testing.T, s *Store, ctx context.Context, id int64) (matched bool, confidence, status string) {
	t.Helper()
	var (
		cacheID sql.NullInt64
	)
	if err := s.DB.QueryRowContext(ctx,
		`SELECT matched_library_cache_id, COALESCE(parse_confidence, ''), status
		 FROM import_queue WHERE id = ?`, id).Scan(&cacheID, &confidence, &status); err != nil {
		t.Fatalf("read queue row %d: %v", id, err)
	}
	return cacheID.Valid, confidence, status
}

func matchedIDOf(t *testing.T, s *Store, ctx context.Context, id int64) int64 {
	t.Helper()
	var cacheID sql.NullInt64
	if err := s.DB.QueryRowContext(ctx,
		`SELECT matched_library_cache_id FROM import_queue WHERE id = ?`, id).Scan(&cacheID); err != nil {
		t.Fatalf("read queue row %d: %v", id, err)
	}
	return cacheID.Int64
}

// TestListUnmatchedPendingImportIDsAfterCursor covers the retry selector: only
// pending, unmatched rows, ordered by id, and the caller's cursor advances the
// window instead of the same oldest rows being selected forever.
func TestListUnmatchedPendingImportIDsAfterCursor(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	cacheID := exactFixtureRow(t, s, ctx, instance, "movie", "Matched", 2001, nil, nil)

	first := exactFixtureQueueRow(t, s, ctx, "/watch/a.mkv")
	second := exactFixtureQueueRow(t, s, ctx, "/watch/b.mkv")
	third := exactFixtureQueueRow(t, s, ctx, "/watch/c.mkv")
	manual := exactFixtureQueueRow(t, s, ctx, "/watch/manual.mkv")
	left := exactFixtureQueueRow(t, s, ctx, "/watch/left.mkv")
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE import_queue SET matched_library_cache_id = ?, parse_confidence = 'manual' WHERE id = ?`,
		cacheID, manual); err != nil {
		t.Fatalf("seed manual match: %v", err)
	}
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE import_queue SET status = 'ignored' WHERE id = ?`, left); err != nil {
		t.Fatalf("seed ignored row: %v", err)
	}

	firstWindow, err := s.ListUnmatchedPendingImportIDsAfter(ctx, 0, 2)
	if err != nil {
		t.Fatalf("ListUnmatchedPendingImportIDsAfter first: %v", err)
	}
	if len(firstWindow) != 2 || firstWindow[0] != first || firstWindow[1] != second {
		t.Fatalf("first window = %v, want [%d %d]", firstWindow, first, second)
	}

	secondWindow, err := s.ListUnmatchedPendingImportIDsAfter(ctx, second, 2)
	if err != nil {
		t.Fatalf("ListUnmatchedPendingImportIDsAfter second: %v", err)
	}
	if len(secondWindow) != 1 || secondWindow[0] != third {
		t.Fatalf("second window = %v, want [%d]", secondWindow, third)
	}

	tail, err := s.ListUnmatchedPendingImportIDsAfter(ctx, third, 2)
	if err != nil {
		t.Fatalf("ListUnmatchedPendingImportIDsAfter tail: %v", err)
	}
	if len(tail) != 0 {
		t.Fatalf("tail = %v, want none (exhausted)", tail)
	}
}

// TestApproveWithRequireExactMatchRefusesManualPick pins the gate's evidence
// guard at the write itself: a manual pick that keeps the SAME cache id still
// cannot be approved as an automatic match, so the row stays pending with its
// manual provenance and no auto_accepted badge. The same row then approves with
// the default approval, proving the guard is conditional on the gate's request.
func TestApproveWithRequireExactMatchRefusesManualPick(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	cacheID := exactFixtureRow(t, s, ctx, instance, "movie", "Same Target", 2001, nil, nil)
	queueID := exactFixtureQueueRow(t, s, ctx, "/watch/same-target.mkv")

	if applied, err := s.SetImportCandidateExactMatch(ctx, queueID, cacheID); err != nil || !applied {
		t.Fatalf("SetImportCandidateExactMatch: applied=%v err=%v", applied, err)
	}
	// The operator re-picks the cache row already matched.
	if err := s.SetImportCandidateLibraryMatch(ctx, queueID, cacheID); err != nil {
		t.Fatalf("manual re-pick: %v", err)
	}

	err = s.ApproveImportCandidate(ctx, queueID, ImportApproval{
		Tracks:            []ImportTrackSelection{{StreamIndex: 1, LangISO2: "pl"}},
		RequireExactMatch: true,
	})
	if !errors.Is(err, ErrImportCandidateState) {
		t.Fatalf("ApproveImportCandidate = %v, want ErrImportCandidateState", err)
	}
	_, confidence, status := exactFixtureQueueState(t, s, ctx, queueID)
	if status != string(ImportPendingApproval) {
		t.Errorf("status = %q, want pending_approval", status)
	}
	if confidence != parseConfidenceManual {
		t.Errorf("parse_confidence = %q, want %q", confidence, parseConfidenceManual)
	}
	var doc string
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(parsed_raw_json, '') FROM import_queue WHERE id = ?`, queueID).Scan(&doc); err != nil {
		t.Fatalf("read parsed_raw_json: %v", err)
	}
	if strings.Contains(doc, autoAcceptedJSONKey) {
		t.Errorf("parsed_raw_json carries %q after a refused gate approval: %s", autoAcceptedJSONKey, doc)
	}

	// The guard is the gate's, not approval's: the same manually-matched row
	// still approves with the default (operator) approval. A guard accidentally
	// made unconditional would refuse here and pass the rest of the suite.
	if err := s.ApproveImportCandidate(ctx, queueID, ImportApproval{
		Tracks: []ImportTrackSelection{{StreamIndex: 1, LangISO2: "pl"}},
	}); err != nil {
		t.Fatalf("operator approval of a manual match = %v, want nil", err)
	}
	_, confidence, status = exactFixtureQueueState(t, s, ctx, queueID)
	if status != string(ImportExtracting) {
		t.Errorf("status = %q, want extracting", status)
	}
	if confidence != parseConfidenceManual {
		t.Errorf("parse_confidence = %q, want %q after an operator approval", confidence, parseConfidenceManual)
	}
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(parsed_raw_json, '') FROM import_queue WHERE id = ?`, queueID).Scan(&doc); err != nil {
		t.Fatalf("read parsed_raw_json: %v", err)
	}
	if strings.Contains(doc, autoAcceptedJSONKey) {
		t.Errorf("operator approval wrote %q: %s", autoAcceptedJSONKey, doc)
	}
}

// automatchReadSchedule reads the persisted auto-match schedule of one row.
// The last-attempt column is read through COALESCE so the raw DATETIME text
// ("YYYY-MM-DD HH:MM:SS") is returned, "" when NULL.
func automatchReadSchedule(t *testing.T, s *Store, ctx context.Context, id int64) (attempts int, last string) {
	t.Helper()
	if err := s.DB.QueryRowContext(ctx,
		`SELECT auto_match_attempts, COALESCE(auto_match_last_attempt_at, '')
		 FROM import_queue WHERE id = ?`, id).Scan(&attempts, &last); err != nil {
		t.Fatalf("read auto-match schedule of row %d: %v", id, err)
	}
	return attempts, last
}

// automatchWriteSchedule seeds a row's auto-match attempts and last attempt.
func automatchWriteSchedule(t *testing.T, s *Store, ctx context.Context, id int64, attempts int, last string) {
	t.Helper()
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE import_queue
		 SET auto_match_attempts = ?, auto_match_last_attempt_at = ?
		 WHERE id = ?`, attempts, last, id); err != nil {
		t.Fatalf("seed auto-match schedule of row %d: %v", id, err)
	}
}

// automatchReadStatus reads just the status column of one row.
func automatchReadStatus(t *testing.T, s *Store, ctx context.Context, id int64) string {
	t.Helper()
	var status string
	if err := s.DB.QueryRowContext(ctx,
		`SELECT status FROM import_queue WHERE id = ?`, id).Scan(&status); err != nil {
		t.Fatalf("read status of row %d: %v", id, err)
	}
	return status
}

// TestListAutoMatchCandidatesReturnsAllEligibleWithoutCap pins the selector:
// every eligible pending row (more than the old 25-row pass cap) is returned in
// id order with its persisted schedule, while manual, pinned, matched and
// non-pending rows are excluded.
func TestListAutoMatchCandidatesReturnsAllEligibleWithoutCap(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	cacheID := exactFixtureRow(t, s, ctx, instance, "movie", "Matched", 2001, nil, nil)

	const eligibleCount = 32
	eligibleIDs := make([]int64, 0, eligibleCount)
	for i := 0; i < eligibleCount; i++ {
		id := exactFixtureQueueRow(t, s, ctx, fmt.Sprintf("/watch/eligible-%03d.mkv", i))
		eligibleIDs = append(eligibleIDs, id)
	}
	// Give the first row a non-default schedule so the reader is proven to
	// return the columns, not zero values.
	automatchWriteSchedule(t, s, ctx, eligibleIDs[0], 2, "2026-01-02 03:04:05")

	// Excluded: matched.
	matched := exactFixtureQueueRow(t, s, ctx, "/watch/matched.mkv")
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE import_queue SET matched_library_cache_id = ? WHERE id = ?`,
		cacheID, matched); err != nil {
		t.Fatalf("seed matched row: %v", err)
	}
	// Excluded: manual confidence (even without a cache match).
	manual := exactFixtureQueueRow(t, s, ctx, "/watch/manual.mkv")
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE import_queue SET parse_confidence = 'manual' WHERE id = ?`, manual); err != nil {
		t.Fatalf("seed manual row: %v", err)
	}
	// Excluded: pinned override columns.
	for i, col := range []string{
		"override_series_id = 7",
		"override_season_number = 0",
		"override_episode_numbers_json = '[1,2]'",
	} {
		pinned := exactFixtureQueueRow(t, s, ctx, fmt.Sprintf("/watch/pinned-%d.mkv", i))
		if _, err := s.DB.ExecContext(ctx,
			`UPDATE import_queue SET `+col+` WHERE id = ?`, pinned); err != nil {
			t.Fatalf("seed pinned row (%s): %v", col, err)
		}
	}
	// Excluded: non-pending rows.
	for i, status := range []ImportStatus{ImportIgnored, ImportExtracting, ImportFailed} {
		left := exactFixtureQueueRow(t, s, ctx, fmt.Sprintf("/watch/left-%d.mkv", i))
		if _, err := s.DB.ExecContext(ctx,
			`UPDATE import_queue SET status = ? WHERE id = ?`, string(status), left); err != nil {
			t.Fatalf("seed non-pending row (%s): %v", status, err)
		}
	}

	got, err := s.ListAutoMatchCandidates(ctx)
	if err != nil {
		t.Fatalf("ListAutoMatchCandidates: %v", err)
	}
	if len(got) != len(eligibleIDs) {
		t.Fatalf("candidates = %d, want %d (no cap, no exclusions admitted)", len(got), len(eligibleIDs))
	}
	for i, want := range eligibleIDs {
		if got[i].ID != want {
			t.Fatalf("candidate %d id = %d, want %d (ordered by id)", i, got[i].ID, want)
		}
	}
	if got[0].Attempts != 2 || got[0].LastAttempt != "2026-01-02 03:04:05" {
		t.Errorf("first candidate state = {Attempts:%d LastAttempt:%q}, want {2, 2026-01-02 03:04:05}",
			got[0].Attempts, got[0].LastAttempt)
	}
	for _, row := range got[1:] {
		if row.Attempts != 0 || row.LastAttempt != "" {
			t.Errorf("candidate %d state = {Attempts:%d LastAttempt:%q}, want zero/empty",
				row.ID, row.Attempts, row.LastAttempt)
		}
	}
}

// TestMarkAutoMatchAttemptGuardsAndIncrements pins the guarded status-preserving
// write: an eligible row increments attempts and stores the UTC timestamp
// without touching updated_at, while manual, matched, pinned, non-pending and
// missing rows are refused.
func TestMarkAutoMatchAttemptGuardsAndIncrements(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	cacheID := exactFixtureRow(t, s, ctx, instance, "movie", "Matched", 2001, nil, nil)

	eligible := exactFixtureQueueRow(t, s, ctx, "/watch/eligible.mkv")
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE import_queue SET updated_at = '2001-01-01 00:00:00' WHERE id = ?`, eligible); err != nil {
		t.Fatalf("seed updated_at sentinel: %v", err)
	}

	// A non-UTC wall clock must be stored as UTC (the column is declared UTC).
	firstAt := time.Date(2026, 2, 3, 5, 5, 6, 0, time.FixedZone("UTC+1", 3600))
	applied, err := s.MarkAutoMatchAttempt(ctx, eligible, firstAt)
	if err != nil || !applied {
		t.Fatalf("MarkAutoMatchAttempt first: applied=%v err=%v", applied, err)
	}
	attempts, last := automatchReadSchedule(t, s, ctx, eligible)
	if attempts != 1 || last != "2026-02-03 04:05:06" {
		t.Errorf("after first mark = (%d, %q), want (1, 2026-02-03 04:05:06)", attempts, last)
	}
	if status := automatchReadStatus(t, s, ctx, eligible); status != string(ImportPendingApproval) {
		t.Errorf("status = %q, want pending_approval", status)
	}
	var updatedAt string
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(updated_at, '') FROM import_queue WHERE id = ?`, eligible).Scan(&updatedAt); err != nil {
		t.Fatalf("read updated_at: %v", err)
	}
	if updatedAt != "2001-01-01 00:00:00" {
		t.Errorf("updated_at = %q, MarkAutoMatchAttempt must not touch it", updatedAt)
	}

	secondAt := time.Date(2026, 2, 3, 4, 5, 7, 0, time.UTC)
	applied, err = s.MarkAutoMatchAttempt(ctx, eligible, secondAt)
	if err != nil || !applied {
		t.Fatalf("MarkAutoMatchAttempt second: applied=%v err=%v", applied, err)
	}
	attempts, last = automatchReadSchedule(t, s, ctx, eligible)
	if attempts != 2 || last != "2026-02-03 04:05:07" {
		t.Errorf("after second mark = (%d, %q), want (2, 2026-02-03 04:05:07)", attempts, last)
	}

	// Guarded rows: each mark is refused and leaves the row untouched.
	guarded := []struct {
		name string
		seed string
	}{
		{"matched", `matched_library_cache_id = ` + fmt.Sprint(cacheID)},
		{"manual", `parse_confidence = 'manual'`},
		{"pinned series", `override_series_id = 7`},
		{"pinned season", `override_season_number = 0`},
		{"pinned episodes", `override_episode_numbers_json = '[1,2]'`},
		{"non-pending", `status = 'ignored'`},
	}
	for i, tc := range guarded {
		id := exactFixtureQueueRow(t, s, ctx, fmt.Sprintf("/watch/guarded-%d.mkv", i))
		if _, err := s.DB.ExecContext(ctx,
			`UPDATE import_queue SET `+tc.seed+` WHERE id = ?`, id); err != nil {
			t.Fatalf("seed guarded rows (%s): %v", tc.name, err)
		}
		applied, err := s.MarkAutoMatchAttempt(ctx, id, firstAt)
		if err != nil {
			t.Fatalf("MarkAutoMatchAttempt on %s: %v", tc.name, err)
		}
		if applied {
			t.Errorf("MarkAutoMatchAttempt applied on %s row; guard missing", tc.name)
		}
		attempts, last := automatchReadSchedule(t, s, ctx, id)
		if attempts != 0 || last != "" {
			t.Errorf("%s row schedule changed to (%d, %q), want (0, NULL)", tc.name, attempts, last)
		}
	}

	applied, err = s.MarkAutoMatchAttempt(ctx, 999999, firstAt)
	if err != nil {
		t.Fatalf("MarkAutoMatchAttempt missing row: %v", err)
	}
	if applied {
		t.Error("MarkAutoMatchAttempt applied on a missing row")
	}
}

// TestResetAutoMatchAttempts pins the manual-Identify reset: an eligible pending
// row returns to attempts 0 / NULL, while a row that left pending is a no-op.
func TestResetAutoMatchAttempts(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()

	pending := exactFixtureQueueRow(t, s, ctx, "/watch/pending.mkv")
	automatchWriteSchedule(t, s, ctx, pending, 3, "2026-03-04 05:06:07")
	if err := s.ResetAutoMatchAttempts(ctx, pending); err != nil {
		t.Fatalf("ResetAutoMatchAttempts pending: %v", err)
	}
	attempts, last := automatchReadSchedule(t, s, ctx, pending)
	if attempts != 0 || last != "" {
		t.Errorf("pending row after reset = (%d, %q), want (0, NULL)", attempts, last)
	}

	left := exactFixtureQueueRow(t, s, ctx, "/watch/left.mkv")
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE import_queue SET status = 'ignored' WHERE id = ?`, left); err != nil {
		t.Fatalf("seed ignored row: %v", err)
	}
	automatchWriteSchedule(t, s, ctx, left, 4, "2026-03-04 05:06:07")
	if err := s.ResetAutoMatchAttempts(ctx, left); err != nil {
		t.Fatalf("ResetAutoMatchAttempts ignored: %v", err)
	}
	attempts, last = automatchReadSchedule(t, s, ctx, left)
	if attempts != 4 || last != "2026-03-04 05:06:07" {
		t.Errorf("non-pending row after reset = (%d, %q), want unchanged (4, 2026-03-04 05:06:07)",
			attempts, last)
	}

	if err := s.ResetAutoMatchAttempts(ctx, 999999); err != nil {
		t.Errorf("ResetAutoMatchAttempts missing row = %v, want nil no-op", err)
	}
}

// TestRequeueRestoreAndOverrideResetAutoMatchAttempts proves every edited-row
// path resets the schedule in its own guarded write: requeue, restore and both
// manual override writes (a pick and Clear overrides).
func TestRequeueRestoreAndOverrideResetAutoMatchAttempts(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	ctx := context.Background()

	// Requeue: extracting -> pending_approval resets.
	requeued := exactFixtureQueueRow(t, s, ctx, "/watch/requeued.mkv")
	automatchWriteSchedule(t, s, ctx, requeued, 2, "2026-01-01 00:00:00")
	if err := s.ApproveImportCandidate(ctx, requeued, ImportApproval{
		Tracks: []ImportTrackSelection{{StreamIndex: 1, LangISO2: "pl"}},
	}); err != nil {
		t.Fatalf("ApproveImportCandidate: %v", err)
	}
	if err := s.RequeueImportCandidate(ctx, requeued); err != nil {
		t.Fatalf("RequeueImportCandidate: %v", err)
	}
	if attempts, last := automatchReadSchedule(t, s, ctx, requeued); attempts != 0 || last != "" {
		t.Errorf("requeued row schedule = (%d, %q), want (0, NULL)", attempts, last)
	}
	if status := automatchReadStatus(t, s, ctx, requeued); status != string(ImportPendingApproval) {
		t.Errorf("requeued row status = %q, want pending_approval", status)
	}

	// Restore: ignored -> pending_approval resets.
	restored := exactFixtureQueueRow(t, s, ctx, "/watch/restored.mkv")
	automatchWriteSchedule(t, s, ctx, restored, 3, "2026-01-01 00:00:00")
	if err := s.RejectImportCandidate(ctx, restored); err != nil {
		t.Fatalf("RejectImportCandidate: %v", err)
	}
	if err := s.RestoreImportCandidate(ctx, restored); err != nil {
		t.Fatalf("RestoreImportCandidate: %v", err)
	}
	if attempts, last := automatchReadSchedule(t, s, ctx, restored); attempts != 0 || last != "" {
		t.Errorf("restored row schedule = (%d, %q), want (0, NULL)", attempts, last)
	}
	if status := automatchReadStatus(t, s, ctx, restored); status != string(ImportPendingApproval) {
		t.Errorf("restored row status = %q, want pending_approval", status)
	}

	// Manual override pick and Clear overrides both reset via the CAS update.
	instance := exactFixtureInstance(t, s, ctx, "main", "radarr")
	cacheID := exactFixtureRow(t, s, ctx, instance, "movie", "Override Target", 2001, nil, nil)
	overridden := exactFixtureQueueRow(t, s, ctx, "/watch/overridden.mkv")
	automatchWriteSchedule(t, s, ctx, overridden, 4, "2026-01-01 00:00:00")

	picked := ImportManualOverride{
		MatchedLibraryCacheID: cacheID,
		ParseConfidence:       parseConfidenceManual,
	}
	if err := s.ApplyImportManualOverride(ctx, overridden, ImportManualOverride{}, picked); err != nil {
		t.Fatalf("ApplyImportManualOverride pick: %v", err)
	}
	if attempts, last := automatchReadSchedule(t, s, ctx, overridden); attempts != 0 || last != "" {
		t.Errorf("manual-override row schedule = (%d, %q), want (0, NULL)", attempts, last)
	}

	automatchWriteSchedule(t, s, ctx, overridden, 5, "2026-01-01 00:00:00")
	if err := s.ApplyImportManualOverride(ctx, overridden, picked, ClearImportManualOverride(picked)); err != nil {
		t.Fatalf("ApplyImportManualOverride clear: %v", err)
	}
	if attempts, last := automatchReadSchedule(t, s, ctx, overridden); attempts != 0 || last != "" {
		t.Errorf("clear-overrides row schedule = (%d, %q), want (0, NULL)", attempts, last)
	}
}
