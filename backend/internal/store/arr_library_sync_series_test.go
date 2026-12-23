package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// scopedRow is the identity and observation timestamps of one cache row.
type scopedRow struct {
	ID         int64
	UpdatedAt  string
	LastSeenAt string
}

func readScopedRow(t *testing.T, s *Store, ctx context.Context, instanceID, externalID int64) (scopedRow, bool) {
	t.Helper()
	var row scopedRow
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, COALESCE(updated_at, ''), COALESCE(last_seen_at, '')
		 FROM arr_library_cache
		 WHERE arr_instance_id = ? AND external_item_id = ?`, instanceID, externalID).
		Scan(&row.ID, &row.UpdatedAt, &row.LastSeenAt)
	if errors.Is(err, sql.ErrNoRows) {
		return scopedRow{}, false
	}
	if err != nil {
		t.Fatalf("read cache row instance %d external %d: %v", instanceID, externalID, err)
	}
	return row, true
}

func scopedTitleCount(t *testing.T, s *Store, ctx context.Context, cacheID int64) int {
	t.Helper()
	var count int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM arr_library_titles WHERE library_cache_id = ?`, cacheID).
		Scan(&count); err != nil {
		t.Fatalf("count titles for cache row %d: %v", cacheID, err)
	}
	return count
}

func ageScopedRows(t *testing.T, s *Store, ctx context.Context) {
	t.Helper()
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE arr_library_cache
		 SET updated_at = '2020-01-01 00:00:00', last_seen_at = '2020-01-01 00:00:00'`); err != nil {
		t.Fatalf("age cache rows: %v", err)
	}
}

// librarySeriesSnapshot renders every cache row and title row so a rejected
// call can prove it wrote nothing at all.
func librarySeriesSnapshot(t *testing.T, s *Store, ctx context.Context) string {
	t.Helper()
	var b strings.Builder
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, arr_instance_id, media_type, external_item_id, COALESCE(series_id, 0),
		        title, COALESCE(episode_title, ''), COALESCE(target_file_path, ''),
		        matches_target_tags, eligibility_status, COALESCE(updated_at, ''),
		        COALESCE(last_seen_at, '')
		 FROM arr_library_cache ORDER BY id`)
	if err != nil {
		t.Fatalf("snapshot cache rows: %v", err)
	}
	for rows.Next() {
		var (
			id, instanceID, externalID, seriesID int64
			mediaType, title, episodeTitle       string
			targetPath, eligibility              string
			updatedAt, lastSeenAt                string
			matches                              bool
		)
		if err := rows.Scan(&id, &instanceID, &mediaType, &externalID, &seriesID,
			&title, &episodeTitle, &targetPath, &matches, &eligibility,
			&updatedAt, &lastSeenAt); err != nil {
			t.Fatalf("snapshot scan cache row: %v", err)
		}
		fmt.Fprintf(&b, "cache|%d|%d|%s|%d|%d|%s|%s|%s|%v|%s|%s|%s\n",
			id, instanceID, mediaType, externalID, seriesID, title, episodeTitle,
			targetPath, matches, eligibility, updatedAt, lastSeenAt)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("snapshot iterate cache rows: %v", err)
	}
	_ = rows.Close()

	titles, err := s.DB.QueryContext(ctx,
		`SELECT library_cache_id, language, title, normalised_title, source
		 FROM arr_library_titles ORDER BY library_cache_id, id`)
	if err != nil {
		t.Fatalf("snapshot title rows: %v", err)
	}
	for titles.Next() {
		var (
			cacheID                    int64
			language, title, norm, src string
		)
		if err := titles.Scan(&cacheID, &language, &title, &norm, &src); err != nil {
			t.Fatalf("snapshot scan title row: %v", err)
		}
		fmt.Fprintf(&b, "title|%d|%s|%s|%s|%s\n", cacheID, language, title, norm, src)
	}
	if err := titles.Err(); err != nil {
		t.Fatalf("snapshot iterate title rows: %v", err)
	}
	_ = titles.Close()
	return b.String()
}

