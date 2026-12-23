package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

type overrideFixture struct {
	s        *Store
	ctx      context.Context
	sonarrID int64
	radarrID int64
}

func newOverrideFixture(t *testing.T) overrideFixture {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	return overrideFixture{
		s:        s,
		ctx:      ctx,
		sonarrID: libraryInstance(t, s, ctx, "Sonarr", "sonarr"),
		radarrID: libraryInstance(t, s, ctx, "Radarr", "radarr"),
	}
}

// seedOverrideQueue records one pending queue row with an optional
// parsed_raw_json document and returns its id.
func seedOverrideQueue(t *testing.T, s *Store, ctx context.Context, source, raw string) int64 {
	t.Helper()
	created, err := s.RecordImportCandidate(ctx, source, "release.mkv", 42)
	if err != nil || !created {
		t.Fatalf("RecordImportCandidate: created=%v err=%v", created, err)
	}
	var id int64
	if err := s.DB.QueryRowContext(ctx,
		`SELECT id FROM import_queue WHERE source_file_path = ?`, source).Scan(&id); err != nil {
		t.Fatalf("read queue id: %v", err)
	}
	if raw != "" {
		if _, err := s.DB.ExecContext(ctx,
			`UPDATE import_queue SET parsed_raw_json = ? WHERE id = ?`, raw, id); err != nil {
			t.Fatalf("seed parsed_raw_json: %v", err)
		}
	}
	return id
}

func snapshotOverride(t *testing.T, s *Store, ctx context.Context, id int64) ImportManualOverride {
	t.Helper()
	summary, found, err := s.ImportCandidateSummaryByID(ctx, id)
	if err != nil || !found {
		t.Fatalf("ImportCandidateSummaryByID(%d) found=%v err=%v", id, found, err)
	}
	return ImportManualOverride{
		MatchedLibraryCacheID:  summary.MatchedLibraryCacheID,
		ParseConfidence:        summary.ParseConfidence,
		OverrideSeriesID:       summary.OverrideSeriesID,
		OverrideSeasonNumber:   cloneInt(summary.OverrideSeasonNumber),
		OverrideEpisodeNumbers: append([]int(nil), summary.OverrideEpisodeNumbers...),
		MatchedBy:              summary.MatchedBy,
	}
}

func cloneInt(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

type storedOverrideRow struct {
	status     string
	matchedID  sql.NullInt64
	confidence sql.NullString
	seriesID   sql.NullInt64
	season     sql.NullInt64
	episodes   sql.NullString
	parsedRaw  sql.NullString
}

func readStoredOverride(t *testing.T, s *Store, ctx context.Context, id int64) storedOverrideRow {
	t.Helper()
	var row storedOverrideRow
	if err := s.DB.QueryRowContext(ctx, `
		SELECT status, matched_library_cache_id, parse_confidence,
		       override_series_id, override_season_number,
		       override_episode_numbers_json, parsed_raw_json
		FROM import_queue WHERE id = ?`, id).Scan(
		&row.status, &row.matchedID, &row.confidence,
		&row.seriesID, &row.season, &row.episodes, &row.parsedRaw); err != nil {
		t.Fatalf("read stored override row %d: %v", id, err)
	}
	return row
}

func seedExactEpisodeQueue(t *testing.T, s *Store, ctx context.Context, source string, cacheID int64, raw string) int64 {
	t.Helper()
	id := seedOverrideQueue(t, s, ctx, source, raw)
	if _, err := s.DB.ExecContext(ctx, `
		UPDATE import_queue SET matched_library_cache_id = ?, parse_confidence = 'exact'
		WHERE id = ?`, cacheID, id); err != nil {
		t.Fatalf("seed exact queue match: %v", err)
	}
	return id
}

func TestImportManualOverrideSummaryRoundTrip(t *testing.T) {
	f := newOverrideFixture(t)
	epID := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 7, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})

	// Fresh row decodes NULL overrides as zero/nil and has no series.
	fresh := seedOverrideQueue(t, f.s, f.ctx, "/watch/fresh.mkv", "")
	summary, found, err := f.s.ImportCandidateSummaryByID(f.ctx, fresh)
	if err != nil || !found {
		t.Fatalf("summary fresh: found=%v err=%v", found, err)
	}
	if summary.SeriesID != 0 || summary.OverrideSeriesID != 0 ||
		summary.OverrideSeasonNumber != nil || summary.OverrideEpisodeNumbers != nil {
		t.Fatalf("fresh summary overrides = series %d pin %d season %v episodes %v, want zero/nil",
			summary.SeriesID, summary.OverrideSeriesID, summary.OverrideSeasonNumber, summary.OverrideEpisodeNumbers)
	}

	// Round-trip season 0 (specials) and a sorted multi-episode pin, plus the
	// matched episode row's series id.
	expected := snapshotOverride(t, f.s, f.ctx, fresh)
	season := 0
	next := ImportManualOverride{
		ParseConfidence:        parseConfidenceUnmatched,
		OverrideSeriesID:       7,
		OverrideSeasonNumber:   &season,
		OverrideEpisodeNumbers: []int{3, 4},
	}
	if err := f.s.ApplyImportManualOverride(f.ctx, fresh, expected, next); err != nil {
		t.Fatalf("ApplyImportManualOverride: %v", err)
	}
	summary, _, err = f.s.ImportCandidateSummaryByID(f.ctx, fresh)
	if err != nil {
		t.Fatalf("summary after apply: %v", err)
	}
	if summary.OverrideSeriesID != 7 ||
		summary.OverrideSeasonNumber == nil || *summary.OverrideSeasonNumber != 0 ||
		!reflect.DeepEqual(summary.OverrideEpisodeNumbers, []int{3, 4}) {
		t.Fatalf("summary overrides = series %d season %v episodes %v",
			summary.OverrideSeriesID, summary.OverrideSeasonNumber, summary.OverrideEpisodeNumbers)
	}

	// A matched episode carries SeriesID from the cache row.
	matched := seedOverrideQueue(t, f.s, f.ctx, "/watch/matched.mkv", "")
	if err := f.s.ApplyImportManualOverride(f.ctx, matched,
		snapshotOverride(t, f.s, f.ctx, matched),
		ImportManualOverride{MatchedLibraryCacheID: epID, ParseConfidence: parseConfidenceManual, OverrideSeriesID: 7}); err != nil {
		t.Fatalf("ApplyImportManualOverride matched episode: %v", err)
	}
	summary, _, err = f.s.ImportCandidateSummaryByID(f.ctx, matched)
	if err != nil {
		t.Fatalf("summary matched episode: %v", err)
	}
	if summary.SeriesID != 7 || summary.MatchedLibraryCacheID != epID {
		t.Errorf("matched summary SeriesID = %d matched = %d, want 7/%d", summary.SeriesID, summary.MatchedLibraryCacheID, epID)
	}
}

