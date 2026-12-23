package arrsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/logs"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

const testSonarrBaseURL = "http://sonarr.test"

// historyCall records one History invocation so a test can assert both the
// bounded paging strategy and that full/incremental chose the right call.
type historyCall struct {
	page     int
	pageSize int
}

// incrementalSonarr is a controllable SonarrSource for incremental sync tests:
// every endpoint can be changed between passes and every call is counted.
type incrementalSonarr struct {
	mu sync.Mutex

	tags     []arr.Tag
	roots    []arr.RootFolder
	series   []arr.Series
	episodes map[int][]arr.Episode
	history  []arr.HistoryRecord

	tagsErr     error
	rootsErr    error
	seriesErr   error
	historyErr  error
	episodesErr map[int]error

	tagCalls     int
	rootCalls    int
	seriesCalls  int
	historyCalls int
	episodeCalls int
	historyLog   []historyCall
	episodeLog   []int
}

type sonarrCounts struct {
	tags          int
	roots         int
	series        int
	history       int
	episodes      int
	historyCalls  []historyCall
	episodeSeries []int
}

func (f *incrementalSonarr) Tags(context.Context) ([]arr.Tag, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tagCalls++
	if f.tagsErr != nil {
		return nil, f.tagsErr
	}
	return append([]arr.Tag(nil), f.tags...), nil
}

func (f *incrementalSonarr) RootFolders(context.Context) ([]arr.RootFolder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rootCalls++
	if f.rootsErr != nil {
		return nil, f.rootsErr
	}
	return append([]arr.RootFolder(nil), f.roots...), nil
}

func (f *incrementalSonarr) Series(context.Context) ([]arr.Series, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seriesCalls++
	if f.seriesErr != nil {
		return nil, f.seriesErr
	}
	return append([]arr.Series(nil), f.series...), nil
}

func (f *incrementalSonarr) Episodes(_ context.Context, seriesID int) ([]arr.Episode, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.episodeCalls++
	f.episodeLog = append(f.episodeLog, seriesID)
	if err := f.episodesErr[seriesID]; err != nil {
		return nil, err
	}
	return append([]arr.Episode(nil), f.episodes[seriesID]...), nil
}

func (f *incrementalSonarr) History(_ context.Context, page, pageSize int) (arr.HistoryPage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.historyCalls++
	f.historyLog = append(f.historyLog, historyCall{page: page, pageSize: pageSize})
	if f.historyErr != nil {
		return arr.HistoryPage{Records: []arr.HistoryRecord{}}, f.historyErr
	}
	records := append([]arr.HistoryRecord(nil), f.history...)
	sort.Slice(records, func(i, j int) bool { return records[i].ID > records[j].ID })
	total := len(records)
	start := (page - 1) * pageSize
	if start < 0 {
		start = 0
	}
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	out := arr.HistoryPage{
		Page:         page,
		PageSize:     pageSize,
		TotalRecords: total,
		Records:      []arr.HistoryRecord{},
	}
	if start < end {
		out.Records = append(out.Records, records[start:end]...)
	}
	return out, nil
}

func (f *incrementalSonarr) setTags(tags []arr.Tag) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tags = append([]arr.Tag(nil), tags...)
}

func (f *incrementalSonarr) setRoots(roots []arr.RootFolder) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.roots = append([]arr.RootFolder(nil), roots...)
}

func (f *incrementalSonarr) setSeries(series []arr.Series) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.series = append([]arr.Series(nil), series...)
}

func (f *incrementalSonarr) setEpisodes(seriesID int, episodes []arr.Episode) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.episodes == nil {
		f.episodes = map[int][]arr.Episode{}
	}
	f.episodes[seriesID] = append([]arr.Episode(nil), episodes...)
}

func (f *incrementalSonarr) setHistory(records []arr.HistoryRecord) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.history = append([]arr.HistoryRecord(nil), records...)
}

func (f *incrementalSonarr) setHistoryErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.historyErr = err
}

func (f *incrementalSonarr) setEpisodesErr(seriesID int, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.episodesErr == nil {
		f.episodesErr = map[int]error{}
	}
	if err == nil {
		delete(f.episodesErr, seriesID)
		return
	}
	f.episodesErr[seriesID] = err
}

func (f *incrementalSonarr) counts() sonarrCounts {
	f.mu.Lock()
	defer f.mu.Unlock()
	return sonarrCounts{
		tags:          f.tagCalls,
		roots:         f.rootCalls,
		series:        f.seriesCalls,
		history:       f.historyCalls,
		episodes:      f.episodeCalls,
		historyCalls:  append([]historyCall(nil), f.historyLog...),
		episodeSeries: append([]int(nil), f.episodeLog...),
	}
}

func (f *incrementalSonarr) resetCounts() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tagCalls = 0
	f.rootCalls = 0
	f.seriesCalls = 0
	f.historyCalls = 0
	f.episodeCalls = 0
	f.historyLog = nil
	f.episodeLog = nil
}

func testSeries(id int, title string) arr.Series {
	return arr.Series{
		ID:               id,
		Title:            title,
		TitleSlug:        fmt.Sprintf("%s-%d", strings.ToLower(title), id),
		Year:             2020,
		TvdbID:           1000 + id,
		Path:             fmt.Sprintf("/media/tv/%s", title),
		OriginalLanguage: arr.Language{ID: 1, Name: "English"},
	}
}

func testEpisode(id, seriesID int, path string) arr.Episode {
	ep := arr.Episode{
		ID:            id,
		SeriesID:      seriesID,
		SeasonNumber:  1,
		EpisodeNumber: 1,
		Title:         fmt.Sprintf("Episode %d", id),
		Monitored:     true,
	}
	if path != "" {
		ep.HasFile = true
		ep.EpisodeFile = &arr.MediaFile{Path: path}
	}
	return ep
}

func seedTwoSonarrSeries(src *incrementalSonarr) {
	src.setSeries([]arr.Series{testSeries(3, "Alpha"), testSeries(4, "Beta")})
	src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.mkv")})
	src.setEpisodes(4, []arr.Episode{testEpisode(41, 4, "/media/tv/Beta/S01E01.mkv")})
}

func newSonarrIncrementalRig(t *testing.T, clock *fakeClock) (*rig, *Poller, *incrementalSonarr) {
	t.Helper()
	r := newRig(t)
	r.configure(settings.ArrConnection{Kind: "sonarr", BaseURL: testSonarrBaseURL, Enabled: true})
	r.key("sonarr", "key-sonarr")
	src := &incrementalSonarr{
		roots:    []arr.RootFolder{{ID: 1, Path: "/media/tv"}},
		episodes: map[int][]arr.Episode{},
	}
	p := newSonarrPollerOver(t, r, src, clock)
	return r, p, src
}