// TestSyncLibrarySeriesScopedDiffPreservesRowIdentity pins the scoped diff:
// only changed series are inspected, unchanged rows keep their id/updated_at,
// changed rows update in place with title variants, vanished rows of a changed
// series are deleted, and every row outside scope (other series, movies, other
// instances) keeps its timestamps untouched.
func TestSyncLibrarySeriesScopedDiffPreservesRowIdentity(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()

	instanceA := syncFixture(t, s, ctx)
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4)
		 VALUES ('tv', 'sonarr', 'http://sonarr.invalid', x'00', '0000')`)
	if err != nil {
		t.Fatalf("insert second instance: %v", err)
	}
	instanceB, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("second instance id: %v", err)
	}

	if _, err := s.SyncLibraryCache(ctx, instanceA, []LibraryCacheItem{
		movieItem(1, "Shrek"),
		episodeItem(10, 3, 1, 1), // unchanged
		episodeItem(11, 3, 1, 2), // changed
		episodeItem(12, 3, 1, 3), // vanished from this snapshot
		episodeItem(20, 4, 1, 1), // another series
	}); err != nil {
		t.Fatalf("seed instance A: %v", err)
	}
	if _, err := s.SyncLibraryCache(ctx, instanceB, []LibraryCacheItem{
		episodeItem(30, 3, 1, 1), // same series id on another instance
	}); err != nil {
		t.Fatalf("seed instance B: %v", err)
	}
	ageScopedRows(t, s, ctx)

	unchanged, ok := readScopedRow(t, s, ctx, instanceA, 10)
	if !ok {
		t.Fatal("seeded row 10 missing")
	}
	changedBefore, ok := readScopedRow(t, s, ctx, instanceA, 11)
	if !ok {
		t.Fatal("seeded row 11 missing")
	}
	vanishedBefore, ok := readScopedRow(t, s, ctx, instanceA, 12)
	if !ok {
		t.Fatal("seeded row 12 missing")
	}
	outsideSeries, _ := readScopedRow(t, s, ctx, instanceA, 20)
	outsideMovie, _ := readScopedRow(t, s, ctx, instanceA, 1)
	outsideInstance, _ := readScopedRow(t, s, ctx, instanceB, 30)
	if titleCount := scopedTitleCount(t, s, ctx, vanishedBefore.ID); titleCount == 0 {
		t.Fatal("seeded vanished row has no titles")
	}
	outsideSeriesTitles := scopedTitleCount(t, s, ctx, outsideSeries.ID)
	outsideMovieTitles := scopedTitleCount(t, s, ctx, outsideMovie.ID)

	unchangedItem := episodeItem(10, 3, 1, 1)
	changedItem := episodeItem(11, 3, 1, 2)
	changedItem.EpisodeTitle = "Pilot Updated"
	changedItem.TargetFilePath = "/media/tv/Show/S01E02.new.mkv"
	changedItem.MatchesTargetTags = true
	changedItem.EligibilityStatus = "eligible"
	changedItem.Titles = []LibraryTitle{{
		Language: "pl",
		Title:    "Pilot PL",
		Source:   LibraryTitleSonarrTranslation,
	}}
	addedItem := episodeItem(13, 3, 1, 4)
	items := []LibraryCacheItem{unchangedItem, changedItem, addedItem}

	stats, err := s.SyncLibrarySeries(ctx, instanceA, []int64{3}, nil, items)
	if err != nil {
		t.Fatalf("SyncLibrarySeries: %v", err)
	}
	if stats.Inserted != 1 || stats.Updated != 1 || stats.Unchanged != 1 || stats.Deleted != 1 {
		t.Fatalf("scoped stats = %+v, want 1 inserted / 1 updated / 1 unchanged / 1 deleted", stats)
	}

	// Unchanged matched row keeps its id and updated_at, moves last_seen_at.
	unchangedAfter, ok := readScopedRow(t, s, ctx, instanceA, 10)
	if !ok {
		t.Fatal("unchanged row 10 vanished")
	}
	if unchangedAfter.ID != unchanged.ID {
		t.Errorf("unchanged row id = %d, want %d", unchangedAfter.ID, unchanged.ID)
	}
	if unchangedAfter.UpdatedAt != "2020-01-01 00:00:00" {
		t.Errorf("unchanged row updated_at = %q, want aged sentinel", unchangedAfter.UpdatedAt)
	}
	if unchangedAfter.LastSeenAt == "2020-01-01 00:00:00" {
		t.Error("unchanged row last_seen_at was not stamped by the scoped pass")
	}

	// Changed row updates in place (same id), stamps updated_at, rewrites titles.
	changedAfter, ok := readScopedRow(t, s, ctx, instanceA, 11)
	if !ok {
		t.Fatal("changed row 11 vanished")
	}
	if changedAfter.ID != changedBefore.ID {
		t.Errorf("changed row id = %d, want %d", changedAfter.ID, changedBefore.ID)
	}
	if changedAfter.UpdatedAt == "2020-01-01 00:00:00" {
		t.Error("changed row updated_at did not move")
	}
	var episodeTitle, target, eligibility string
	var matches bool
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(episode_title, ''), COALESCE(target_file_path, ''),
		        matches_target_tags, eligibility_status
		 FROM arr_library_cache WHERE id = ?`, changedBefore.ID).
		Scan(&episodeTitle, &target, &matches, &eligibility); err != nil {
		t.Fatalf("read changed row fields: %v", err)
	}
	if episodeTitle != "Pilot Updated" || target != "/media/tv/Show/S01E02.new.mkv" ||
		!matches || eligibility != "eligible" {
		t.Errorf("changed fields = %q/%q/%v/%q", episodeTitle, target, matches, eligibility)
	}
	var translationCount int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM arr_library_titles
		 WHERE library_cache_id = ? AND source = ? AND language = 'pl' AND title = 'Pilot PL'`,
		changedBefore.ID, LibraryTitleSonarrTranslation).Scan(&translationCount); err != nil {
		t.Fatalf("read changed row titles: %v", err)
	}
	if translationCount != 1 {
		t.Errorf("changed row translation count = %d, want 1", translationCount)
	}

	// Vanished row in the changed series is deleted with its titles.
	if _, ok := readScopedRow(t, s, ctx, instanceA, 12); ok {
		t.Error("vanished row 12 survived the scoped pass")
	}
	if count := scopedTitleCount(t, s, ctx, vanishedBefore.ID); count != 0 {
		t.Errorf("vanished row title rows = %d, want 0", count)
	}

	// Added row lands scoped to the changed series.
	addedAfter, ok := readScopedRow(t, s, ctx, instanceA, 13)
	if !ok {
		t.Fatal("added row 13 missing")
	}
	var addedSeries int64
	if err := s.DB.QueryRowContext(ctx,
		`SELECT COALESCE(series_id, 0) FROM arr_library_cache WHERE id = ?`, addedAfter.ID).
		Scan(&addedSeries); err != nil {
		t.Fatalf("read added row series: %v", err)
	}
	if addedSeries != 3 {
		t.Errorf("added row series_id = %d, want 3", addedSeries)
	}
	if count := scopedTitleCount(t, s, ctx, addedAfter.ID); count == 0 {
		t.Error("added row has no title rows")
	}

	// Everything outside the scoped series keeps identity and timestamps.
	for name, tc := range map[string]struct {
		instanceID int64
		externalID int64
		before     scopedRow
	}{
		"other series":   {instanceA, 20, outsideSeries},
		"movie":          {instanceA, 1, outsideMovie},
		"other instance": {instanceB, 30, outsideInstance},
	} {
		after, ok := readScopedRow(t, s, ctx, tc.instanceID, tc.externalID)
		if !ok {
			t.Fatalf("%s row vanished", name)
		}
		if after != tc.before {
			t.Errorf("%s row = %+v, want untouched %+v", name, after, tc.before)
		}
	}
	if got := scopedTitleCount(t, s, ctx, outsideSeries.ID); got != outsideSeriesTitles {
		t.Errorf("other series title rows = %d, want %d", got, outsideSeriesTitles)
	}
	if got := scopedTitleCount(t, s, ctx, outsideMovie.ID); got != outsideMovieTitles {
		t.Errorf("movie title rows = %d, want %d", got, outsideMovieTitles)
	}

	// Repeating the same scoped snapshot is a pure unchanged pass and keeps
	// the changed row's id and updated_at from the first scoped write.
	changedUpdatedAt := changedAfter.UpdatedAt
	stats, err = s.SyncLibrarySeries(ctx, instanceA, []int64{3}, nil, items)
	if err != nil {
		t.Fatalf("SyncLibrarySeries (repeat): %v", err)
	}
	if stats.Inserted != 0 || stats.Updated != 0 || stats.Unchanged != 3 || stats.Deleted != 0 {
		t.Fatalf("repeat stats = %+v, want 3 unchanged", stats)
	}
	changedRepeat, ok := readScopedRow(t, s, ctx, instanceA, 11)
	if !ok || changedRepeat.ID != changedBefore.ID || changedRepeat.UpdatedAt != changedUpdatedAt {
		t.Errorf("repeat changed row = %+v, want id %d updated_at %q",
			changedRepeat, changedBefore.ID, changedUpdatedAt)
	}
}

// TestSyncLibrarySeriesDeletesAndClearsScopedSeries pins series removal and
// clearing: a changed series with zero items loses all its rows, a deleted
// series loses its rows, absent ids count zero, and unrelated rows survive.
func TestSyncLibrarySeriesDeletesAndClearsScopedSeries(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()

	instanceA := syncFixture(t, s, ctx)
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4)
		 VALUES ('tv', 'sonarr', 'http://sonarr.invalid', x'00', '0000')`)
	if err != nil {
		t.Fatalf("insert second instance: %v", err)
	}
	instanceB, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("second instance id: %v", err)
	}

	if _, err := s.SyncLibraryCache(ctx, instanceA, []LibraryCacheItem{
		movieItem(1, "Shrek"),
		episodeItem(10, 3, 1, 1),
		episodeItem(11, 3, 1, 2),
		episodeItem(20, 5, 1, 1),
		episodeItem(30, 6, 1, 1),
	}); err != nil {
		t.Fatalf("seed instance A: %v", err)
	}
	if _, err := s.SyncLibraryCache(ctx, instanceB, []LibraryCacheItem{
		episodeItem(25, 5, 1, 1),
	}); err != nil {
		t.Fatalf("seed instance B: %v", err)
	}
	ageScopedRows(t, s, ctx)

	row10, _ := readScopedRow(t, s, ctx, instanceA, 10)
	row11, _ := readScopedRow(t, s, ctx, instanceA, 11)
	row20, _ := readScopedRow(t, s, ctx, instanceA, 20)
	row30, _ := readScopedRow(t, s, ctx, instanceA, 30)
	movie, _ := readScopedRow(t, s, ctx, instanceA, 1)
	otherInstance, _ := readScopedRow(t, s, ctx, instanceB, 25)

	stats, err := s.SyncLibrarySeries(ctx, instanceA, []int64{3}, []int64{5, 99}, nil)
	if err != nil {
		t.Fatalf("SyncLibrarySeries (clear + delete): %v", err)
	}
	if stats.Inserted != 0 || stats.Updated != 0 || stats.Unchanged != 0 || stats.Deleted != 3 {
		t.Fatalf("clear+delete stats = %+v, want 3 deleted", stats)
	}
	for _, id := range []int64{10, 11, 20} {
		if _, ok := readScopedRow(t, s, ctx, instanceA, id); ok {
			t.Errorf("row %d survived clear/delete", id)
		}
	}
	for _, tc := range []struct {
		name string
		id   int64
		want scopedRow
	}{
		{"series 6", 30, row30},
		{"movie", 1, movie},
	} {
		got, ok := readScopedRow(t, s, ctx, instanceA, tc.id)
		if !ok || got != tc.want {
			t.Errorf("%s row = %+v ok=%v, want untouched %+v", tc.name, got, ok, tc.want)
		}
	}
	if got, ok := readScopedRow(t, s, ctx, instanceB, 25); !ok || got != otherInstance {
		t.Errorf("other instance row = %+v ok=%v, want untouched %+v", got, ok, otherInstance)
	}
	for _, id := range []int64{row10.ID, row11.ID, row20.ID} {
		if count := scopedTitleCount(t, s, ctx, id); count != 0 {
			t.Errorf("deleted cache row %d still has %d title rows", id, count)
		}
	}
	for _, id := range []int64{row30.ID, movie.ID, otherInstance.ID} {
		if count := scopedTitleCount(t, s, ctx, id); count == 0 {
			t.Errorf("untouched cache row %d lost its title rows", id)
		}
	}

	// Deleting an id absent from the cache is harmless and counts zero.
	before := librarySeriesSnapshot(t, s, ctx)
	stats, err = s.SyncLibrarySeries(ctx, instanceA, nil, []int64{77}, nil)
	if err != nil {
		t.Fatalf("SyncLibrarySeries (delete absent): %v", err)
	}
	if stats != (LibrarySyncStats{}) {
		t.Errorf("delete-absent stats = %+v, want zero", stats)
	}
	if after := librarySeriesSnapshot(t, s, ctx); after != before {
		t.Error("delete-absent pass changed the database")
	}

	// Clearing a changed series that now has no rows is also a no-op.
	stats, err = s.SyncLibrarySeries(ctx, instanceA, []int64{3}, nil, nil)
	if err != nil {
		t.Fatalf("SyncLibrarySeries (clear empty): %v", err)
	}
	if stats != (LibrarySyncStats{}) {
		t.Errorf("clear-empty stats = %+v, want zero", stats)
	}
	if after := librarySeriesSnapshot(t, s, ctx); after != before {
		t.Error("clear-empty pass changed the database")
	}
}