func TestImportManualOverrideMalformedStoredJSONSurfacesReadError(t *testing.T) {
	f := newOverrideFixture(t)
	for _, raw := range []string{`not-json`, `{"episode":1}`, `[]`} {
		t.Run(raw, func(t *testing.T) {
			id := seedOverrideQueue(t, f.s, f.ctx, "/watch/bad-"+strings.ReplaceAll(raw, "/", "_")+".mkv", "")
			if _, err := f.s.DB.ExecContext(f.ctx,
				`UPDATE import_queue SET override_episode_numbers_json = ? WHERE id = ?`, raw, id); err != nil {
				t.Fatalf("seed malformed override: %v", err)
			}
			if _, _, err := f.s.ImportCandidateSummaryByID(f.ctx, id); err == nil {
				t.Fatalf("ImportCandidateSummaryByID accepted malformed override JSON %q", raw)
			}
			if _, err := f.s.ListPendingImportCandidates(f.ctx); err == nil {
				t.Fatalf("ListPendingImportCandidates accepted malformed override JSON %q", raw)
			}
		})
	}
}

func TestImportManualOverrideApplyWritesAndClearsEvidence(t *testing.T) {
	f := newOverrideFixture(t)
	epID := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 7, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})
	raw := `{"identity":{"outcome":"exact","title":"Show","year":2020,"media_type":"episode","matched_by":"tvdb","season_numbers":[1],"episode_numbers":[2]},"language_assignments":{"0":"pl"},"other":"keep"}`
	id := seedExactEpisodeQueue(t, f.s, f.ctx, "/watch/evidence.mkv", epID, raw)

	expected := snapshotOverride(t, f.s, f.ctx, id)
	if expected.MatchedBy != "tvdb" || expected.MatchedLibraryCacheID != epID {
		t.Fatalf("expected snapshot = %+v, want matched %d evidence tvdb", expected, epID)
	}
	next := ImportManualOverride{
		MatchedLibraryCacheID: epID,
		ParseConfidence:       parseConfidenceManual,
		OverrideSeriesID:      7,
		ClearMatchedBy:        true,
	}
	if err := f.s.ApplyImportManualOverride(f.ctx, id, expected, next); err != nil {
		t.Fatalf("ApplyImportManualOverride: %v", err)
	}

	stored := readStoredOverride(t, f.s, f.ctx, id)
	if stored.status != "pending_approval" || !stored.matchedID.Valid || stored.matchedID.Int64 != epID ||
		stored.confidence.String != parseConfidenceManual ||
		!stored.seriesID.Valid || stored.seriesID.Int64 != 7 ||
		stored.season.Valid || stored.episodes.Valid {
		t.Fatalf("stored row = %+v", stored)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stored.parsedRaw.String), &doc); err != nil {
		t.Fatalf("decode stored doc: %v", err)
	}
	if _, ok := doc["other"]; !ok {
		t.Errorf("other document member lost: %s", stored.parsedRaw.String)
	}
	if string(doc["language_assignments"]) != `{"0":"pl"}` {
		t.Errorf("language_assignments = %s, want preserved", doc["language_assignments"])
	}
	var identity map[string]any
	if err := json.Unmarshal(doc["identity"], &identity); err != nil {
		t.Fatalf("decode identity: %v", err)
	}
	if _, ok := identity[matchedByJSONKey]; ok {
		t.Errorf("matched_by survived a manual write: %s", doc["identity"])
	}
	if identity["outcome"] != "exact" || identity["title"] != "Show" || identity["year"] != float64(2020) {
		t.Errorf("parsed identity changed: %s", doc["identity"])
	}
	if !reflect.DeepEqual(identity["season_numbers"], []any{float64(1)}) ||
		!reflect.DeepEqual(identity["episode_numbers"], []any{float64(2)}) {
		t.Errorf("parsed coordinates changed: %s", doc["identity"])
	}
}

func TestImportManualOverrideApplyUnresolvedPinnedRow(t *testing.T) {
	f := newOverrideFixture(t)
	raw := `{"identity":{"outcome":"not_in_library","title":"Show","year":2020,"season_numbers":[1],"episode_numbers":[2]}}`
	id := seedOverrideQueue(t, f.s, f.ctx, "/watch/unresolved.mkv", raw)

	season := 2
	next := ImportManualOverride{
		ParseConfidence:        parseConfidenceUnmatched,
		OverrideSeriesID:       7,
		OverrideSeasonNumber:   &season,
		OverrideEpisodeNumbers: []int{3, 4},
	}
	if err := f.s.ApplyImportManualOverride(f.ctx, id,
		snapshotOverride(t, f.s, f.ctx, id), next); err != nil {
		t.Fatalf("ApplyImportManualOverride unresolved pin: %v", err)
	}
	stored := readStoredOverride(t, f.s, f.ctx, id)
	if stored.matchedID.Valid {
		t.Errorf("unresolved pin matched cache id = %+v, want NULL", stored.matchedID)
	}
	if stored.confidence.String != parseConfidenceUnmatched ||
		!stored.seriesID.Valid || stored.seriesID.Int64 != 7 ||
		!stored.season.Valid || stored.season.Int64 != 2 ||
		!stored.episodes.Valid || stored.episodes.String != "[3,4]" {
		t.Errorf("stored unresolved pin = %+v", stored)
	}
	if !strings.Contains(stored.parsedRaw.String, `"not_in_library"`) ||
		!strings.Contains(stored.parsedRaw.String, `"season_numbers":[1]`) {
		t.Errorf("parsed identity not preserved: %s", stored.parsedRaw.String)
	}
}