func newSonarrPollerOver(t *testing.T, r *rig, src *incrementalSonarr, clock *fakeClock) *Poller {
	t.Helper()
	p, err := New(Deps{
		Store:     r.store,
		Settings:  r.settings,
		Secrets:   r.secrets,
		Interval:  time.Minute,
		Timeout:   testHTTPTimeout,
		Logf:      t.Logf,
		NewSonarr: func(string, string) (SonarrSource, error) { return src, nil },
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if clock != nil {
		p.now = clock.Now
	}
	return p
}

func runSonarrScheduled(t *testing.T, p *Poller) {
	t.Helper()
	if !p.syncPass(context.Background(), string(arr.KindSonarr)) {
		t.Fatal("scheduled Sonarr pass did not run")
	}
}

func sonarrInstanceID(t *testing.T, r *rig) int64 {
	t.Helper()
	row, ok, err := r.store.ArrInstanceByKind(context.Background(), "sonarr")
	if err != nil {
		t.Fatalf("ArrInstanceByKind: %v", err)
	}
	if !ok {
		t.Fatal("no sonarr instance row")
	}
	return row.ID
}

func sonarrState(t *testing.T, r *rig) (store.ArrSyncState, bool) {
	t.Helper()
	state, ok, err := r.store.ArrSyncState(context.Background(), sonarrInstanceID(t, r))
	if err != nil {
		t.Fatalf("ArrSyncState: %v", err)
	}
	return state, ok
}

func sonarrSeriesStates(t *testing.T, r *rig) map[int64]string {
	t.Helper()
	states, err := r.store.ArrSeriesStates(context.Background(), sonarrInstanceID(t, r))
	if err != nil {
		t.Fatalf("ArrSeriesStates: %v", err)
	}
	return states
}

var testCacheSentinel = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

func stampEpisodeCacheRows(t *testing.T, r *rig, at time.Time) {
	t.Helper()
	if _, err := r.store.DB.Exec(
		`UPDATE arr_library_cache SET last_seen_at = ?, updated_at = ?
		  WHERE media_type = 'episode'`, at, at); err != nil {
		t.Fatalf("stamp episode cache rows: %v", err)
	}
}

type episodeStamp struct {
	id       int64
	lastSeen time.Time
	updated  time.Time
}

func episodeCacheStamp(t *testing.T, r *rig, externalID int64) episodeStamp {
	t.Helper()
	var s episodeStamp
	if err := r.store.DB.QueryRow(
		`SELECT id, last_seen_at, updated_at FROM arr_library_cache
		  WHERE media_type = 'episode' AND external_item_id = ?`, externalID).
		Scan(&s.id, &s.lastSeen, &s.updated); err != nil {
		t.Fatalf("read episode %d timestamps: %v", externalID, err)
	}
	return s
}

func requireEpisodeCacheUntouched(t *testing.T, r *rig, externalID int64, before episodeStamp, wantTarget string) {
	t.Helper()
	rows := readCache(t, r.store)
	key := fmt.Sprintf("episode|%d", externalID)
	row, ok := rows[key]
	if !ok {
		t.Fatalf("%s vanished", key)
	}
	if row.TargetFilePath != wantTarget {
		t.Errorf("%s target = %q, want %q", key, row.TargetFilePath, wantTarget)
	}
	after := episodeCacheStamp(t, r, externalID)
	if after != before {
		t.Errorf("%s cache row changed: id/timestamps %+v, want %+v", key, after, before)
	}
}

func sortedInts(in []int) []int {
	out := append([]int(nil), in...)
	sort.Ints(out)
	return out
}

type sonarrHealth struct {
	ok        sql.NullInt64
	cause     sql.NullString
	lastSync  sql.NullString
	attemptAt sql.NullString
}

func readSonarrHealth(t *testing.T, r *rig) sonarrHealth {
	t.Helper()
	var h sonarrHealth
	if err := r.store.DB.QueryRow(
		`SELECT last_sync_ok, last_sync_error, last_sync_at, last_attempt_at
		   FROM arr_instances WHERE type = 'sonarr'`).
		Scan(&h.ok, &h.cause, &h.lastSync, &h.attemptAt); err != nil {
		t.Fatalf("read sonarr health: %v", err)
	}
	return h
}

// TestSonarrFirstPassFullPersistsState pins the fresh install path: with no
// persisted state the scheduled pass is full, stores base URL/cursor/digest and
// per-series fingerprints, and captures the newest history id once.
func TestSonarrFirstPassFullPersistsState(t *testing.T) {
	r, p, src := newSonarrIncrementalRig(t, nil)
	roots := []arr.RootFolder{{ID: 1, Path: "/media/tv"}}
	tags := []arr.Tag{{ID: 1, Label: "dub"}}
	src.setRoots(roots)
	src.setTags(tags)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{
		{ID: 10, SeriesID: 3},
		{ID: 7, SeriesID: 4},
		{ID: 5, SeriesID: 3},
	})

	runSonarrScheduled(t, p)

	counts := src.counts()
	if counts.tags != 1 || counts.roots != 1 || counts.series != 1 {
		t.Fatalf("metadata/series calls = tags %d roots %d series %d, want 1/1/1",
			counts.tags, counts.roots, counts.series)
	}
	if counts.episodes != 2 || !reflect.DeepEqual(sortedInts(counts.episodeSeries), []int{3, 4}) {
		t.Fatalf("episode calls = %d %v, want both series", counts.episodes, counts.episodeSeries)
	}
	if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: 1}) {
		t.Fatalf("history calls = %+v, want one head capture (1,1)", counts.historyCalls)
	}

	state, ok := sonarrState(t, r)
	if !ok {
		t.Fatal("first pass persisted no arr_sync_state")
	}
	if state.BaseURL != testSonarrBaseURL {
		t.Errorf("state base_url = %q, want %q", state.BaseURL, testSonarrBaseURL)
	}
	if state.SonarrHistoryID != 10 {
		t.Errorf("state history id = %d, want head 10", state.SonarrHistoryID)
	}
	if state.LastFullSyncAt.IsZero() {
		t.Error("state last_full_sync_at is zero")
	}
	if want := sonarrMetadataDigest(map[int]string{1: "dub"}, roots); state.MetadataDigest != want {
		t.Errorf("state digest = %q, want %q", state.MetadataDigest, want)
	}

	states := sonarrSeriesStates(t, r)
	if len(states) != 2 {
		t.Fatalf("series state rows = %d, want 2", len(states))
	}
	for _, show := range []arr.Series{testSeries(3, "Alpha"), testSeries(4, "Beta")} {
		if got, want := states[int64(show.ID)], sonarrSeriesFingerprint(show); got != want {
			t.Errorf("series %d fingerprint = %q, want %q", show.ID, got, want)
		}
	}
	rows := readCache(t, r.store)
	for _, key := range []string{"episode|31", "episode|41"} {
		if _, ok := rows[key]; !ok {
			t.Errorf("cache row %s missing after full pass", key)
		}
	}
}