// TestSyncLibrarySeriesEmptyScopeNoSQLWrites pins that an empty scope returns
// zero stats without touching even observation timestamps.
func TestSyncLibrarySeriesEmptyScopeNoSQLWrites(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	instanceID := syncFixture(t, s, ctx)

	if _, err := s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{
		movieItem(1, "Shrek"),
		episodeItem(10, 3, 1, 1),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	ageScopedRows(t, s, ctx)
	before := librarySeriesSnapshot(t, s, ctx)

	stats, err := s.SyncLibrarySeries(ctx, instanceID, nil, nil, nil)
	if err != nil {
		t.Fatalf("SyncLibrarySeries (empty scope): %v", err)
	}
	if stats != (LibrarySyncStats{}) {
		t.Errorf("empty-scope stats = %+v, want zero", stats)
	}
	if after := librarySeriesSnapshot(t, s, ctx); after != before {
		t.Error("empty scoped pass wrote to the database")
	}
}

// TestSyncLibrarySeriesRejectsInvalidInputAtomically pins validation: every
// malformed scope or item fails before any write and leaves rows and titles
// exactly as they were.
func TestSyncLibrarySeriesRejectsInvalidInputAtomically(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	ctx := context.Background()
	instanceID := syncFixture(t, s, ctx)

	if _, err := s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{
		movieItem(1, "Shrek"),
		episodeItem(10, 3, 1, 1),
		episodeItem(11, 3, 1, 2),
		episodeItem(20, 4, 1, 1),
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	ageScopedRows(t, s, ctx)
	before := librarySeriesSnapshot(t, s, ctx)

	badMedia := episodeItem(10, 3, 1, 1)
	badMedia.MediaType = "series"
	foreignSeries := episodeItem(20, 4, 1, 1)
	zeroSeries := episodeItem(10, 3, 1, 1)
	zeroSeries.SeriesID = 0
	missingTitle := episodeItem(10, 3, 1, 1)
	missingTitle.Title = "   "
	nilSeriesMonitored := episodeItem(10, 3, 1, 1)
	nilSeriesMonitored.SeriesMonitored = nil
	badEligibility := episodeItem(10, 3, 1, 1)
	badEligibility.EligibilityStatus = "not-a-verdict"
	tagMismatch := episodeItem(10, 3, 1, 1)
	tagMismatch.ArrTagIDs = []int64{1}
	tagMismatch.ArrTagLabels = nil

	cases := []struct {
		name        string
		sync        func() (LibrarySyncStats, error)
		invalidItem bool
	}{
		{
			name: "zero instance",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, 0, []int64{3}, nil, nil)
			},
		},
		{
			name: "negative instance",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, -1, nil, nil, nil)
			},
		},
		{
			name: "zero changed series id",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3, 0}, nil, nil)
			},
		},
		{
			name: "negative changed series id",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{-3}, nil, nil)
			},
		},
		{
			name: "zero delete series id",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, nil, []int64{0}, nil)
			},
		},
		{
			name: "negative delete series id",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, nil, []int64{-1}, nil)
			},
		},
		{
			name: "overlap changed and delete",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, []int64{3}, nil)
			},
		},
		{
			name: "overlap multi-series",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3, 4}, []int64{4}, nil)
			},
		},
		{
			name: "movie item in scoped snapshot",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{movieItem(1, "Shrek")})
			},
			invalidItem: true,
		},
		{
			name: "invalid media type",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{badMedia})
			},
			invalidItem: true,
		},
		{
			name: "item outside changed series",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{foreignSeries})
			},
			invalidItem: true,
		},
		{
			name: "item with zero series id",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{zeroSeries})
			},
			invalidItem: true,
		},
		{
			name: "item with empty changed set",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, nil, nil,
					[]LibraryCacheItem{episodeItem(10, 3, 1, 1)})
			},
			invalidItem: true,
		},
		{
			name: "item missing title",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{missingTitle})
			},
			invalidItem: true,
		},
		{
			name: "episode with nil series monitored",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{nilSeriesMonitored})
			},
			invalidItem: true,
		},
		{
			name: "invalid eligibility",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{badEligibility})
			},
			invalidItem: true,
		},
		{
			name: "tag snapshot length mismatch",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{tagMismatch})
			},
			invalidItem: true,
		},
		{
			name: "duplicate item key",
			sync: func() (LibrarySyncStats, error) {
				return s.SyncLibrarySeries(ctx, instanceID, []int64{3}, nil,
					[]LibraryCacheItem{episodeItem(10, 3, 1, 1), episodeItem(10, 3, 1, 1)})
			},
			invalidItem: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := tc.sync()
			if err == nil {
				t.Fatal("invalid input was accepted")
			}
			if tc.invalidItem && !errors.Is(err, ErrInvalidLibraryItem) {
				t.Fatalf("error = %v, want ErrInvalidLibraryItem", err)
			}
			if after := librarySeriesSnapshot(t, s, ctx); after != before {
				t.Errorf("rejected call mutated the database\nbefore:\n%s\nafter:\n%s", before, after)
			}
		})
	}
}