func TestImportManualOverrideValidationRefusals(t *testing.T) {
	f := newOverrideFixture(t)
	movieID := hierarchyMovie(t, f.s, f.ctx, f.radarrID, 501, "Movie", "", 2001, "/media/movie.mkv", "eligible")
	id := seedOverrideQueue(t, f.s, f.ctx, "/watch/validation.mkv", "")
	expected := snapshotOverride(t, f.s, f.ctx, id)

	zero := 0
	three := 3
	negOne := -1
	negSeason := -2
	invalid := []struct {
		name string
		next ImportManualOverride
	}{
		{"season without series", ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeasonNumber: &zero}},
		{"episodes without series", ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideEpisodeNumbers: []int{1}}},
		{"empty episodes", ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeriesID: 7, OverrideEpisodeNumbers: []int{}}},
		{"unsorted episodes", ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeriesID: 7, OverrideEpisodeNumbers: []int{4, 3}}},
		{"duplicate episodes", ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeriesID: 7, OverrideEpisodeNumbers: []int{3, 3}}},
		{"negative episode", ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeriesID: 7, OverrideEpisodeNumbers: []int{negOne}}},
		{"negative season", ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeriesID: 7, OverrideSeasonNumber: &negSeason}},
		{"negative series", ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeriesID: -7}},
		{"negative matched id", ImportManualOverride{MatchedLibraryCacheID: -1, ParseConfidence: parseConfidenceManual}},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			err := f.s.ApplyImportManualOverride(f.ctx, id, expected, tc.next)
			if !errors.Is(err, ErrImportManualOverrideInvalid) {
				t.Fatalf("err = %v, want ErrImportManualOverrideInvalid", err)
			}
			if got := readStoredOverride(t, f.s, f.ctx, id); got.matchedID.Valid || got.confidence.Valid ||
				got.seriesID.Valid || got.season.Valid || got.episodes.Valid {
				t.Errorf("refused validation wrote row: %+v", got)
			}
		})
	}

	t.Run("movie target cannot carry overrides", func(t *testing.T) {
		movieRow := seedOverrideQueue(t, f.s, f.ctx, "/watch/movie-invalid.mkv", "")
		movieExpected := snapshotOverride(t, f.s, f.ctx, movieRow)
		err := f.s.ApplyImportManualOverride(f.ctx, movieRow, movieExpected, ImportManualOverride{
			MatchedLibraryCacheID:  movieID,
			ParseConfidence:        parseConfidenceManual,
			OverrideSeriesID:       7,
			OverrideEpisodeNumbers: []int{three},
		})
		if !errors.Is(err, ErrImportManualOverrideInvalid) {
			t.Fatalf("err = %v, want ErrImportManualOverrideInvalid", err)
		}
		if got := readStoredOverride(t, f.s, f.ctx, movieRow); got.matchedID.Valid || got.seriesID.Valid {
			t.Errorf("refused movie override wrote row: %+v", got)
		}
	})

	t.Run("unknown matched cache id", func(t *testing.T) {
		err := f.s.ApplyImportManualOverride(f.ctx, id, expected, ImportManualOverride{
			MatchedLibraryCacheID: 999999,
			ParseConfidence:       parseConfidenceManual,
		})
		if !errors.Is(err, ErrLibraryCacheNotFound) {
			t.Fatalf("err = %v, want ErrLibraryCacheNotFound", err)
		}
	})
}

func TestImportManualOverrideApplyRefusesUnknownNonPendingVanishedAndRace(t *testing.T) {
	f := newOverrideFixture(t)
	epID := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 7, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})
	raw := `{"identity":{"outcome":"exact","title":"Show","year":2020,"matched_by":"tvdb","season_numbers":[1],"episode_numbers":[2]}}`

	t.Run("unknown row", func(t *testing.T) {
		err := f.s.ApplyImportManualOverride(f.ctx, 999999, ImportManualOverride{}, ImportManualOverride{})
		if !errors.Is(err, ErrImportCandidateNotFound) {
			t.Fatalf("err = %v, want ErrImportCandidateNotFound", err)
		}
	})

	t.Run("non-pending row", func(t *testing.T) {
		id := seedOverrideQueue(t, f.s, f.ctx, "/watch/nonpending.mkv", "")
		expected := snapshotOverride(t, f.s, f.ctx, id)
		if err := f.s.RejectImportCandidate(f.ctx, id); err != nil {
			t.Fatalf("RejectImportCandidate: %v", err)
		}
		err := f.s.ApplyImportManualOverride(f.ctx, id, expected, ImportManualOverride{ParseConfidence: parseConfidenceUnmatched})
		if !errors.Is(err, ErrImportCandidateState) {
			t.Fatalf("err = %v, want ErrImportCandidateState", err)
		}
	})

	t.Run("vanished row", func(t *testing.T) {
		id := seedOverrideQueue(t, f.s, f.ctx, "/watch/vanished.mkv", "")
		if _, err := f.s.DB.ExecContext(f.ctx, `DELETE FROM import_queue WHERE id = ?`, id); err != nil {
			t.Fatalf("delete row: %v", err)
		}
		err := f.s.ApplyImportManualOverride(f.ctx, id, ImportManualOverride{}, ImportManualOverride{})
		if !errors.Is(err, ErrImportCandidateNotFound) {
			t.Fatalf("err = %v, want ErrImportCandidateNotFound", err)
		}
	})

	raceCases := []struct {
		name   string
		mutate string
		args   func(id int64) []any
	}{
		{"matched id changed", `UPDATE import_queue SET matched_library_cache_id = NULL WHERE id = ?`, func(id int64) []any { return []any{id} }},
		{"confidence changed", `UPDATE import_queue SET parse_confidence = 'manual' WHERE id = ?`, func(id int64) []any { return []any{id} }},
		{"override series changed", `UPDATE import_queue SET override_series_id = 9 WHERE id = ?`, func(id int64) []any { return []any{id} }},
		{"override season changed", `UPDATE import_queue SET override_season_number = 3 WHERE id = ?`, func(id int64) []any { return []any{id} }},
		{"override episodes changed", `UPDATE import_queue SET override_episode_numbers_json = '[2,3]' WHERE id = ?`, func(id int64) []any { return []any{id} }},
		{"identity evidence changed", `UPDATE import_queue SET parsed_raw_json = '{"identity":{"outcome":"exact","title":"Show","year":2020,"matched_by":"imdb","season_numbers":[1],"episode_numbers":[2]}}' WHERE id = ?`, func(id int64) []any { return []any{id} }},
	}
	for _, tc := range raceCases {
		t.Run("race "+tc.name, func(t *testing.T) {
			id := seedOverrideQueue(t, f.s, f.ctx, "/watch/race-"+tc.name+".mkv", raw)
			if _, err := f.s.DB.ExecContext(f.ctx, `
				UPDATE import_queue SET matched_library_cache_id = ?, parse_confidence = 'exact',
				       override_series_id = 7, override_season_number = 1,
				       override_episode_numbers_json = '[1,2]'
				WHERE id = ?`, epID, id); err != nil {
				t.Fatalf("seed expected state: %v", err)
			}
			expected := snapshotOverride(t, f.s, f.ctx, id)
			if _, err := f.s.DB.ExecContext(f.ctx, tc.mutate, tc.args(id)...); err != nil {
				t.Fatalf("mutate race state: %v", err)
			}
			next := ImportManualOverride{
				MatchedLibraryCacheID:  epID,
				ParseConfidence:        parseConfidenceManual,
				OverrideSeriesID:       7,
				OverrideSeasonNumber:   expected.OverrideSeasonNumber,
				OverrideEpisodeNumbers: []int{1, 2},
				ClearMatchedBy:         true,
			}
			err := f.s.ApplyImportManualOverride(f.ctx, id, expected, next)
			if !errors.Is(err, ErrImportCandidateRowChanged) {
				t.Fatalf("err = %v, want ErrImportCandidateRowChanged", err)
			}
		})
	}
}