// TestSonarrSteadyStateIncrementalMinimal pins the issue's headline: an
// unchanged scheduled pass is exactly four GETs (tags, root folders, series,
// one history page), zero episode GETs, and no cache or series-state writes,
// while health is still touched.
func TestSonarrSteadyStateIncrementalMinimal(t *testing.T) {
	r, p, src := newSonarrIncrementalRig(t, nil)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
	runSonarrScheduled(t, p)

	beforeState, ok := sonarrState(t, r)
	if !ok {
		t.Fatal("first pass persisted no state")
	}
	beforeSeries := sonarrSeriesStates(t, r)
	stampEpisodeCacheRows(t, r, testCacheSentinel)
	before31 := episodeCacheStamp(t, r, 31)
	before41 := episodeCacheStamp(t, r, 41)

	if _, err := r.store.DB.Exec(
		`UPDATE arr_instances SET last_sync_at = '2000-01-01 00:00:00',
		        last_sync_ok = 0, last_sync_error = 'stale' WHERE type = 'sonarr'`); err != nil {
		t.Fatalf("mark health stale: %v", err)
	}

	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if counts.tags != 1 || counts.roots != 1 || counts.series != 1 || counts.history != 1 || counts.episodes != 0 {
		t.Fatalf("steady-state GETs = tags %d roots %d series %d history %d episodes %d, want 1/1/1/1/0",
			counts.tags, counts.roots, counts.series, counts.history, counts.episodes)
	}
	if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: sonarrHistoryPageSize}) {
		t.Fatalf("history calls = %+v, want one page of %d", counts.historyCalls, sonarrHistoryPageSize)
	}

	afterState, _ := sonarrState(t, r)
	if afterState != beforeState {
		t.Errorf("state changed on a no-op pass: %+v -> %+v", beforeState, afterState)
	}
	if afterSeries := sonarrSeriesStates(t, r); !reflect.DeepEqual(afterSeries, beforeSeries) {
		t.Errorf("series states changed on a no-op pass: %+v -> %+v", beforeSeries, afterSeries)
	}
	requireEpisodeCacheUntouched(t, r, 31, before31, "/media/tv/Alpha/S01E01.mkv")
	requireEpisodeCacheUntouched(t, r, 41, before41, "/media/tv/Beta/S01E01.mkv")

	health := readSonarrHealth(t, r)
	if !health.ok.Valid || health.ok.Int64 != 1 || health.cause.Valid {
		t.Errorf("health after steady pass = ok %v cause %v, want green", health.ok, health.cause)
	}
	if !health.lastSync.Valid || health.lastSync.String == "2000-01-01 00:00:00" {
		t.Errorf("last_sync_at = %v, want touched by the pass", health.lastSync)
	}
}

// TestSonarrHistoryChangeRefreshesOnlyAffectedSeries pins that a history event
// (import/rename/delete) refreshes only that series, leaving other series'
// cached rows and timestamps untouched, and advances the cursor.
func TestSonarrHistoryChangeRefreshesOnlyAffectedSeries(t *testing.T) {
	for _, eventType := range []string{"episodeFileImported", "episodeFileRenamed", "episodeFileDeleted"} {
		t.Run(eventType, func(t *testing.T) {
			r, p, src := newSonarrIncrementalRig(t, nil)
			seedTwoSonarrSeries(src)
			src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
			runSonarrScheduled(t, p)

			beforeState, _ := sonarrState(t, r)
			stampEpisodeCacheRows(t, r, testCacheSentinel)
			before41 := episodeCacheStamp(t, r, 41)

			newPath := "/media/tv/Alpha/S01E01.renamed.mkv"
			wantTarget := newPath
			if eventType == "episodeFileDeleted" {
				newPath = ""
				wantTarget = ""
			}
			src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, newPath)})
			src.setHistory([]arr.HistoryRecord{
				{ID: 11, EventType: eventType, SeriesID: 3},
				{ID: 10, EventType: "episodeFileImported", SeriesID: 3},
			})

			src.resetCounts()
			runSonarrScheduled(t, p)

			counts := src.counts()
			if len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 3 {
				t.Fatalf("episode series fetched = %v, want only series 3", counts.episodeSeries)
			}
			if counts.history != 1 {
				t.Errorf("history calls = %d, want one page containing the delta and cursor", counts.history)
			}
			rows := readCache(t, r.store)
			if got := rows["episode|31"].TargetFilePath; got != wantTarget {
				t.Errorf("episode 31 target = %q, want %q", got, wantTarget)
			}
			requireEpisodeCacheUntouched(t, r, 41, before41, "/media/tv/Beta/S01E01.mkv")

			state, _ := sonarrState(t, r)
			if state.SonarrHistoryID != 11 {
				t.Errorf("history cursor = %d, want 11", state.SonarrHistoryID)
			}
			if !state.LastFullSyncAt.Equal(beforeState.LastFullSyncAt) {
				t.Errorf("last_full_sync_at = %v, want unchanged %v", state.LastFullSyncAt, beforeState.LastFullSyncAt)
			}
		})
	}
}

// TestSonarrNewAndDeletedSeriesDetected pins that one GET /series detects an
// added series (fetched, no history needed) and a deleted series (its cached
// rows and series state removed) without touching an unchanged series.
func TestSonarrNewAndDeletedSeriesDetected(t *testing.T) {
	r, p, src := newSonarrIncrementalRig(t, nil)
	seedTwoSonarrSeries(src)
	runSonarrScheduled(t, p)

	beforeState, _ := sonarrState(t, r)
	stampEpisodeCacheRows(t, r, testCacheSentinel)
	before31 := episodeCacheStamp(t, r, 31)

	src.setSeries([]arr.Series{testSeries(3, "Alpha"), testSeries(5, "Gamma")})
	src.setEpisodes(5, []arr.Episode{testEpisode(51, 5, "/media/tv/Gamma/S01E01.mkv")})

	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 5 {
		t.Fatalf("episode series fetched = %v, want only new series 5", counts.episodeSeries)
	}
	rows := readCache(t, r.store)
	if _, ok := rows["episode|41"]; ok {
		t.Error("deleted series 4 episode row is still cached")
	}
	if _, ok := rows["episode|51"]; !ok {
		t.Error("new series 5 episode row was not cached")
	}
	requireEpisodeCacheUntouched(t, r, 31, before31, "/media/tv/Alpha/S01E01.mkv")

	states := sonarrSeriesStates(t, r)
	if _, ok := states[4]; ok {
		t.Error("deleted series 4 still has a series state row")
	}
	if _, ok := states[5]; !ok {
		t.Error("new series 5 has no series state row")
	}
	if got, want := states[5], sonarrSeriesFingerprint(testSeries(5, "Gamma")); got != want {
		t.Errorf("series 5 fingerprint = %q, want %q", got, want)
	}
	state, _ := sonarrState(t, r)
	if state != beforeState {
		t.Errorf("state changed with unchanged cursor: %+v -> %+v", beforeState, state)
	}
}

// TestSonarrSeriesMetadataChangeRefreshesSeries pins that a mirrored series
// field change is detected from the series GET alone and refetches only that
// series, updating its rows and fingerprint.
func TestSonarrSeriesMetadataChangeRefreshesSeries(t *testing.T) {
	r, p, src := newSonarrIncrementalRig(t, nil)
	src.setTags([]arr.Tag{{ID: 1, Label: "dub"}})
	seedTwoSonarrSeries(src)
	runSonarrScheduled(t, p)

	stampEpisodeCacheRows(t, r, testCacheSentinel)
	before41 := episodeCacheStamp(t, r, 41)
	oldStates := sonarrSeriesStates(t, r)

	updated := testSeries(3, "Alpha Renamed")
	updated.Tags = []int{1}
	updated.Translations = []arr.Translation{{
		Language: arr.Language{ID: 1, Name: "English"},
		Title:    "Alpha Translated",
	}}
	src.setSeries([]arr.Series{updated, testSeries(4, "Beta")})

	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 3 {
		t.Fatalf("episode series fetched = %v, want only metadata-changed series 3", counts.episodeSeries)
	}
	rows := readCache(t, r.store)
	if got := rows["episode|31"].Title; got != "Alpha Renamed" {
		t.Errorf("episode 31 title = %q, want renamed title", got)
	}
	if got := rows["episode|31"].ArrTagLabels; !reflect.DeepEqual(got, []string{"dub"}) {
		t.Errorf("episode 31 tags = %v, want [dub]", got)
	}
	requireEpisodeCacheUntouched(t, r, 41, before41, "/media/tv/Beta/S01E01.mkv")

	states := sonarrSeriesStates(t, r)
	if states[3] == oldStates[3] {
		t.Error("series 3 fingerprint did not change after metadata edit")
	}
	if states[3] != sonarrSeriesFingerprint(updated) {
		t.Error("series 3 fingerprint is not the updated series fingerprint")
	}
	if states[4] != oldStates[4] {
		t.Error("series 4 fingerprint changed although series 4 did not")
	}
}

// TestSonarrIncrementalPassLogSurvivesRedaction pins #605: the incremental
// pass summary previously read "pass: 0 ...", which logs.Redact scrubbed as
// a key=value secret and hid the changed-series count.
func TestSonarrIncrementalPassLogSurvivesRedaction(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	_, p, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
	runSonarrScheduled(t, p)

	capture := &logCapture{}
	p.logf = capture.logf
	clock.Advance(time.Minute)
	src.setEpisodes(4, []arr.Episode{testEpisode(41, 4, "/media/tv/Beta/S01E01.new.mkv")})
	src.setHistory([]arr.HistoryRecord{
		{ID: 11, SeriesID: 4},
		{ID: 10, SeriesID: 3},
	})
	runSonarrScheduled(t, p)

	capture.mu.Lock()
	lines := append([]string(nil), capture.lines...)
	capture.mu.Unlock()
	want := "arrsync: sonarr: incremental pass (1 changed series, 0 removed, history cursor 10->11)"
	found := false
	for _, line := range lines {
		if !strings.Contains(line, "incremental pass") {
			continue
		}
		found = true
		if redacted := logs.Redact(line); redacted != line {
			t.Errorf("Redact(%q) = %q, want unchanged", line, redacted)
		}
		if line != want {
			t.Errorf("log line = %q, want %q", line, want)
		}
	}
	if !found {
		t.Fatalf("no incremental pass log line captured: %v", lines)
	}
}

// TestSonarrCursorSurvivesRestart pins that a new Poller over the same store
// uses the persisted state/cursor and runs an incremental pass instead of
// starting over with a full pass.
func TestSonarrCursorSurvivesRestart(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	r, p1, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
	runSonarrScheduled(t, p1)

	stampEpisodeCacheRows(t, r, testCacheSentinel)
	before31 := episodeCacheStamp(t, r, 31)

	p2 := newSonarrPollerOver(t, r, src, clock)
	src.setEpisodes(4, []arr.Episode{testEpisode(41, 4, "/media/tv/Beta/S01E01.new.mkv")})
	src.setHistory([]arr.HistoryRecord{
		{ID: 11, SeriesID: 4},
		{ID: 10, SeriesID: 3},
	})

	src.resetCounts()
	runSonarrScheduled(t, p2)

	counts := src.counts()
	if len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 4 {
		t.Fatalf("post-restart episode fetched = %v, want only series 4 (stored cursor used)", counts.episodeSeries)
	}
	if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: sonarrHistoryPageSize}) {
		t.Errorf("post-restart history calls = %+v, want incremental scan", counts.historyCalls)
	}
	rows := readCache(t, r.store)
	if got := rows["episode|41"].TargetFilePath; got != "/media/tv/Beta/S01E01.new.mkv" {
		t.Errorf("episode 41 target = %q, want updated path", got)
	}
	requireEpisodeCacheUntouched(t, r, 31, before31, "/media/tv/Alpha/S01E01.mkv")
	state, _ := sonarrState(t, r)
	if state.SonarrHistoryID != 11 {
		t.Errorf("cursor after restart = %d, want 11", state.SonarrHistoryID)
	}
}