func TestClearImportManualOverrideHelperAndApply(t *testing.T) {
	f := newOverrideFixture(t)
	epID := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 7, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})
	raw := `{"identity":{"outcome":"not_in_library","title":"Show","year":2020,"season_numbers":[1],"episode_numbers":[2]},"language_assignments":{"0":"pl"},"other":"keep"}`
	id := seedOverrideQueue(t, f.s, f.ctx, "/watch/clear.mkv", raw)
	season := 2
	if err := f.s.ApplyImportManualOverride(f.ctx, id,
		snapshotOverride(t, f.s, f.ctx, id),
		ImportManualOverride{
			MatchedLibraryCacheID:  epID,
			ParseConfidence:        parseConfidenceManual,
			OverrideSeriesID:       7,
			OverrideSeasonNumber:   &season,
			OverrideEpisodeNumbers: []int{3},
			ClearMatchedBy:         true,
		}); err != nil {
		t.Fatalf("seed manual row: %v", err)
	}

	expected := snapshotOverride(t, f.s, f.ctx, id)
	clear := ClearImportManualOverride(expected)
	if clear.MatchedLibraryCacheID != 0 || clear.ParseConfidence != parseConfidenceUnmatched ||
		clear.OverrideSeriesID != 0 || clear.OverrideSeasonNumber != nil ||
		clear.OverrideEpisodeNumbers != nil || !clear.ClearMatchedBy {
		t.Fatalf("ClearImportManualOverride = %+v", clear)
	}
	if err := f.s.ApplyImportManualOverride(f.ctx, id, expected, clear); err != nil {
		t.Fatalf("Apply clear: %v", err)
	}
	stored := readStoredOverride(t, f.s, f.ctx, id)
	if stored.status != "pending_approval" || stored.matchedID.Valid ||
		stored.confidence.String != parseConfidenceUnmatched ||
		stored.seriesID.Valid || stored.season.Valid || stored.episodes.Valid {
		t.Fatalf("cleared row = %+v", stored)
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stored.parsedRaw.String), &doc); err != nil {
		t.Fatalf("decode cleared doc: %v", err)
	}
	if _, ok := doc["other"]; !ok {
		t.Errorf("other member lost on clear: %s", stored.parsedRaw.String)
	}
	if string(doc["language_assignments"]) != `{"0":"pl"}` {
		t.Errorf("language assignments lost on clear: %s", stored.parsedRaw.String)
	}
	if strings.Contains(string(doc["identity"]), matchedByJSONKey) ||
		!strings.Contains(string(doc["identity"]), `"not_in_library"`) {
		t.Errorf("identity changed unexpectedly on clear: %s", doc["identity"])
	}

	// Defensive: an automatic exact row that somehow carried override columns
	// keeps its match, confidence and evidence when the overrides are cleared.
	exactID := seedExactEpisodeQueue(t, f.s, f.ctx, "/watch/exact-overrides.mkv", epID,
		`{"identity":{"outcome":"exact","title":"Show","year":2020,"matched_by":"tvdb","season_numbers":[1],"episode_numbers":[2]}}`)
	if _, err := f.s.DB.ExecContext(f.ctx, `
		UPDATE import_queue SET override_series_id = 7, override_season_number = 1,
		       override_episode_numbers_json = '[2]'
		WHERE id = ?`, exactID); err != nil {
		t.Fatalf("seed exact overrides: %v", err)
	}
	exactExpected := snapshotOverride(t, f.s, f.ctx, exactID)
	exactClear := ClearImportManualOverride(exactExpected)
	if exactClear.MatchedLibraryCacheID != epID || exactClear.ParseConfidence != parseConfidenceExact ||
		exactClear.ClearMatchedBy {
		t.Fatalf("exact ClearImportManualOverride = %+v", exactClear)
	}
	if err := f.s.ApplyImportManualOverride(f.ctx, exactID, exactExpected, exactClear); err != nil {
		t.Fatalf("Apply exact clear: %v", err)
	}
	exactStored := readStoredOverride(t, f.s, f.ctx, exactID)
	if !exactStored.matchedID.Valid || exactStored.matchedID.Int64 != epID ||
		exactStored.confidence.String != parseConfidenceExact ||
		exactStored.seriesID.Valid || exactStored.season.Valid || exactStored.episodes.Valid {
		t.Fatalf("exact cleared row = %+v", exactStored)
	}
	if !strings.Contains(exactStored.parsedRaw.String, `"matched_by":"tvdb"`) {
		t.Errorf("exact evidence lost on defensive clear: %s", exactStored.parsedRaw.String)
	}
}