// TestSonarrHistoryFailureBoundedFullFallback pins that a non-cancel history
// error degrades to exactly one full reconcile with the old cursor kept, the
// pass is healthy, and the next scheduled pass tries history again.
func TestSonarrHistoryFailureBoundedFullFallback(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	r, p, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
	runSonarrScheduled(t, p)
	before, _ := sonarrState(t, r)

	clock.Advance(time.Minute)
	src.setEpisodes(4, []arr.Episode{testEpisode(41, 4, "/media/tv/Beta/S01E01.repaired.mkv")})
	src.setHistoryErr(errors.New("history unavailable"))
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if counts.tags != 1 || counts.roots != 1 || counts.series != 1 {
		t.Errorf("fallback GETs = tags %d roots %d series %d, want one each", counts.tags, counts.roots, counts.series)
	}
	if counts.history != 1 {
		t.Fatalf("history calls during fallback = %d, want exactly 1 (bounded, no retry, no head)", counts.history)
	}
	if counts.episodes != 2 || !reflect.DeepEqual(sortedInts(counts.episodeSeries), []int{3, 4}) {
		t.Fatalf("fallback episode calls = %d %v, want full fetch of both series", counts.episodes, counts.episodeSeries)
	}
	rows := readCache(t, r.store)
	if got := rows["episode|41"].TargetFilePath; got != "/media/tv/Beta/S01E01.repaired.mkv" {
		t.Errorf("fallback full reconcile did not repair episode 41: %q", got)
	}
	state, _ := sonarrState(t, r)
	if state.SonarrHistoryID != before.SonarrHistoryID {
		t.Errorf("fallback moved cursor from %d to %d, want old cursor kept", before.SonarrHistoryID, state.SonarrHistoryID)
	}
	if !state.LastFullSyncAt.After(before.LastFullSyncAt) {
		t.Errorf("last_full_sync_at = %v, want advanced past %v", state.LastFullSyncAt, before.LastFullSyncAt)
	}
	health := readSonarrHealth(t, r)
	if !health.ok.Valid || health.ok.Int64 != 1 || health.cause.Valid {
		t.Errorf("health after successful fallback = ok %v cause %v, want green", health.ok, health.cause)
	}

	// The next scheduled pass retries history and runs incrementally.
	src.setHistoryErr(nil)
	src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.next.mkv")})
	src.setHistory([]arr.HistoryRecord{
		{ID: 11, SeriesID: 3},
		{ID: 10, SeriesID: 3},
	})
	clock.Advance(time.Minute)
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts = src.counts()
	if len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 3 {
		t.Fatalf("next pass episode fetched = %v, want incremental series 3 only", counts.episodeSeries)
	}
	state, _ = sonarrState(t, r)
	if state.SonarrHistoryID != 11 {
		t.Errorf("cursor after retry = %d, want 11", state.SonarrHistoryID)
	}
}

// TestSonarrHistoryTruncationBoundedFullFallback pins that a delta larger than
// the paging budget stops after max pages, runs one full reconcile with a head
// capture, and never loops pages.
func TestSonarrHistoryTruncationBoundedFullFallback(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	r, p, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{{ID: 1, SeriesID: 3}})
	runSonarrScheduled(t, p)
	before, _ := sonarrState(t, r)

	records := make([]arr.HistoryRecord, 0, 1001)
	for id := int64(2); id <= 1002; id++ {
		records = append(records, arr.HistoryRecord{ID: id, EventType: "episodeFileRenamed", SeriesID: 3})
	}
	src.setHistory(records)
	src.setEpisodes(4, []arr.Episode{testEpisode(41, 4, "/media/tv/Beta/S01E01.truncated.mkv")})
	clock.Advance(time.Minute)
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if counts.history != sonarrHistoryMaxPages+1 {
		t.Fatalf("history calls = %d, want %d scan pages plus one head capture",
			counts.history, sonarrHistoryMaxPages)
	}
	for page := 1; page <= sonarrHistoryMaxPages; page++ {
		want := historyCall{page: page, pageSize: sonarrHistoryPageSize}
		if counts.historyCalls[page-1] != want {
			t.Errorf("scan call %d = %+v, want %+v", page, counts.historyCalls[page-1], want)
		}
	}
	if last := counts.historyCalls[len(counts.historyCalls)-1]; last != (historyCall{page: 1, pageSize: 1}) {
		t.Errorf("final history call = %+v, want head capture (1,1)", last)
	}
	if counts.episodes != 2 || !reflect.DeepEqual(sortedInts(counts.episodeSeries), []int{3, 4}) {
		t.Fatalf("truncation fallback episode calls = %d %v, want full fetch of both series",
			counts.episodes, counts.episodeSeries)
	}
	rows := readCache(t, r.store)
	if got := rows["episode|41"].TargetFilePath; got != "/media/tv/Beta/S01E01.truncated.mkv" {
		t.Errorf("episode 41 target = %q, want full reconcile to repair it", got)
	}
	state, _ := sonarrState(t, r)
	if state.SonarrHistoryID != 1002 {
		t.Errorf("cursor after truncated fallback = %d, want head 1002", state.SonarrHistoryID)
	}
	if !state.LastFullSyncAt.After(before.LastFullSyncAt) {
		t.Errorf("last_full_sync_at = %v, want advanced past %v", state.LastFullSyncAt, before.LastFullSyncAt)
	}
}

// TestSonarrDailyFullReconcileRepairsMissedChange pins the 24 h full reconcile:
// an episode metadata change absent from history waits until the boundary, then
// the scheduled pass repairs it.
func TestSonarrDailyFullReconcileRepairsMissedChange(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(t0)
	r, p, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	runSonarrScheduled(t, p)
	state, _ := sonarrState(t, r)
	if !state.LastFullSyncAt.Equal(t0) {
		t.Fatalf("initial last_full_sync_at = %v, want %v", state.LastFullSyncAt, t0)
	}

	// Missed change: episode title edited, no history event.
	src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.missed.mkv")})
	clock.Advance(23 * time.Hour)
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if counts.episodes != 0 {
		t.Fatalf("23 h pass fetched %d series, want incremental with zero episode GETs", counts.episodes)
	}
	rows := readCache(t, r.store)
	if got := rows["episode|31"].TargetFilePath; got != "/media/tv/Alpha/S01E01.mkv" {
		t.Fatalf("episode 31 target before daily boundary = %q, want stale path kept", got)
	}

	clock.Advance(time.Hour) // exactly 24 h after the full pass
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts = src.counts()
	if counts.episodes != 2 {
		t.Fatalf("24 h pass fetched %d series, want full reconcile of both series", counts.episodes)
	}
	rows = readCache(t, r.store)
	if got := rows["episode|31"].TargetFilePath; got != "/media/tv/Alpha/S01E01.missed.mkv" {
		t.Errorf("episode 31 target after daily reconcile = %q, want repaired", got)
	}
	state, _ = sonarrState(t, r)
	if !state.LastFullSyncAt.Equal(t0.Add(24 * time.Hour)) {
		t.Errorf("last_full_sync_at after reconcile = %v, want %v", state.LastFullSyncAt, t0.Add(24*time.Hour))
	}
}