func TestImportManualOverrideSurvivesLifecycleTransitions(t *testing.T) {
	f := newOverrideFixture(t)
	season := 1
	pinnedID := seedOverrideQueue(t, f.s, f.ctx, "/watch/lifecycle-pinned.mkv", `{"identity":{"outcome":"not_in_library","title":"Show"}}`)
	if err := f.s.ApplyImportManualOverride(f.ctx, pinnedID,
		snapshotOverride(t, f.s, f.ctx, pinnedID),
		ImportManualOverride{
			ParseConfidence:        parseConfidenceUnmatched,
			OverrideSeriesID:       7,
			OverrideSeasonNumber:   &season,
			OverrideEpisodeNumbers: []int{2},
		}); err != nil {
		t.Fatalf("seed pinned row: %v", err)
	}
	for _, step := range []struct {
		name string
		fn   func(context.Context, int64) error
	}{
		{"reject", f.s.RejectImportCandidate},
		{"restore", f.s.RestoreImportCandidate},
	} {
		if err := step.fn(f.ctx, pinnedID); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		stored := readStoredOverride(t, f.s, f.ctx, pinnedID)
		if !stored.seriesID.Valid || stored.seriesID.Int64 != 7 ||
			!stored.season.Valid || stored.season.Int64 != 1 ||
			!stored.episodes.Valid || stored.episodes.String != "[2]" ||
			stored.confidence.String != parseConfidenceUnmatched {
			t.Fatalf("after %s pinned overrides changed: %+v", step.name, stored)
		}
	}

	epID := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 7, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})
	matchedID := seedOverrideQueue(t, f.s, f.ctx, "/watch/lifecycle-matched.mkv", `{"identity":{"outcome":"exact","title":"Show"}}`)
	if err := f.s.ApplyImportManualOverride(f.ctx, matchedID,
		snapshotOverride(t, f.s, f.ctx, matchedID),
		ImportManualOverride{
			MatchedLibraryCacheID:  epID,
			ParseConfidence:        parseConfidenceManual,
			OverrideSeriesID:       7,
			OverrideSeasonNumber:   &season,
			OverrideEpisodeNumbers: []int{2},
			ClearMatchedBy:         true,
		}); err != nil {
		t.Fatalf("seed matched manual row: %v", err)
	}
	if err := f.s.ApproveImportCandidate(f.ctx, matchedID, ImportApproval{
		Tracks: []ImportTrackSelection{{StreamIndex: 1, LangISO2: "pl"}},
	}); err != nil {
		t.Fatalf("ApproveImportCandidate: %v", err)
	}
	stored := readStoredOverride(t, f.s, f.ctx, matchedID)
	if stored.status != "extracting" || !stored.seriesID.Valid || stored.seriesID.Int64 != 7 ||
		!stored.season.Valid || stored.season.Int64 != 1 ||
		!stored.episodes.Valid || stored.episodes.String != "[2]" {
		t.Fatalf("approve changed overrides: %+v", stored)
	}
	if err := f.s.RequeueImportCandidate(f.ctx, matchedID); err != nil {
		t.Fatalf("RequeueImportCandidate: %v", err)
	}
	stored = readStoredOverride(t, f.s, f.ctx, matchedID)
	if stored.status != "pending_approval" || !stored.matchedID.Valid || stored.matchedID.Int64 != epID ||
		!stored.seriesID.Valid || stored.seriesID.Int64 != 7 ||
		!stored.season.Valid || stored.season.Int64 != 1 ||
		!stored.episodes.Valid || stored.episodes.String != "[2]" {
		t.Fatalf("requeue changed overrides: %+v", stored)
	}
}

func TestPinnedUnresolvedSeriesIsNotAutoMatched(t *testing.T) {
	f := newOverrideFixture(t)
	epID := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 7, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})
	normal := seedOverrideQueue(t, f.s, f.ctx, "/watch/auto-normal.mkv", "")
	pinned := seedOverrideQueue(t, f.s, f.ctx, "/watch/auto-pinned.mkv", `{"identity":{"outcome":"not_in_library"}}`)
	if _, err := f.s.DB.ExecContext(f.ctx, `
		UPDATE import_queue SET override_series_id = 7, parse_confidence = 'unmatched' WHERE id = ?`, pinned); err != nil {
		t.Fatalf("seed pinned row: %v", err)
	}
	manualConfidence := seedOverrideQueue(t, f.s, f.ctx, "/watch/auto-manual.mkv", "")
	if _, err := f.s.DB.ExecContext(f.ctx,
		`UPDATE import_queue SET parse_confidence = 'manual' WHERE id = ?`, manualConfidence); err != nil {
		t.Fatalf("seed manual-confidence row: %v", err)
	}

	ids, err := f.s.ListUnmatchedPendingImportIDsAfter(f.ctx, 0, 10)
	if err != nil {
		t.Fatalf("ListUnmatchedPendingImportIDsAfter: %v", err)
	}
	if !reflect.DeepEqual(ids, []int64{normal}) {
		t.Fatalf("unmatched retry list = %v, want only normal row %d", ids, normal)
	}

	for _, id := range []int64{pinned, manualConfidence} {
		applied, err := f.s.RecordImportIdentity(f.ctx, id, ImportIdentity{
			Outcome: "exact", Title: "Show", Year: 2020, MatchedBy: "tvdb",
		})
		if err != nil || applied {
			t.Fatalf("RecordImportIdentity(%d) applied=%v err=%v, want refused", id, applied, err)
		}
		applied, err = f.s.SetImportCandidateExactMatch(f.ctx, id, epID)
		if err != nil || applied {
			t.Fatalf("SetImportCandidateExactMatch(%d) applied=%v err=%v, want refused", id, applied, err)
		}
		if stored := readStoredOverride(t, f.s, f.ctx, id); stored.matchedID.Valid {
			t.Errorf("row %d gained a match from auto writers: %+v", id, stored)
		}
		ident, err := f.s.ImportCandidateIdentify(f.ctx, id)
		if err != nil {
			t.Fatalf("ImportCandidateIdentify(%d): %v", id, err)
		}
		if !ident.ManualAssignment {
			t.Errorf("ImportCandidateIdentify(%d).ManualAssignment = false, want true", id)
		}
	}
	ident, err := f.s.ImportCandidateIdentify(f.ctx, normal)
	if err != nil {
		t.Fatalf("ImportCandidateIdentify(normal): %v", err)
	}
	if ident.ManualAssignment {
		t.Error("normal row reported ManualAssignment = true")
	}
	if got, err := f.s.RecordImportIdentity(f.ctx, pinned, ImportIdentity{Outcome: "not_in_library"}); err != nil || got {
		t.Errorf("late identity overwrote pinned row: applied=%v err=%v", got, err)
	}
}