// TestSonarrManualRefreshForcesFull pins that both manual entry points (Sync
// and Trigger) force a full Sonarr pass even when persisted state is fresh and
// history has no record of the change.
func TestSonarrManualRefreshForcesFull(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := newFakeClock(t0)
	r, p, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	runSonarrScheduled(t, p)

	clock.Advance(time.Hour)
	src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.manual.mkv")})
	src.resetCounts()
	if _, err := p.Sync(context.Background()); err != nil {
		t.Fatalf("manual Sync: %v", err)
	}
	counts := src.counts()
	if counts.episodes != 2 {
		t.Fatalf("manual Sync fetched %d series, want full reconcile of both", counts.episodes)
	}
	if len(counts.historyCalls) != 1 || counts.historyCalls[0].pageSize != 1 {
		t.Errorf("manual Sync history calls = %+v, want one head capture", counts.historyCalls)
	}
	rows := readCache(t, r.store)
	if got := rows["episode|31"].TargetFilePath; got != "/media/tv/Alpha/S01E01.manual.mkv" {
		t.Errorf("episode 31 target after manual Sync = %q, want repaired", got)
	}
	state, _ := sonarrState(t, r)
	if !state.LastFullSyncAt.Equal(t0.Add(time.Hour)) {
		t.Errorf("last_full_sync_at after manual Sync = %v, want %v", state.LastFullSyncAt, t0.Add(time.Hour))
	}

	// Trigger also forces a full pass.
	p.startManualOnly(t)
	clock.Advance(time.Hour)
	src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.trigger.mkv")})
	src.resetCounts()
	if err := p.Trigger(context.Background(), string(arr.KindSonarr)); err != nil {
		t.Fatalf("Trigger: %v", err)
	}
	p.Wait()
	counts = src.counts()
	if counts.episodes != 2 {
		t.Fatalf("manual Trigger fetched %d series, want full reconcile of both", counts.episodes)
	}
	rows = readCache(t, r.store)
	if got := rows["episode|31"].TargetFilePath; got != "/media/tv/Alpha/S01E01.trigger.mkv" {
		t.Errorf("episode 31 target after Trigger = %q, want repaired", got)
	}
	state, _ = sonarrState(t, r)
	if !state.LastFullSyncAt.Equal(t0.Add(2 * time.Hour)) {
		t.Errorf("last_full_sync_at after Trigger = %v, want %v", state.LastFullSyncAt, t0.Add(2*time.Hour))
	}
}

// TestSonarrFullAndIncrementalFailureLeaveStateUntouched pins that a per-series
// episode fetch error aborts the instance before any cache, series-state or
// cursor write, for both full and incremental passes.
func TestSonarrFullAndIncrementalFailureLeaveStateUntouched(t *testing.T) {
	t.Run("full", func(t *testing.T) {
		r, p, src := newSonarrIncrementalRig(t, nil)
		seedTwoSonarrSeries(src)
		src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
		runSonarrScheduled(t, p)

		beforeState, _ := sonarrState(t, r)
		beforeSeries := sonarrSeriesStates(t, r)
		stampEpisodeCacheRows(t, r, testCacheSentinel)
		before31 := episodeCacheStamp(t, r, 31)
		beforeHealth := readSonarrHealth(t, r)

		src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.partial.mkv")})
		src.setEpisodesErr(4, errors.New("episodes unavailable"))
		src.resetCounts()
		if _, err := p.Sync(context.Background()); err == nil {
			t.Fatal("full Sync succeeded although episodes failed")
		}
		if !reflect.DeepEqual(sortedInts(src.counts().episodeSeries), []int{3, 4}) {
			t.Errorf("episode calls = %v, want both series attempted", src.counts().episodeSeries)
		}
		assertSonarrUntouched(t, r, beforeState, beforeSeries, before31, "/media/tv/Alpha/S01E01.mkv")
		health := readSonarrHealth(t, r)
		if !health.ok.Valid || health.ok.Int64 != 0 {
			t.Errorf("health last_sync_ok = %v, want 0 after failed full pass", health.ok)
		}
		if health.lastSync != beforeHealth.lastSync {
			t.Errorf("last_sync_at = %v, want unchanged %v", health.lastSync, beforeHealth.lastSync)
		}
	})

	t.Run("incremental", func(t *testing.T) {
		r, p, src := newSonarrIncrementalRig(t, nil)
		seedTwoSonarrSeries(src)
		src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
		runSonarrScheduled(t, p)

		beforeState, _ := sonarrState(t, r)
		beforeSeries := sonarrSeriesStates(t, r)
		stampEpisodeCacheRows(t, r, testCacheSentinel)
		before31 := episodeCacheStamp(t, r, 31)

		src.setHistory([]arr.HistoryRecord{
			{ID: 12, SeriesID: 4},
			{ID: 11, SeriesID: 3},
			{ID: 10, SeriesID: 3},
		})
		src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.partial.mkv")})
		src.setEpisodes(4, []arr.Episode{testEpisode(41, 4, "/media/tv/Beta/S01E01.partial.mkv")})
		src.setEpisodesErr(4, errors.New("episodes unavailable"))
		src.resetCounts()
		runSonarrScheduled(t, p)

		if !reflect.DeepEqual(sortedInts(src.counts().episodeSeries), []int{3, 4}) {
			t.Errorf("episode calls = %v, want both changed series attempted", src.counts().episodeSeries)
		}
		assertSonarrUntouched(t, r, beforeState, beforeSeries, before31, "/media/tv/Alpha/S01E01.mkv")
		rows := readCache(t, r.store)
		if got := rows["episode|41"].TargetFilePath; got != "/media/tv/Beta/S01E01.mkv" {
			t.Errorf("episode 41 target = %q, want previous snapshot", got)
		}
	})
}

func assertSonarrUntouched(t *testing.T, r *rig, wantState store.ArrSyncState, wantSeries map[int64]string, before31 episodeStamp, want31Target string) {
	t.Helper()
	state, ok := sonarrState(t, r)
	if !ok {
		t.Fatal("state vanished after failed pass")
	}
	if state != wantState {
		t.Errorf("state changed on failed pass: %+v -> %+v", wantState, state)
	}
	if got := sonarrSeriesStates(t, r); !reflect.DeepEqual(got, wantSeries) {
		t.Errorf("series states changed on failed pass: %+v -> %+v", wantSeries, got)
	}
	requireEpisodeCacheUntouched(t, r, 31, before31, want31Target)
}

// TestSonarrCancelledHistoryDoesNotFallback pins that cancellation aborts the
// instance instead of triggering a full reconcile, leaving state and health
// untouched.
func TestSonarrCancelledHistoryDoesNotFallback(t *testing.T) {
	r, p, src := newSonarrIncrementalRig(t, nil)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
	runSonarrScheduled(t, p)

	beforeState, _ := sonarrState(t, r)
	beforeSeries := sonarrSeriesStates(t, r)
	stampEpisodeCacheRows(t, r, testCacheSentinel)
	before31 := episodeCacheStamp(t, r, 31)
	beforeHealth := readSonarrHealth(t, r)

	src.setHistoryErr(context.Canceled)
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if counts.history != 1 || counts.episodes != 0 {
		t.Fatalf("cancelled history pass = history %d episodes %d, want 1/0 (no fallback)",
			counts.history, counts.episodes)
	}
	assertSonarrUntouched(t, r, beforeState, beforeSeries, before31, "/media/tv/Alpha/S01E01.mkv")
	if after := readSonarrHealth(t, r); after != beforeHealth {
		t.Errorf("health changed on a cancelled pass: %+v -> %+v", beforeHealth, after)
	}
}