func TestManualOverrideSurvivesLibraryRescan(t *testing.T) {
	s, ctx, sonarr := hierarchyStore(t)
	const (
		seriesID = 7
		season   = 1
		episode  = 2
	)
	externalID := int64(seriesID*100000 + season*1000 + episode)
	epID := hierarchyEpisode(t, s, ctx, sonarr, seriesID, season, episode, "Show", 2020,
		hierarchyEpisodeOpts{AirDate: "2020-01-02", TargetFile: "/media/tv/Show/S01E02.mkv"})
	raw := `{"identity":{"outcome":"exact","title":"Show","year":2020,"season_numbers":[1],"episode_numbers":[2]},"language_assignments":{"0":"pl"}}`
	id := seedOverrideQueue(t, s, ctx, "/watch/rescan.mkv", raw)
	seasonPtr := season
	if err := s.ApplyImportManualOverride(ctx, id,
		snapshotOverride(t, s, ctx, id),
		ImportManualOverride{
			MatchedLibraryCacheID:  epID,
			ParseConfidence:        parseConfidenceManual,
			OverrideSeriesID:       seriesID,
			OverrideSeasonNumber:   &seasonPtr,
			OverrideEpisodeNumbers: []int{episode},
			ClearMatchedBy:         true,
		}); err != nil {
		t.Fatalf("seed manual override row: %v", err)
	}
	before := readStoredOverride(t, s, ctx, id)

	item := episodeItem(externalID, seriesID, season, episode)
	item.Title = "Show Renamed"
	item.EpisodeTitle = "Renamed Episode"
	item.AirDate = "2021-05-06"
	item.TargetFilePath = "/media/tv/Show Renamed/S01E02.mkv"
	if err := s.UpdateLibraryCacheItem(ctx, sonarr, item); err != nil {
		t.Fatalf("UpdateLibraryCacheItem: %v", err)
	}
	var airDate string
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(air_date, '') FROM arr_library_cache WHERE id = ?`, epID).Scan(&airDate); err != nil {
		t.Fatalf("read cache air_date after update: %v", err)
	}
	if airDate != "2021-05-06" {
		t.Fatalf("library cache air_date = %q, want updated 2021-05-06", airDate)
	}
	afterUpdate := readStoredOverride(t, s, ctx, id)
	if afterUpdate.status != before.status ||
		afterUpdate.matchedID != before.matchedID ||
		afterUpdate.confidence != before.confidence ||
		afterUpdate.seriesID != before.seriesID ||
		afterUpdate.season != before.season ||
		afterUpdate.episodes != before.episodes ||
		afterUpdate.parsedRaw != before.parsedRaw {
		t.Fatalf("UpdateLibraryCacheItem changed queue row:\nbefore=%+v\nafter=%+v", before, afterUpdate)
	}

	item.Title = "Show Synced"
	item.AirDate = "2022-07-08"
	stats, err := s.SyncLibraryCache(ctx, sonarr, []LibraryCacheItem{item})
	if err != nil {
		t.Fatalf("SyncLibraryCache: %v", err)
	}
	if stats.Updated != 1 {
		t.Fatalf("SyncLibraryCache stats = %+v, want 1 updated", stats)
	}
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(air_date, '') FROM arr_library_cache WHERE id = ?`, epID).Scan(&airDate); err != nil {
		t.Fatalf("read cache air_date after sync: %v", err)
	}
	if airDate != "2022-07-08" {
		t.Fatalf("library cache air_date = %q, want updated 2022-07-08", airDate)
	}
	afterSync := readStoredOverride(t, s, ctx, id)
	if !reflect.DeepEqual(afterSync, before) {
		t.Fatalf("SyncLibraryCache changed queue row:\nbefore=%+v\nafter=%+v", before, afterSync)
	}
	summary, found, err := s.ImportCandidateSummaryByID(ctx, id)
	if err != nil || !found {
		t.Fatalf("ImportCandidateSummaryByID after rescan: found=%v err=%v", found, err)
	}
	if !summary.Matched || summary.MatchedLibraryCacheID != epID ||
		summary.ParseConfidence != parseConfidenceManual ||
		summary.SeriesID != seriesID ||
		summary.OverrideSeriesID != seriesID ||
		summary.OverrideSeasonNumber == nil || *summary.OverrideSeasonNumber != season ||
		!reflect.DeepEqual(summary.OverrideEpisodeNumbers, []int{episode}) {
		t.Fatalf("summary after rescan changed: %+v", summary)
	}
}