// TestSonarrMetadataDigestChangeForcesFull pins that root free-space changes do
// not trigger a full pass while a tag label or root path change does.
func TestSonarrMetadataDigestChangeForcesFull(t *testing.T) {
	baseRoots := []arr.RootFolder{{ID: 1, Path: "/media/tv"}}

	t.Run("root free space does not force full", func(t *testing.T) {
		r, p, src := newSonarrIncrementalRig(t, nil)
		src.setRoots(baseRoots)
		seedTwoSonarrSeries(src)
		runSonarrScheduled(t, p)
		beforeState, _ := sonarrState(t, r)
		stampEpisodeCacheRows(t, r, testCacheSentinel)
		before31 := episodeCacheStamp(t, r, 31)

		src.setRoots([]arr.RootFolder{{ID: 1, Path: "/media/tv", FreeSpace: 987654321}})
		src.resetCounts()
		runSonarrScheduled(t, p)

		counts := src.counts()
		if counts.episodes != 0 || counts.history != 1 {
			t.Fatalf("free-space pass = episodes %d history %d, want incremental (0 episode GETs, one history page)",
				counts.episodes, counts.history)
		}
		afterState, _ := sonarrState(t, r)
		if afterState != beforeState {
			t.Errorf("state changed on free-space-only edit: %+v -> %+v", beforeState, afterState)
		}
		requireEpisodeCacheUntouched(t, r, 31, before31, "/media/tv/Alpha/S01E01.mkv")
	})

	t.Run("tag label change forces full", func(t *testing.T) {
		r, p, src := newSonarrIncrementalRig(t, nil)
		src.setRoots(baseRoots)
		src.setTags([]arr.Tag{{ID: 1, Label: "dub"}})
		show3 := testSeries(3, "Alpha")
		show3.Tags = []int{1}
		src.setSeries([]arr.Series{show3, testSeries(4, "Beta")})
		src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.mkv")})
		src.setEpisodes(4, []arr.Episode{testEpisode(41, 4, "/media/tv/Beta/S01E01.mkv")})
		runSonarrScheduled(t, p)
		if got := readCache(t, r.store)["episode|31"].ArrTagLabels; !reflect.DeepEqual(got, []string{"dub"}) {
			t.Fatalf("initial tag labels = %v, want [dub]", got)
		}

		src.setTags([]arr.Tag{{ID: 1, Label: "dubbed"}})
		src.resetCounts()
		runSonarrScheduled(t, p)

		counts := src.counts()
		if counts.episodes != 2 {
			t.Fatalf("tag-change pass fetched %d series, want full reconcile of both", counts.episodes)
		}
		if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: 1}) {
			t.Errorf("tag-change history calls = %+v, want head capture only", counts.historyCalls)
		}
		if got := readCache(t, r.store)["episode|31"].ArrTagLabels; !reflect.DeepEqual(got, []string{"dubbed"}) {
			t.Errorf("updated tag labels = %v, want [dubbed]", got)
		}
		state, _ := sonarrState(t, r)
		if want := sonarrMetadataDigest(map[int]string{1: "dubbed"}, baseRoots); state.MetadataDigest != want {
			t.Errorf("state digest = %q, want %q", state.MetadataDigest, want)
		}
	})

	t.Run("root path change forces full", func(t *testing.T) {
		r, p, src := newSonarrIncrementalRig(t, nil)
		src.setRoots(baseRoots)
		seedTwoSonarrSeries(src)
		runSonarrScheduled(t, p)

		newRoots := []arr.RootFolder{{ID: 1, Path: "/media/tv2"}}
		src.setRoots(newRoots)
		src.resetCounts()
		runSonarrScheduled(t, p)

		counts := src.counts()
		if counts.episodes != 2 {
			t.Fatalf("root-path pass fetched %d series, want full reconcile of both", counts.episodes)
		}
		if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: 1}) {
			t.Errorf("root-path history calls = %+v, want head capture only", counts.historyCalls)
		}
		state, _ := sonarrState(t, r)
		if want := sonarrMetadataDigest(map[int]string{}, newRoots); state.MetadataDigest != want {
			t.Errorf("state digest = %q, want %q", state.MetadataDigest, want)
		}
	})
}

// TestSonarrBaseURLChangeForcesFull pins that retargeting the connection
// invalidates the persisted cursor: the next scheduled pass is full and
// replaces the old series state and cache rows.
func TestSonarrBaseURLChangeForcesFull(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	r, p, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{{ID: 5, SeriesID: 3}})
	runSonarrScheduled(t, p)
	before, _ := sonarrState(t, r)
	if before.BaseURL != testSonarrBaseURL {
		t.Fatalf("initial base_url = %q, want %q", before.BaseURL, testSonarrBaseURL)
	}

	const newBaseURL = "http://sonarr-b.test"
	r.configure(settings.ArrConnection{Kind: "sonarr", BaseURL: newBaseURL, Enabled: true})
	src.setSeries([]arr.Series{testSeries(5, "Gamma")})
	src.setEpisodes(5, []arr.Episode{testEpisode(51, 5, "/media/tv/Gamma/S01E01.mkv")})
	src.setHistory([]arr.HistoryRecord{{ID: 9, SeriesID: 5}})
	clock.Advance(time.Minute)
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if counts.episodes != 1 || len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 5 {
		t.Fatalf("base-URL-change episode calls = %v, want full listing of current series 5", counts.episodeSeries)
	}
	if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: 1}) {
		t.Errorf("base-URL-change history calls = %+v, want head capture only", counts.historyCalls)
	}
	rows := readCache(t, r.store)
	if _, ok := rows["episode|51"]; !ok {
		t.Error("new base URL series 5 row was not cached")
	}
	for _, old := range []string{"episode|31", "episode|41"} {
		if _, ok := rows[old]; ok {
			t.Errorf("old base URL row %s survived the forced full pass", old)
		}
	}
	states := sonarrSeriesStates(t, r)
	if len(states) != 1 {
		t.Fatalf("series state rows = %d, want only series 5 after base change", len(states))
	}
	if _, ok := states[5]; !ok {
		t.Error("series 5 state missing after base change")
	}
	state, _ := sonarrState(t, r)
	if state.BaseURL != newBaseURL {
		t.Errorf("state base_url = %q, want %q", state.BaseURL, newBaseURL)
	}
	if state.SonarrHistoryID != 9 {
		t.Errorf("state cursor = %d, want new head 9", state.SonarrHistoryID)
	}
	if !state.LastFullSyncAt.Equal(clock.Now()) {
		t.Errorf("last_full_sync_at = %v, want %v", state.LastFullSyncAt, clock.Now())
	}
}