func TestEpisodeCacheIDByCoordinate(t *testing.T) {
	f := newOverrideFixture(t)
	first := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 3, 1, 1, "Show", 2020, hierarchyEpisodeOpts{})
	hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 3, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})
	special := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 3, 0, 1, "Show", 2020, hierarchyEpisodeOpts{})

	got, found, err := f.s.EpisodeCacheIDByCoordinate(f.ctx, 3, 1, 1)
	if err != nil || !found || got != first {
		t.Fatalf("resolve (3,1,1) = (%d, %v, %v), want (%d, true, nil)", got, found, err, first)
	}
	got, found, err = f.s.EpisodeCacheIDByCoordinate(f.ctx, 3, 0, 1)
	if err != nil || !found || got != special {
		t.Fatalf("resolve special (3,0,1) = (%d, %v, %v), want (%d, true, nil)", got, found, err, special)
	}
	if got, found, err := f.s.EpisodeCacheIDByCoordinate(f.ctx, 3, 1, 9); err != nil || found || got != 0 {
		t.Fatalf("resolve missing = (%d, %v, %v), want (0, false, nil)", got, found, err)
	}

	// Disabled instance rows do not resolve.
	disabled := disabledInstance(t, f.s, f.ctx, "Removed Sonarr", "sonarr")
	hierarchyEpisode(t, f.s, f.ctx, disabled, 9, 1, 1, "Removed Show", 2019, hierarchyEpisodeOpts{})
	if got, found, err := f.s.EpisodeCacheIDByCoordinate(f.ctx, 9, 1, 1); err != nil || found || got != 0 {
		t.Fatalf("resolve disabled instance = (%d, %v, %v), want unresolved", got, found, err)
	}

	// Two enabled rows with the same coordinate are ambiguous, not guessed.
	secondSonarr := libraryInstance(t, f.s, f.ctx, "Sonarr 2", "sonarr")
	hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 4, 1, 1, "Duplicate Show", 2021, hierarchyEpisodeOpts{})
	hierarchyEpisode(t, f.s, f.ctx, secondSonarr, 4, 1, 1, "Duplicate Show", 2021, hierarchyEpisodeOpts{})
	if got, found, err := f.s.EpisodeCacheIDByCoordinate(f.ctx, 4, 1, 1); err != nil || found || got != 0 {
		t.Fatalf("resolve duplicate coordinate = (%d, %v, %v), want unresolved", got, found, err)
	}
}

func TestLibraryTargetByIDCarriesSeriesAndInstance(t *testing.T) {
	f := newOverrideFixture(t)
	epID := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 3, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})
	target, found, err := f.s.LibraryTargetByID(f.ctx, epID)
	if err != nil || !found {
		t.Fatalf("LibraryTargetByID episode found=%v err=%v", found, err)
	}
	if target.SeriesID != 3 || target.ArrInstanceID != f.sonarrID || !target.InstanceEnabled {
		t.Errorf("episode target = series %d instance %d enabled %v, want 3/%d/true",
			target.SeriesID, target.ArrInstanceID, target.InstanceEnabled, f.sonarrID)
	}

	movieID := hierarchyMovie(t, f.s, f.ctx, f.radarrID, 601, "Movie", "", 2001, "/media/movie.mkv", "eligible")
	movie, found, err := f.s.LibraryTargetByID(f.ctx, movieID)
	if err != nil || !found {
		t.Fatalf("LibraryTargetByID movie found=%v err=%v", found, err)
	}
	if movie.SeriesID != 0 || movie.ArrInstanceID != f.radarrID || !movie.InstanceEnabled {
		t.Errorf("movie target = series %d instance %d enabled %v, want 0/%d/true",
			movie.SeriesID, movie.ArrInstanceID, movie.InstanceEnabled, f.radarrID)
	}
}

func TestImportManualOverrideStaleEvidenceOnNonExactRowMatchesSummarySnapshot(t *testing.T) {
	f := newOverrideFixture(t)
	// A stale matched_by blob on a non-exact row is invisible to the summary
	// (MatchedBy is gated on exact confidence + exact outcome); the CAS must
	// read it the same way or the summary-derived snapshot could never match.
	raw := `{"identity":{"outcome":"not_in_library","title":"Show","year":2020,"matched_by":"tvdb"}}`
	id := seedOverrideQueue(t, f.s, f.ctx, "/watch/stale-evidence.mkv", raw)

	summary, found, err := f.s.ImportCandidateSummaryByID(f.ctx, id)
	if err != nil || !found {
		t.Fatalf("summary found=%v err=%v", found, err)
	}
	if summary.MatchedBy != "" {
		t.Fatalf("summary.MatchedBy = %q, want empty for a stale non-exact blob", summary.MatchedBy)
	}
	expected := snapshotOverride(t, f.s, f.ctx, id)
	if expected.MatchedBy != "" {
		t.Fatalf("expected.MatchedBy = %q, want empty", expected.MatchedBy)
	}
	if err := f.s.ApplyImportManualOverride(f.ctx, id, expected, ImportManualOverride{
		ParseConfidence: parseConfidenceUnmatched,
	}); err != nil {
		t.Fatalf("ApplyImportManualOverride over stale evidence: %v", err)
	}
}