// TestSonarrHeadFailureOnManualKeepsSameBaseCursor pins that a best-effort
// history head failure during a manual full pass does not fail the pass: it is
// healthy, the old cursor is kept because the base URL did not change, and the
// next scheduled pass resumes incrementally from that cursor.
func TestSonarrHeadFailureOnManualKeepsSameBaseCursor(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	r, p, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
	runSonarrScheduled(t, p)
	before, _ := sonarrState(t, r)
	if before.SonarrHistoryID != 10 {
		t.Fatalf("initial cursor = %d, want 10", before.SonarrHistoryID)
	}

	clock.Advance(time.Minute)
	src.setHistoryErr(errors.New("history head unavailable"))
	src.resetCounts()
	if _, err := p.Sync(context.Background()); err != nil {
		t.Fatalf("manual Sync with head failure: %v", err)
	}

	counts := src.counts()
	if counts.episodes != 2 {
		t.Errorf("manual full pass episode calls = %d, want both series", counts.episodes)
	}
	if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: 1}) {
		t.Errorf("manual full pass history calls = %+v, want one failed head capture", counts.historyCalls)
	}
	state, _ := sonarrState(t, r)
	if state.SonarrHistoryID != before.SonarrHistoryID {
		t.Errorf("cursor after head failure = %d, want previous %d kept on same base URL",
			state.SonarrHistoryID, before.SonarrHistoryID)
	}
	if !state.LastFullSyncAt.Equal(clock.Now()) {
		t.Errorf("last_full_sync_at = %v, want %v", state.LastFullSyncAt, clock.Now())
	}
	health := readSonarrHealth(t, r)
	if !health.ok.Valid || health.ok.Int64 != 1 || health.cause.Valid {
		t.Errorf("health after head-failure full pass = ok %v cause %v, want green", health.ok, health.cause)
	}

	// The next scheduled pass scans incrementally from the kept cursor.
	src.setHistoryErr(nil)
	src.setEpisodes(3, []arr.Episode{testEpisode(31, 3, "/media/tv/Alpha/S01E01.after-head-fail.mkv")})
	src.setHistory([]arr.HistoryRecord{
		{ID: 11, SeriesID: 3},
		{ID: 10, SeriesID: 3},
	})
	clock.Advance(time.Minute)
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts = src.counts()
	if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: sonarrHistoryPageSize}) {
		t.Errorf("next pass history calls = %+v, want incremental scan", counts.historyCalls)
	}
	if len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 3 {
		t.Fatalf("next pass episode fetched = %v, want incremental series 3 only", counts.episodeSeries)
	}
	state, _ = sonarrState(t, r)
	if state.SonarrHistoryID != 11 {
		t.Errorf("cursor after incremental pass = %d, want 11", state.SonarrHistoryID)
	}
}

// TestSonarrHeadFailureOnBaseURLChangeResetsCursor pins plan decision 2 /
// migration 0028: a retargeted connection must not reuse the old server's
// cursor even when the head read fails. The pass stays healthy, the cursor
// resets to 0, and the next scheduled pass scans the new server incrementally
// from 0 instead of skipping records below the old cursor.
func TestSonarrHeadFailureOnBaseURLChangeResetsCursor(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	r, p, src := newSonarrIncrementalRig(t, clock)
	seedTwoSonarrSeries(src)
	// Old server cursor is high (10); new server history ids start lower (3).
	src.setHistory([]arr.HistoryRecord{{ID: 10, SeriesID: 3}})
	runSonarrScheduled(t, p)
	before, _ := sonarrState(t, r)
	if before.SonarrHistoryID != 10 {
		t.Fatalf("initial cursor = %d, want 10", before.SonarrHistoryID)
	}

	const newBaseURL = "http://sonarr-b.test"
	r.configure(settings.ArrConnection{Kind: "sonarr", BaseURL: newBaseURL, Enabled: true})
	src.setSeries([]arr.Series{testSeries(5, "Gamma")})
	src.setEpisodes(5, []arr.Episode{testEpisode(51, 5, "/media/tv/Gamma/S01E01.mkv")})
	src.setHistory([]arr.HistoryRecord{{ID: 3, SeriesID: 5}})
	src.setHistoryErr(errors.New("history head unavailable"))
	clock.Advance(time.Minute)
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts := src.counts()
	if counts.episodes != 1 || len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 5 {
		t.Fatalf("base-change full pass episode calls = %v, want series 5", counts.episodeSeries)
	}
	if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: 1}) {
		t.Errorf("base-change full pass history calls = %+v, want one failed head capture", counts.historyCalls)
	}
	state, _ := sonarrState(t, r)
	if state.BaseURL != newBaseURL {
		t.Errorf("state base_url = %q, want %q", state.BaseURL, newBaseURL)
	}
	if state.SonarrHistoryID != 0 {
		t.Errorf("cursor after base-change head failure = %d, want 0 (old cursor not reused)", state.SonarrHistoryID)
	}
	if !state.LastFullSyncAt.Equal(clock.Now()) {
		t.Errorf("last_full_sync_at = %v, want %v", state.LastFullSyncAt, clock.Now())
	}
	health := readSonarrHealth(t, r)
	if !health.ok.Valid || health.ok.Int64 != 1 || health.cause.Valid {
		t.Errorf("health after base-change head-failure pass = ok %v cause %v, want green", health.ok, health.cause)
	}

	// Next scheduled pass scans incrementally from cursor 0 and sees the new
	// server's record 3 even though it is below the old server's cursor 10.
	src.setHistoryErr(nil)
	src.setEpisodes(5, []arr.Episode{testEpisode(51, 5, "/media/tv/Gamma/S01E01.updated.mkv")})
	clock.Advance(time.Minute)
	src.resetCounts()
	runSonarrScheduled(t, p)

	counts = src.counts()
	if len(counts.historyCalls) != 1 || counts.historyCalls[0] != (historyCall{page: 1, pageSize: sonarrHistoryPageSize}) {
		t.Errorf("next pass history calls = %+v, want incremental scan", counts.historyCalls)
	}
	if len(counts.episodeSeries) != 1 || counts.episodeSeries[0] != 5 {
		t.Fatalf("next pass episode fetched = %v, want series 5 from history record 3 (cursor reset to 0)",
			counts.episodeSeries)
	}
	if got := readCache(t, r.store)["episode|51"].TargetFilePath; got != "/media/tv/Gamma/S01E01.updated.mkv" {
		t.Errorf("episode 51 target = %q, want updated path", got)
	}
	state, _ = sonarrState(t, r)
	if state.SonarrHistoryID != 3 {
		t.Errorf("cursor after incremental pass = %d, want 3", state.SonarrHistoryID)
	}
}