func TestImportManualOverrideClearsEvidenceWheneverNextIsManual(t *testing.T) {
	f := newOverrideFixture(t)
	epID := hierarchyEpisode(t, f.s, f.ctx, f.sonarrID, 7, 1, 2, "Show", 2020, hierarchyEpisodeOpts{})

	t.Run("manual confidence without ClearMatchedBy", func(t *testing.T) {
		raw := `{"identity":{"outcome":"exact","title":"Show","year":2020,"matched_by":"tvdb","season_numbers":[1],"episode_numbers":[2]}}`
		id := seedExactEpisodeQueue(t, f.s, f.ctx, "/watch/manual-no-flag.mkv", epID, raw)
		expected := snapshotOverride(t, f.s, f.ctx, id)
		if expected.MatchedBy != "tvdb" {
			t.Fatalf("expected.MatchedBy = %q, want tvdb", expected.MatchedBy)
		}
		if err := f.s.ApplyImportManualOverride(f.ctx, id, expected, ImportManualOverride{
			MatchedLibraryCacheID: epID,
			ParseConfidence:       parseConfidenceManual,
		}); err != nil {
			t.Fatalf("ApplyImportManualOverride: %v", err)
		}
		stored := readStoredOverride(t, f.s, f.ctx, id)
		if strings.Contains(stored.parsedRaw.String, matchedByJSONKey) {
			t.Errorf("matched_by outlived a manual confidence write: %s", stored.parsedRaw.String)
		}
	})

	t.Run("override pin on stale-evidence row without ClearMatchedBy", func(t *testing.T) {
		raw := `{"identity":{"outcome":"not_in_library","title":"Show","year":2020,"matched_by":"tvdb"}}`
		id := seedOverrideQueue(t, f.s, f.ctx, "/watch/pin-no-flag.mkv", raw)
		expected := snapshotOverride(t, f.s, f.ctx, id)
		if expected.MatchedBy != "" {
			t.Fatalf("expected.MatchedBy = %q, want empty for non-exact stale blob", expected.MatchedBy)
		}
		season := 1
		if err := f.s.ApplyImportManualOverride(f.ctx, id, expected, ImportManualOverride{
			ParseConfidence:      parseConfidenceUnmatched,
			OverrideSeriesID:     7,
			OverrideSeasonNumber: &season,
		}); err != nil {
			t.Fatalf("ApplyImportManualOverride override pin: %v", err)
		}
		stored := readStoredOverride(t, f.s, f.ctx, id)
		if strings.Contains(stored.parsedRaw.String, matchedByJSONKey) {
			t.Errorf("matched_by outlived an override pin write: %s", stored.parsedRaw.String)
		}
		if !stored.seriesID.Valid || stored.seriesID.Int64 != 7 {
			t.Errorf("override pin not written: %+v", stored)
		}
	})
}

// TestImportManualOverrideCASConcurrency pins the BEGIN-IMMEDIATE-equivalent
// write-lock acquisition: a competing writer holding the SQLite write lock
// blocks ApplyImportManualOverride until it commits, after which the CAS
// reports ErrImportCandidateRowChanged when the row changed and applies cleanly
// when it did not, never surfacing a generic SQLITE_BUSY/SQLITE_BUSY_SNAPSHOT.
func TestImportManualOverrideCASConcurrency(t *testing.T) {
	dir := t.TempDir()
	s1, err := Open(dir)
	if err != nil {
		t.Fatalf("Open first handle: %v", err)
	}
	t.Cleanup(func() { _ = s1.Close() })
	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("Open second handle: %v", err)
	}
	t.Cleanup(func() { _ = s2.Close() })
	ctx := context.Background()

	lockSecondWriter := func(t *testing.T) (*sql.Conn, func()) {
		t.Helper()
		conn, err := s2.DB.Conn(ctx)
		if err != nil {
			t.Fatalf("second handle connection: %v", err)
		}
		if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
			_ = conn.Close()
			t.Fatalf("begin immediate on second connection: %v", err)
		}
		committed := false
		release := func() {
			if !committed {
				_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
			}
			_ = conn.Close()
		}
		commit := func() {
			if _, err := conn.ExecContext(ctx, "COMMIT"); err != nil {
				release()
				t.Fatalf("commit on second connection: %v", err)
			}
			committed = true
			_ = conn.Close()
		}
		return conn, commit
	}

	t.Run("competing writer changes row", func(t *testing.T) {
		id := seedOverrideQueue(t, s1, ctx, "/watch/cas-writer.mkv", "")
		expected := snapshotOverride(t, s1, ctx, id)
		next := ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeriesID: 7}

		conn, commit := lockSecondWriter(t)
		defer func() {
			if conn != nil {
				_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
				_ = conn.Close()
			}
		}()
		if _, err := conn.ExecContext(ctx,
			`UPDATE import_queue SET parse_confidence = 'manual' WHERE id = ?`, id); err != nil {
			t.Fatalf("uncommitted competing mutation: %v", err)
		}

		applyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- s1.ApplyImportManualOverride(applyCtx, id, expected, next)
		}()
		select {
		case err := <-done:
			t.Fatalf("ApplyImportManualOverride returned while the write lock was held: %v", err)
		case <-time.After(150 * time.Millisecond):
		}

		conn = nil
		commit()

		var applyErr error
		select {
		case applyErr = <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("ApplyImportManualOverride did not return after the competing writer committed")
		}
		if !errors.Is(applyErr, ErrImportCandidateRowChanged) {
			t.Fatalf("err = %v, want ErrImportCandidateRowChanged", applyErr)
		}
		if msg := applyErr.Error(); strings.Contains(msg, "SQLITE_BUSY_SNAPSHOT") ||
			strings.Contains(msg, "SQLITE_BUSY") {
			t.Errorf("CAS surfaced a busy error instead of the sentinel: %q", msg)
		}
		stored := readStoredOverride(t, s1, ctx, id)
		if stored.confidence.String != "manual" || stored.seriesID.Valid {
			t.Errorf("committed mutation did not survive, or CAS wrote the row: %+v", stored)
		}
	})

	t.Run("competing writer commits unrelated transaction", func(t *testing.T) {
		id := seedOverrideQueue(t, s1, ctx, "/watch/cas-unrelated.mkv", "")
		expected := snapshotOverride(t, s1, ctx, id)
		next := ImportManualOverride{ParseConfidence: parseConfidenceUnmatched, OverrideSeriesID: 7}

		conn, commit := lockSecondWriter(t)
		defer func() {
			if conn != nil {
				_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
				_ = conn.Close()
			}
		}()

		applyCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- s1.ApplyImportManualOverride(applyCtx, id, expected, next)
		}()
		select {
		case err := <-done:
			t.Fatalf("ApplyImportManualOverride returned while the write lock was held: %v", err)
		case <-time.After(150 * time.Millisecond):
		}

		conn = nil
		commit()

		var applyErr error
		select {
		case applyErr = <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("ApplyImportManualOverride did not return after the competing writer committed")
		}
		if applyErr != nil {
			t.Fatalf("ApplyImportManualOverride = %v, want nil", applyErr)
		}
		stored := readStoredOverride(t, s1, ctx, id)
		if stored.confidence.String != parseConfidenceUnmatched ||
			!stored.seriesID.Valid || stored.seriesID.Int64 != 7 {
			t.Errorf("applied override row = %+v", stored)
		}
	})
}
