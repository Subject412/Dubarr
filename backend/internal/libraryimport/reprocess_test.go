package libraryimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr/arrmock"
	"github.com/Subject412/dubarr/backend/internal/source"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// decodeReprocessResponse decodes the reprocess envelope shared by the identify
// pick and reprocess route tests.
func decodeReprocessResponse(t *testing.T, rec *httptest.ResponseRecorder) reprocessResponse {
	t.Helper()
	var out reprocessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode reprocess body %q: %v", rec.Body.String(), err)
	}
	return out
}

// reprocessEnv is the libraryimport harness plus the arr instances and cache
// seed helpers the reprocess/picker tests need.
type reprocessEnv struct {
	*harness
	radarrID int64
	sonarrID int64
	seq      int
}

func insertReprocessInstance(t *testing.T, db *sql.DB, name, kind string, enabled bool) int64 {
	t.Helper()
	enabledInt := 0
	if enabled {
		enabledInt = 1
	}
	res, err := db.ExecContext(context.Background(),
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, ?, ?, x'00', '0000', ?)`, name, kind, "http://"+name+".invalid", enabledInt)
	if err != nil {
		t.Fatalf("insert arr instance %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("arr instance %s id: %v", name, err)
	}
	return id
}

func newReprocessEnv(t *testing.T) *reprocessEnv {
	t.Helper()
	h := newHarness(t)
	return &reprocessEnv{
		harness:  h,
		radarrID: insertReprocessInstance(t, h.db, "radarr-main", "radarr", true),
		sonarrID: insertReprocessInstance(t, h.db, "sonarr-main", "sonarr", true),
	}
}

func (e *reprocessEnv) nextTarget(t *testing.T, label string) string {
	t.Helper()
	e.seq++
	path := filepath.Join(e.media, fmt.Sprintf("%s-%d.mkv", label, e.seq))
	if err := os.WriteFile(path, []byte("target"), 0o644); err != nil {
		t.Fatalf("write target %s: %v", path, err)
	}
	return path
}

func (e *reprocessEnv) addMovie(t *testing.T, instanceID int64, title string, year int) int64 {
	t.Helper()
	target := e.nextTarget(t, title)
	res, err := e.db.ExecContext(context.Background(),
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, original_language_iso2, year,
		  target_file_path, audio_languages_json, eligibility_status, imdb_id)
		 VALUES (?, 'movie', ?, ?, 'ja', ?, ?, '["en"]', 'eligible', ' tt1234567 ')`,
		instanceID, e.seq, title, year, target)
	if err != nil {
		t.Fatalf("insert movie %q: %v", title, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("movie id: %v", err)
	}
	return id
}

func (e *reprocessEnv) addEpisode(t *testing.T, instanceID, seriesID int64, title string, year, season, episode int, airDate string, monitored bool) int64 {
	t.Helper()
	target := e.nextTarget(t, fmt.Sprintf("series-%d-s%02de%02d", seriesID, season, episode))
	monitoredInt := 0
	if monitored {
		monitoredInt = 1
	}
	res, err := e.db.ExecContext(context.Background(),
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, original_language_iso2, year,
		  series_id, season_number, episode_number, episode_title, air_date,
		  target_file_path, audio_languages_json, eligibility_status, monitored,
		  tvdb_id, imdb_id)
		 VALUES (?, 'episode', ?, ?, 'ja', ?, ?, ?, ?, ?, ?, ?, '["en"]', 'eligible', ?, 75719, ' tt7654321 ')`,
		instanceID, e.seq, title, year, seriesID, season, episode,
		fmt.Sprintf("Episode %d", episode), airDate, target, monitoredInt)
	if err != nil {
		t.Fatalf("insert episode S%dE%d: %v", season, episode, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("episode id: %v", err)
	}
	return id
}

type seedQueueSpec struct {
	filename            string
	sourceDir           string
	identity            *store.ImportIdentity
	exactCacheID        int64
	matchedCacheID      int64
	matchedInstanceID   int64
	status              string
	confidence          string
	overrideSeriesID    int64
	overrideSeason      *int
	overrideEpisodes    []int
	languageAssignments map[string]string
}

func (e *reprocessEnv) seedQueue(t *testing.T, spec seedQueueSpec) int64 {
	t.Helper()
	e.seq++
	filename := spec.filename
	if filename == "" {
		filename = fmt.Sprintf("source-%d.mkv", e.seq)
	}
	dir := spec.sourceDir
	if dir == "" {
		dir = t.TempDir()
	}
	sourcePath := filepath.Join(dir, filename)
	if err := os.WriteFile(sourcePath, []byte("source"), 0o644); err != nil {
		t.Fatalf("write source %s: %v", sourcePath, err)
	}
	st := &store.Store{DB: e.db}
	created, err := st.RecordImportCandidate(context.Background(), sourcePath, filename, 6)
	if err != nil || !created {
		t.Fatalf("RecordImportCandidate: created=%v err=%v", created, err)
	}
	var id int64
	if err := e.db.QueryRowContext(context.Background(),
		`SELECT id FROM import_queue WHERE source_file_path = ?`, sourcePath).Scan(&id); err != nil {
		t.Fatalf("queue id: %v", err)
	}
	if spec.identity != nil {
		written, err := st.RecordImportIdentity(context.Background(), id, *spec.identity)
		if err != nil || !written {
			t.Fatalf("RecordImportIdentity(%d): written=%v err=%v", id, written, err)
		}
	}
	if spec.exactCacheID > 0 {
		applied, err := st.SetImportCandidateExactMatch(context.Background(), id, spec.exactCacheID)
		if err != nil || !applied {
			t.Fatalf("SetImportCandidateExactMatch(%d): applied=%v err=%v", id, applied, err)
		}
	}
	if spec.matchedCacheID > 0 {
		if _, err := e.db.ExecContext(context.Background(),
			`UPDATE import_queue SET matched_library_cache_id = ? WHERE id = ?`, spec.matchedCacheID, id); err != nil {
			t.Fatalf("link cache: %v", err)
		}
	}
	if spec.matchedInstanceID > 0 {
		if _, err := e.db.ExecContext(context.Background(),
			`UPDATE import_queue SET matched_arr_instance_id = ? WHERE id = ?`, spec.matchedInstanceID, id); err != nil {
			t.Fatalf("link instance: %v", err)
		}
	}
	if spec.status != "" {
		if _, err := e.db.ExecContext(context.Background(),
			`UPDATE import_queue SET status = ? WHERE id = ?`, spec.status, id); err != nil {
			t.Fatalf("set status: %v", err)
		}
	}
	if spec.confidence != "" {
		if _, err := e.db.ExecContext(context.Background(),
			`UPDATE import_queue SET parse_confidence = ? WHERE id = ?`, spec.confidence, id); err != nil {
			t.Fatalf("set confidence: %v", err)
		}
	}
	if spec.overrideSeriesID > 0 {
		if _, err := e.db.ExecContext(context.Background(),
			`UPDATE import_queue SET override_series_id = ? WHERE id = ?`, spec.overrideSeriesID, id); err != nil {
			t.Fatalf("set override series: %v", err)
		}
	}
	if spec.overrideSeason != nil {
		if _, err := e.db.ExecContext(context.Background(),
			`UPDATE import_queue SET override_season_number = ? WHERE id = ?`, *spec.overrideSeason, id); err != nil {
			t.Fatalf("set override season: %v", err)
		}
	}
	if spec.overrideEpisodes != nil {
		encoded, err := json.Marshal(spec.overrideEpisodes)
		if err != nil {
			t.Fatalf("marshal override episodes: %v", err)
		}
		if _, err := e.db.ExecContext(context.Background(),
			`UPDATE import_queue SET override_episode_numbers_json = ? WHERE id = ?`, string(encoded), id); err != nil {
			t.Fatalf("set override episodes: %v", err)
		}
	}
	if spec.languageAssignments != nil {
		mergeRawDocMember(t, e.db, id, "language_assignments", spec.languageAssignments)
	}
	return id
}

// mergeRawDocMember merges one member into parsed_raw_json, preserving the
// existing identity and other members.
func mergeRawDocMember(t *testing.T, db *sql.DB, id int64, key string, value any) {
	t.Helper()
	var raw sql.NullString
	if err := db.QueryRowContext(context.Background(),
		`SELECT parsed_raw_json FROM import_queue WHERE id = ?`, id).Scan(&raw); err != nil {
		t.Fatalf("read parsed_raw_json: %v", err)
	}
	doc := map[string]json.RawMessage{}
	if raw.Valid && strings.TrimSpace(raw.String) != "" {
		if err := json.Unmarshal([]byte(raw.String), &doc); err != nil {
			t.Fatalf("decode parsed_raw_json: %v", err)
		}
	}
	encodedValue, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal raw doc member: %v", err)
	}
	doc[key] = encodedValue
	encodedDoc, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encode parsed_raw_json: %v", err)
	}
	if _, err := db.ExecContext(context.Background(),
		`UPDATE import_queue SET parsed_raw_json = ? WHERE id = ?`, string(encodedDoc), id); err != nil {
		t.Fatalf("write parsed_raw_json: %v", err)
	}
}

func rawDocMember(t *testing.T, db *sql.DB, id int64, key string) json.RawMessage {
	t.Helper()
	var raw string
	if err := db.QueryRowContext(context.Background(),
		`SELECT COALESCE(parsed_raw_json, '') FROM import_queue WHERE id = ?`, id).Scan(&raw); err != nil {
		t.Fatalf("read parsed_raw_json: %v", err)
	}
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	doc := map[string]json.RawMessage{}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("decode parsed_raw_json: %v", err)
	}
	return doc[key]
}

type queueRowSnapshot struct {
	matchedID      sql.NullInt64
	confidence     sql.NullString
	overrideSeries sql.NullInt64
	overrideSeason sql.NullInt64
	overrideEps    sql.NullString
	status         string
	raw            string
}

func readQueueRowSnapshot(t *testing.T, db *sql.DB, id int64) queueRowSnapshot {
	t.Helper()
	var snap queueRowSnapshot
	if err := db.QueryRowContext(context.Background(),
		`SELECT matched_library_cache_id, parse_confidence, override_series_id,
		        override_season_number, override_episode_numbers_json, status,
		        COALESCE(parsed_raw_json, '')
		   FROM import_queue WHERE id = ?`, id).Scan(
		&snap.matchedID, &snap.confidence, &snap.overrideSeries,
		&snap.overrideSeason, &snap.overrideEps, &snap.status, &snap.raw); err != nil {
		t.Fatalf("snapshot queue row %d: %v", id, err)
	}
	return snap
}

func identityNotInLibrary(title string, year int, mediaType string, seasons, episodes []int, multi bool) *store.ImportIdentity {
	return &store.ImportIdentity{
		Outcome:        string(source.IdentityNotInLibrary),
		Title:          title,
		Year:           year,
		MediaType:      mediaType,
		SeasonNumbers:  seasons,
		EpisodeNumbers: episodes,
		MultiEpisode:   multi,
	}
}

func postReprocess(t *testing.T, h *harness, body string) reprocessResponse {
	t.Helper()
	rec := h.postJSON(t, "/api/library-import/reprocess", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/library-import/reprocess = %d, body %s", rec.Code, rec.Body.String())
	}
	return decodeReprocessResponse(t, rec)
}

func TestReprocessMovieSetsManualMatch(t *testing.T) {
	env := newReprocessEnv(t)
	movie := env.addMovie(t, env.radarrID, "Kraina Lodu", 2013)
	otherMovie := env.addMovie(t, env.radarrID, "Frozen II", 2019)
	id := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Kraina Lodu", 2013, "movie", nil, nil, false),
	})
	otherID := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Frozen II", 2019, "movie", nil, nil, false),
	})
	otherBefore := readQueueRowSnapshot(t, env.db, otherID)

	resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, movie))
	if len(resp.Rows) != 1 {
		t.Fatalf("rows = %+v, want one", resp.Rows)
	}
	row := resp.Rows[0]
	if row.ID != id || row.Outcome != bulkApplied {
		t.Fatalf("row = %+v, want applied", row)
	}
	if row.Candidate == nil {
		t.Fatalf("row = %+v, want candidate", row)
	}
	if row.Candidate.State != string(source.StateReady) {
		t.Errorf("candidate state = %q, want ready (%s)", row.Candidate.State, row.Candidate.StateReason)
	}
	if row.Candidate.Matched != true || row.Candidate.LibraryTitle != "Kraina Lodu" ||
		row.Candidate.Year != 2013 || row.Candidate.HasOverrides != true {
		t.Errorf("candidate = %+v, want matched manual Kraina Lodu (2013)", row.Candidate)
	}
	if row.Candidate.OverrideSeriesID != 0 || row.Candidate.OverrideSeasonNumber != nil ||
		len(row.Candidate.OverrideEpisodeNumbers) != 0 {
		t.Errorf("candidate overrides = %+v, want none", row.Candidate)
	}
	snap := readQueueRowSnapshot(t, env.db, id)
	if !snap.matchedID.Valid || snap.matchedID.Int64 != movie {
		t.Errorf("matched_library_cache_id = %+v, want %d", snap.matchedID, movie)
	}
	if snap.confidence.String != "manual" {
		t.Errorf("parse_confidence = %q, want manual", snap.confidence.String)
	}
	if snap.overrideSeries.Valid || snap.overrideSeason.Valid || snap.overrideEps.Valid {
		t.Errorf("override columns = %+v/%+v/%+v, want all NULL", snap.overrideSeries, snap.overrideSeason, snap.overrideEps)
	}
	if snap.status != "pending_approval" {
		t.Errorf("status = %q, want pending_approval", snap.status)
	}
	_ = otherMovie
	if otherAfter := readQueueRowSnapshot(t, env.db, otherID); otherAfter != otherBefore {
		t.Errorf("unrelated row changed: before %+v after %+v", otherBefore, otherAfter)
	}
}

func TestReprocessSeriesResolvesFromParsedCoordinates(t *testing.T) {
	env := newReprocessEnv(t)
	const seriesID = int64(264)
	repRow := env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 1, 1, "1981-09-12", true)
	ep2 := env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 1, 2, "1981-09-19", true)
	id := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("The Smurfs", 1981, "episode", []int{1}, []int{2}, false),
	})
	otherID := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("The Smurfs", 1981, "episode", []int{1}, []int{1}, false),
	})
	otherBefore := readQueueRowSnapshot(t, env.db, otherID)

	resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, repRow))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied || resp.Rows[0].Candidate == nil {
		t.Fatalf("rows = %+v, want one applied row with candidate", resp.Rows)
	}
	cand := resp.Rows[0].Candidate
	if cand.State != string(source.StateReady) {
		t.Errorf("candidate state = %q, want ready (%s)", cand.State, cand.StateReason)
	}
	if cand.LibraryTitle != "The Smurfs" || cand.Year != 1981 ||
		cand.SeasonNumber == nil || *cand.SeasonNumber != 1 ||
		cand.EpisodeNumber == nil || *cand.EpisodeNumber != 2 {
		t.Errorf("candidate identity = %+v, want The Smurfs (1981) S01E02", cand)
	}
	if cand.SeriesID != seriesID || cand.OverrideSeriesID != seriesID ||
		cand.OverrideSeriesTitle != "The Smurfs" || cand.OverrideSeriesYear != 1981 ||
		cand.OverrideSeasonNumber != nil || len(cand.OverrideEpisodeNumbers) != 0 {
		t.Errorf("candidate series/override fields = %+v", cand)
	}
	if cand.HasOverrides != true {
		t.Errorf("has_overrides = false, want true")
	}
	if cand.OriginalLanguage != "ja" || !slices.Equal(cand.TargetLanguages, []string{"en"}) {
		t.Errorf("languages = %q / %v, want the resolved target row's", cand.OriginalLanguage, cand.TargetLanguages)
	}
	snap := readQueueRowSnapshot(t, env.db, id)
	if !snap.matchedID.Valid || snap.matchedID.Int64 != ep2 {
		t.Errorf("matched = %+v, want episode %d", snap.matchedID, ep2)
	}
	if snap.confidence.String != "manual" {
		t.Errorf("parse_confidence = %q, want manual", snap.confidence.String)
	}
	if !snap.overrideSeries.Valid || snap.overrideSeries.Int64 != seriesID {
		t.Errorf("override_series_id = %+v, want %d", snap.overrideSeries, seriesID)
	}
	if snap.overrideSeason.Valid || snap.overrideEps.Valid {
		t.Errorf("season/episode overrides = %+v/%+v, want NULL", snap.overrideSeason, snap.overrideEps)
	}
	if otherAfter := readQueueRowSnapshot(t, env.db, otherID); otherAfter != otherBefore {
		t.Errorf("unrelated row changed: before %+v after %+v", otherBefore, otherAfter)
	}
}

func TestReprocessSeriesLeavesUnresolvedPinned(t *testing.T) {
	env := newReprocessEnv(t)
	const seriesID = int64(300)
	repRow := env.addEpisode(t, env.sonarrID, seriesID, "Mystery Show", 2000, 1, 1, "", true)
	id := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Mystery Show", 2000, "episode", nil, nil, false),
	})

	resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, repRow))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied || resp.Rows[0].Candidate == nil {
		t.Fatalf("rows = %+v, want one applied row with candidate", resp.Rows)
	}
	cand := resp.Rows[0].Candidate
	if cand.Matched {
		t.Errorf("candidate matched = true, want unmatched pin")
	}
	if cand.State == string(source.StateReady) {
		t.Errorf("candidate state = %q, want not ready", cand.State)
	}
	if cand.State != string(source.StateNotInLibrary) {
		t.Errorf("candidate state = %q, want not_in_library (the preserved parse)", cand.State)
	}
	if cand.OverrideSeriesID != seriesID || cand.OverrideSeriesTitle != "Mystery Show" || cand.OverrideSeriesYear != 2000 {
		t.Errorf("pinned series fields = %+v, want title/year hydrated", cand)
	}
	if cand.HasOverrides != true {
		t.Errorf("has_overrides = false, want true")
	}
	snap := readQueueRowSnapshot(t, env.db, id)
	if snap.matchedID.Valid {
		t.Errorf("matched_library_cache_id = %+v, want NULL", snap.matchedID)
	}
	if snap.confidence.String != "unmatched" {
		t.Errorf("parse_confidence = %q, want unmatched", snap.confidence.String)
	}
	if !snap.overrideSeries.Valid || snap.overrideSeries.Int64 != seriesID {
		t.Errorf("override_series_id = %+v, want %d", snap.overrideSeries, seriesID)
	}
	if snap.overrideSeason.Valid || snap.overrideEps.Valid {
		t.Errorf("season/episode overrides = %+v/%+v, want NULL", snap.overrideSeason, snap.overrideEps)
	}
}

func TestReprocessSetSeasonClearsEpisodesAndResolves(t *testing.T) {
	env := newReprocessEnv(t)
	const seriesID = int64(50)
	repRow := env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 1, 1, "", true)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 1, 2, "", true)
	epS2 := env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 2, 2, "", true)
	special := env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 0, 1, "", true)

	// Pin the series from parsed S01E02.
	id := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Show", 2010, "episode", []int{1}, []int{2}, false),
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, repRow)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("pin series rows = %+v", resp.Rows)
	}
	// Season 2 keeps parsed episode 2 and clears any episode override.
	resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"season_number":2}]`, id))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("set season rows = %+v", resp.Rows)
	}
	snap := readQueueRowSnapshot(t, env.db, id)
	if !snap.matchedID.Valid || snap.matchedID.Int64 != epS2 {
		t.Errorf("matched = %+v, want S02E02 row %d", snap.matchedID, epS2)
	}
	if !snap.overrideSeason.Valid || snap.overrideSeason.Int64 != 2 {
		t.Errorf("override_season_number = %+v, want 2", snap.overrideSeason)
	}
	if snap.overrideEps.Valid {
		t.Errorf("override_episode_numbers = %+v, want NULL (Set season clears episodes)", snap.overrideEps)
	}
	if snap.confidence.String != "manual" {
		t.Errorf("parse_confidence = %q, want manual", snap.confidence.String)
	}
	if cand := resp.Rows[0].Candidate; cand == nil || cand.OverrideSeasonNumber == nil || *cand.OverrideSeasonNumber != 2 || len(cand.OverrideEpisodeNumbers) != 0 {
		t.Errorf("candidate overrides = %+v", cand)
	}

	// Season 0 specials is a real override, not "none".
	specialID := env.seedQueue(t, seedQueueSpec{
		identity:         identityNotInLibrary("Show", 2010, "episode", []int{1}, []int{1}, false),
		overrideSeriesID: seriesID,
	})
	resp = postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"season_number":0}]`, specialID))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("set special season rows = %+v", resp.Rows)
	}
	snap = readQueueRowSnapshot(t, env.db, specialID)
	if !snap.matchedID.Valid || snap.matchedID.Int64 != special {
		t.Errorf("matched special = %+v, want %d", snap.matchedID, special)
	}
	if !snap.overrideSeason.Valid || snap.overrideSeason.Int64 != 0 {
		t.Errorf("override_season_number = %+v, want 0", snap.overrideSeason)
	}
	if row := resp.Rows[0]; row.Candidate == nil || row.Candidate.OverrideSeasonNumber == nil || *row.Candidate.OverrideSeasonNumber != 0 {
		t.Errorf("candidate override season = %+v, want explicit 0", row.Candidate)
	}

	// A row with no series selected skips no_series and writes nothing.
	noSeriesID := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Unmatched", 2010, "episode", nil, nil, false),
	})
	before := readQueueRowSnapshot(t, env.db, noSeriesID)
	resp = postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"season_number":2}]`, noSeriesID))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkSkipped || resp.Rows[0].Code != "no_series" {
		t.Fatalf("no_series rows = %+v", resp.Rows)
	}
	if resp.Rows[0].Reason != "This row has no series selected; set a series first." {
		t.Errorf("no_series reason = %q", resp.Rows[0].Reason)
	}
	if after := readQueueRowSnapshot(t, env.db, noSeriesID); after != before {
		t.Errorf("no_series row changed: before %+v after %+v", before, after)
	}
}

func TestReprocessSetEpisodesSingleAndMulti(t *testing.T) {
	env := newReprocessEnv(t)
	const seriesID = int64(60)
	repRow := env.addEpisode(t, env.sonarrID, seriesID, "Show", 2020, 1, 1, "", true)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2020, 1, 3, "", true)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2020, 2, 3, "", true)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2020, 2, 4, "", true)

	// Single episode override wins over a parsed multi flag: the row un-parks
	// and resolves/approves.
	seasonOne := 1
	singleID := env.seedQueue(t, seedQueueSpec{
		identity:         identityNotInLibrary("Show", 2020, "episode", []int{1}, []int{1, 2}, true),
		overrideSeriesID: seriesID,
		overrideSeason:   &seasonOne,
	})
	resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"episode_numbers":[3]}]`, singleID))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied || resp.Rows[0].Candidate == nil {
		t.Fatalf("single override rows = %+v", resp.Rows)
	}
	cand := resp.Rows[0].Candidate
	if cand.State != string(source.StateReady) {
		t.Errorf("single override state = %q, want ready (%s)", cand.State, cand.StateReason)
	}
	if cand.MultiEpisode {
		t.Errorf("multi_episode = true, want false: a single override wins the parsed multi")
	}
	if !slices.Equal(cand.OverrideEpisodeNumbers, []int{3}) || cand.OverrideSeasonNumber == nil || *cand.OverrideSeasonNumber != 1 {
		t.Errorf("candidate overrides = %+v, want seasonal [3]", cand)
	}
	snap := readQueueRowSnapshot(t, env.db, singleID)
	if !snap.matchedID.Valid || snap.confidence.String != "manual" {
		t.Errorf("single row = %+v, want matched manual", snap)
	}
	if approveRec := env.postJSON(t, "/api/library-import/"+itoa(singleID)+"/approve",
		`{"tracks":[{"stream_index":1,"lang_iso2":"pl"}],"confirm":true}`); approveRec.Code != http.StatusOK {
		t.Errorf("approve single override = %d, body %s", approveRec.Code, approveRec.Body.String())
	}

	// Two or more episodes pin a multi override and park the row; duplicates are
	// normalized sorted unique, and approval refuses naming effective numbers.
	seasonTwo := 2
	multiID := env.seedQueue(t, seedQueueSpec{
		identity:         identityNotInLibrary("Show", 2020, "episode", []int{2}, []int{1}, false),
		overrideSeriesID: seriesID,
		overrideSeason:   &seasonTwo,
	})
	resp = postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"episode_numbers":[4,3,3]}]`, multiID))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied || resp.Rows[0].Candidate == nil {
		t.Fatalf("multi override rows = %+v", resp.Rows)
	}
	cand = resp.Rows[0].Candidate
	if cand.State != string(source.StateMultiEpisodeParked) {
		t.Errorf("multi override state = %q, want multi_episode_parked (%s)", cand.State, cand.StateReason)
	}
	if !strings.Contains(cand.StateReason, "S02E03E04") {
		t.Errorf("multi reason = %q, want effective S02E03E04", cand.StateReason)
	}
	if !slices.Equal(cand.OverrideEpisodeNumbers, []int{3, 4}) {
		t.Errorf("override_episode_numbers = %v, want sorted unique [3 4]", cand.OverrideEpisodeNumbers)
	}
	if !cand.MultiEpisode {
		t.Errorf("multi_episode = false, want true")
	}
	snap = readQueueRowSnapshot(t, env.db, multiID)
	if snap.matchedID.Valid {
		t.Errorf("multi matched_library_cache_id = %+v, want NULL", snap.matchedID)
	}
	if snap.confidence.String != "unmatched" {
		t.Errorf("multi parse_confidence = %q, want unmatched", snap.confidence.String)
	}
	if snap.overrideEps.String != "[3,4]" {
		t.Errorf("override_episode_numbers_json = %q, want [3,4]", snap.overrideEps.String)
	}
	approveRec := env.postJSON(t, "/api/library-import/"+itoa(multiID)+"/approve",
		`{"tracks":[{"stream_index":1,"lang_iso2":"pl"}],"confirm":true}`)
	if approveRec.Code != http.StatusConflict {
		t.Fatalf("approve multi override = %d, body %s", approveRec.Code, approveRec.Body.String())
	}
	var conflict errorBody
	if err := json.Unmarshal(approveRec.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode approve conflict: %v", err)
	}
	if !strings.Contains(conflict.Error, "S02E03E04") {
		t.Errorf("approve refusal = %q, want effective S02E03E04", conflict.Error)
	}

	// A row with a pinned series but no season skips no_season.
	noSeasonID := env.seedQueue(t, seedQueueSpec{
		identity:         identityNotInLibrary("Show", 2020, "episode", nil, nil, false),
		overrideSeriesID: seriesID,
	})
	before := readQueueRowSnapshot(t, env.db, noSeasonID)
	resp = postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"episode_numbers":[3]}]`, noSeasonID))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkSkipped || resp.Rows[0].Code != "no_season" {
		t.Fatalf("no_season rows = %+v", resp.Rows)
	}
	if resp.Rows[0].Reason != "This row has no season selected; set a season first." {
		t.Errorf("no_season reason = %q", resp.Rows[0].Reason)
	}
	if after := readQueueRowSnapshot(t, env.db, noSeasonID); after != before {
		t.Errorf("no_season row changed: before %+v after %+v", before, after)
	}
	_ = repRow
}

func TestReprocessCombinedFields(t *testing.T) {
	env := newReprocessEnv(t)
	movie := env.addMovie(t, env.radarrID, "Film", 2020)
	const seriesID = int64(70)
	repRow := env.addEpisode(t, env.sonarrID, seriesID, "Show", 2021, 1, 2, "", true)
	combined := env.addEpisode(t, env.sonarrID, seriesID, "Show", 2021, 3, 4, "", true)

	movieRow := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Film", 2020, "movie", nil, nil, false),
	})
	before := readQueueRowSnapshot(t, env.db, movieRow)
	resp := postReprocess(t, env.harness,
		fmt.Sprintf(`[{"id":%d,"library_cache_id":%d,"season_number":1,"episode_numbers":[2]}]`, movieRow, movie))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkSkipped ||
		resp.Rows[0].Code != "invalid_movie_coordinates" {
		t.Fatalf("movie coords rows = %+v", resp.Rows)
	}
	if resp.Rows[0].Reason != "A film match cannot take a season or episode override." {
		t.Errorf("movie coords reason = %q", resp.Rows[0].Reason)
	}
	if after := readQueueRowSnapshot(t, env.db, movieRow); after != before {
		t.Errorf("movie row changed on refused coordinates: before %+v after %+v", before, after)
	}

	seriesRow := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Show", 2021, "episode", []int{1}, []int{2}, false),
	})
	resp = postReprocess(t, env.harness,
		fmt.Sprintf(`[{"id":%d,"library_cache_id":%d,"season_number":3,"episode_numbers":[4]}]`, seriesRow, repRow))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied || resp.Rows[0].Candidate == nil {
		t.Fatalf("combined rows = %+v", resp.Rows)
	}
	cand := resp.Rows[0].Candidate
	if cand.State != string(source.StateReady) {
		t.Errorf("combined state = %q, want ready (%s)", cand.State, cand.StateReason)
	}
	if cand.OverrideSeriesID != seriesID || cand.OverrideSeasonNumber == nil ||
		*cand.OverrideSeasonNumber != 3 || !slices.Equal(cand.OverrideEpisodeNumbers, []int{4}) {
		t.Errorf("combined candidate overrides = %+v", cand)
	}
	snap := readQueueRowSnapshot(t, env.db, seriesRow)
	if !snap.matchedID.Valid || snap.matchedID.Int64 != combined {
		t.Errorf("combined matched = %+v, want S03E04 row %d", snap.matchedID, combined)
	}
	if snap.confidence.String != "manual" {
		t.Errorf("combined confidence = %q, want manual", snap.confidence.String)
	}
}

func TestReprocessManualConflictAndAutomaticReplacement(t *testing.T) {
	env := newReprocessEnv(t)
	movieA := env.addMovie(t, env.radarrID, "A", 2001)
	movieB := env.addMovie(t, env.radarrID, "B", 2002)

	id := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("A", 2001, "movie", nil, nil, false),
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, movieA)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("first movie pick rows = %+v", resp.Rows)
	}
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, movieA)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("same movie re-pick rows = %+v (want idempotent applied)", resp.Rows)
	}
	before := readQueueRowSnapshot(t, env.db, id)
	resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, movieB))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkSkipped || resp.Rows[0].Code != "match_conflict" {
		t.Fatalf("different movie rows = %+v, want skipped match_conflict", resp.Rows)
	}
	if resp.Rows[0].Reason != "queue item is matched to a different library target" {
		t.Errorf("conflict reason = %q", resp.Rows[0].Reason)
	}
	if after := readQueueRowSnapshot(t, env.db, id); after != before {
		t.Errorf("conflict wrote the row: before %+v after %+v", before, after)
	}
	// Clear overrides then a different title selection succeeds.
	clearRec := env.postJSON(t, "/api/library-import/bulk/clear-overrides", fmt.Sprintf(`{"ids":[%d]}`, id))
	if clearRec.Code != http.StatusOK {
		t.Fatalf("clear = %d, body %s", clearRec.Code, clearRec.Body.String())
	}
	var cleared bulkResponse
	if err := json.Unmarshal(clearRec.Body.Bytes(), &cleared); err != nil {
		t.Fatalf("decode clear: %v", err)
	}
	if len(cleared.Results) != 1 || cleared.Results[0].Outcome != bulkApplied {
		t.Fatalf("clear results = %+v, want applied", cleared.Results)
	}
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, movieB)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("pick after clear rows = %+v", resp.Rows)
	}
	if snap := readQueueRowSnapshot(t, env.db, id); !snap.matchedID.Valid || snap.matchedID.Int64 != movieB {
		t.Errorf("matched after clear+pick = %+v, want %d", snap.matchedID, movieB)
	}

	// Series conflict: same series allowed (clears overrides and re-resolves),
	// different series refused.
	const seriesOne = int64(100)
	const seriesTwo = int64(200)
	repOne := env.addEpisode(t, env.sonarrID, seriesOne, "One", 2010, 1, 1, "", true)
	env.addEpisode(t, env.sonarrID, seriesOne, "One", 2010, 2, 1, "", true)
	repTwo := env.addEpisode(t, env.sonarrID, seriesTwo, "Two", 2011, 1, 1, "", true)
	seriesQueue := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("One", 2010, "episode", []int{1}, []int{1}, false),
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, seriesQueue, repOne)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("series pick rows = %+v", resp.Rows)
	}
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"season_number":2}]`, seriesQueue)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("series season rows = %+v", resp.Rows)
	}
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, seriesQueue, repOne)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("same series re-pick rows = %+v", resp.Rows)
	}
	snap := readQueueRowSnapshot(t, env.db, seriesQueue)
	if snap.overrideSeason.Valid || snap.overrideEps.Valid {
		t.Errorf("same-series re-pick left overrides = %+v/%+v, want NULL", snap.overrideSeason, snap.overrideEps)
	}
	if snap.confidence.String != "manual" {
		t.Errorf("same-series re-pick confidence = %q, want manual", snap.confidence.String)
	}
	before = readQueueRowSnapshot(t, env.db, seriesQueue)
	resp = postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, seriesQueue, repTwo))
	if len(resp.Rows) != 1 || resp.Rows[0].Code != "match_conflict" {
		t.Fatalf("different series rows = %+v, want match_conflict", resp.Rows)
	}
	if after := readQueueRowSnapshot(t, env.db, seriesQueue); after != before {
		t.Errorf("different series wrote row: before %+v after %+v", before, after)
	}

	// Different kind: a manual episode row cannot take a movie title.
	resp = postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, seriesQueue, movieA))
	if len(resp.Rows) != 1 || resp.Rows[0].Code != "kind_mismatch" {
		t.Fatalf("kind mismatch rows = %+v, want kind_mismatch", resp.Rows)
	}
	if resp.Rows[0].Reason != "the library target serves a different media kind" {
		t.Errorf("kind mismatch reason = %q", resp.Rows[0].Reason)
	}

	// Different arr instance for the same kind is instance_mismatch.
	altRadarr := insertReprocessInstance(t, env.db, "radarr-alt", "radarr", true)
	altMovie := env.addMovie(t, altRadarr, "Alt", 2003)
	instanceRow := env.seedQueue(t, seedQueueSpec{
		identity:          identityNotInLibrary("Alt", 2003, "movie", nil, nil, false),
		matchedInstanceID: env.radarrID,
	})
	resp = postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, instanceRow, altMovie))
	if len(resp.Rows) != 1 || resp.Rows[0].Code != "instance_mismatch" {
		t.Fatalf("instance mismatch rows = %+v, want instance_mismatch", resp.Rows)
	}
	if resp.Rows[0].Reason != "the library target belongs to a different arr instance" {
		t.Errorf("instance mismatch reason = %q", resp.Rows[0].Reason)
	}

	// Automatic exact match is replaceable by a manual pick; its evidence is
	// cleared and the row stays pending with manual confidence.
	autoRow := env.seedQueue(t, seedQueueSpec{
		identity: &store.ImportIdentity{
			Outcome: string(source.IdentityExact), MatchedBy: "lookup",
			Title: "A", Year: 2001, MediaType: "movie",
		},
		exactCacheID: movieA,
	})
	resp = postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, autoRow, movieB))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("automatic replacement rows = %+v", resp.Rows)
	}
	snap = readQueueRowSnapshot(t, env.db, autoRow)
	if !snap.matchedID.Valid || snap.matchedID.Int64 != movieB {
		t.Errorf("automatic replacement matched = %+v, want %d", snap.matchedID, movieB)
	}
	if snap.confidence.String != "manual" {
		t.Errorf("automatic replacement confidence = %q, want manual", snap.confidence.String)
	}
	if snap.status != "pending_approval" {
		t.Errorf("automatic replacement status = %q, want pending_approval", snap.status)
	}
	identityBlob := rawDocMember(t, env.db, autoRow, "identity")
	var identity store.ImportIdentity
	if err := json.Unmarshal(identityBlob, &identity); err != nil {
		t.Fatalf("decode identity: %v", err)
	}
	if identity.MatchedBy != "" {
		t.Errorf("identity matched_by = %q, want cleared", identity.MatchedBy)
	}
	if resp.Rows[0].Candidate == nil || resp.Rows[0].Candidate.MatchedBy != "" {
		t.Errorf("candidate matched_by = %+v, want empty", resp.Rows[0].Candidate)
	}
}

func TestReprocessRowsReportNotPendingAndUnknownWithoutAborting(t *testing.T) {
	env := newReprocessEnv(t)
	movieA := env.addMovie(t, env.radarrID, "A", 2001)
	movieB := env.addMovie(t, env.radarrID, "B", 2002)
	valid := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("A", 2001, "movie", nil, nil, false),
	})
	ignored := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("A", 2001, "movie", nil, nil, false),
		status:   "ignored",
	})
	const unknownID = int64(987654)
	body := fmt.Sprintf(
		`[{"id":%d,"library_cache_id":%d},{"id":%d,"library_cache_id":%d},{"id":%d,"library_cache_id":%d},{"id":%d,"library_cache_id":%d}]`,
		unknownID, movieA, valid, movieA, valid, movieB, ignored, movieA)
	resp := postReprocess(t, env.harness, body)
	if len(resp.Rows) != 3 {
		t.Fatalf("rows = %+v, want 3 after duplicate dedupe", resp.Rows)
	}
	if resp.Rows[0].ID != unknownID || resp.Rows[0].Outcome != bulkSkipped ||
		resp.Rows[0].Code != "not_found" || resp.Rows[0].Reason != "queue item not found" {
		t.Errorf("unknown row = %+v", resp.Rows[0])
	}
	if resp.Rows[0].Candidate != nil {
		t.Errorf("unknown row candidate = %+v, want omitted", resp.Rows[0].Candidate)
	}
	if resp.Rows[1].ID != valid || resp.Rows[1].Outcome != bulkApplied || resp.Rows[1].Candidate == nil {
		t.Errorf("valid row = %+v, want applied with candidate", resp.Rows[1])
	}
	if snap := readQueueRowSnapshot(t, env.db, valid); !snap.matchedID.Valid || snap.matchedID.Int64 != movieA {
		t.Errorf("valid matched = %+v, want first-wins movie A %d", snap.matchedID, movieA)
	}
	if resp.Rows[2].ID != ignored || resp.Rows[2].Outcome != bulkSkipped ||
		resp.Rows[2].Code != "not_pending" || resp.Rows[2].Status != "ignored" {
		t.Errorf("ignored row = %+v, want skipped not_pending ignored", resp.Rows[2])
	}
	if resp.Rows[2].Reason != "queue item is no longer pending approval" {
		t.Errorf("ignored row reason = %q", resp.Rows[2].Reason)
	}
	if snap := readQueueRowSnapshot(t, env.db, ignored); snap.matchedID.Valid {
		t.Errorf("ignored row was written: %+v", snap)
	}
}

func TestReprocessEnvelopeErrors(t *testing.T) {
	env := newReprocessEnv(t)
	movie := env.addMovie(t, env.radarrID, "Film", 2020)
	id := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Film", 2020, "movie", nil, nil, false),
	})
	before := readQueueRowSnapshot(t, env.db, id)

	cases := []struct {
		name string
		body string
		want string
	}{
		{"malformed", `not-json`, "invalid request body"},
		{"object not array", `{}`, "invalid request body"},
		{"trailing garbage", fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}] garbage`, id, movie), "invalid request body"},
		{"second value", fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}] [{"id":%d,"library_cache_id":%d}]`, id, movie, id, movie), "invalid request body"},
		{"empty array", `[]`, "select at least one queue item"},
		{"empty entry", `[{}]`, "nothing to reprocess"},
		{"null entry", `[null]`, "nothing to reprocess"},
		{"id only", fmt.Sprintf(`[{"id":%d}]`, id), "nothing to reprocess"},
		{"zero id", fmt.Sprintf(`[{"id":0,"library_cache_id":%d}]`, movie), "invalid queue id"},
		{"negative id", fmt.Sprintf(`[{"id":-4,"library_cache_id":%d}]`, movie), "invalid queue id"},
		{"negative cache id", fmt.Sprintf(`[{"id":%d,"library_cache_id":-1}]`, id), "invalid library_cache_id"},
		{"negative season", fmt.Sprintf(`[{"id":%d,"season_number":-1}]`, id), "invalid season number"},
		{"negative episode", fmt.Sprintf(`[{"id":%d,"episode_numbers":[-1]}]`, id), "invalid episode number"},
		{"empty episodes", fmt.Sprintf(`[{"id":%d,"episode_numbers":[]}]`, id), "select at least one episode"},
		{"validation before write", fmt.Sprintf(`[{"id":%d,"library_cache_id":%d},{"id":0,"library_cache_id":%d}]`, id, movie, movie), "invalid queue id"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := env.postJSON(t, "/api/library-import/reprocess", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("code = %d, body %s, want 400", rec.Code, rec.Body.String())
			}
			if msg := decodeErrorBody(t, rec); msg.Error != tc.want {
				t.Errorf("error = %q, want %q", msg.Error, tc.want)
			}
			if after := readQueueRowSnapshot(t, env.db, id); after != before {
				t.Errorf("envelope error wrote the row: before %+v after %+v", before, after)
			}
		})
	}

	// No admin wrapper wired -> 503.
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{DB: env.db, Settings: env.settings})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/library-import/reprocess",
		strings.NewReader(`[{"id":1,"library_cache_id":1}]`)))
	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("admin-less reprocess = %d, want 503", rec.Code)
	}

	// The old /match route is removed, with no alias.
	oldRec := env.postJSON(t, "/api/library-import/"+itoa(id)+"/match",
		fmt.Sprintf(`{"library_cache_id":%d}`, movie))
	if oldRec.Code != http.StatusNotFound && oldRec.Code != http.StatusMethodNotAllowed {
		t.Errorf("old /match = %d, body %s, want 404/405", oldRec.Code, oldRec.Body.String())
	}
}

func TestReprocessOnlyTouchesRequestedRows(t *testing.T) {
	env := newReprocessEnv(t)
	movie := env.addMovie(t, env.radarrID, "Film", 2020)
	target := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Film", 2020, "movie", nil, nil, false),
	})
	other := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Other", 2021, "movie", nil, nil, false),
	})
	otherBefore := readQueueRowSnapshot(t, env.db, other)
	resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, target, movie))
	if len(resp.Rows) != 1 || resp.Rows[0].ID != target {
		t.Fatalf("rows = %+v, want only the requested id", resp.Rows)
	}
	if otherAfter := readQueueRowSnapshot(t, env.db, other); otherAfter != otherBefore {
		t.Errorf("unrequested row changed: before %+v after %+v", otherBefore, otherAfter)
	}
	if snap := readQueueRowSnapshot(t, env.db, target); !snap.matchedID.Valid {
		t.Errorf("requested row not updated: %+v", snap)
	}
	var jobs int
	if err := env.db.QueryRow(`SELECT count(*) FROM sync_mux_jobs`).Scan(&jobs); err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	if jobs != 0 {
		t.Errorf("reprocess created %d sync jobs, want 0 (no approval or auto-accept call)", jobs)
	}
}

func TestReprocessPickerSearchTitlesRoute(t *testing.T) {
	env := newReprocessEnv(t)
	movieID := env.addMovie(t, env.radarrID, "The Smurfs Movie", 2011)
	const seriesID = int64(555)
	ep1 := env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 1, 1, "1981-09-12", true)
	env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 1, 2, "1981-09-19", true)
	disabledInstance := insertReprocessInstance(t, env.db, "sonarr-old", "sonarr", false)
	env.addEpisode(t, disabledInstance, 999, "Disabled Show", 1990, 1, 1, "", true)

	for _, path := range []string{
		"/api/library-import/search-titles?q=Smurfs",
		"/api/library-import/search-titles?q=smurfs",
	} {
		rec := env.request(http.MethodGet, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, body %s", path, rec.Code, rec.Body.String())
		}
		var body struct {
			Items []store.MatchTitleItem `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode search titles: %v", err)
		}
		if len(body.Items) != 2 {
			t.Fatalf("items = %+v, want movie + series", body.Items)
		}
		byType := map[string]store.MatchTitleItem{}
		for _, item := range body.Items {
			byType[item.MediaType] = item
			if item.Title == "Disabled Show" {
				t.Errorf("disabled instance row leaked into results: %+v", item)
			}
		}
		movie := byType["movie"]
		if movie.LibraryCacheID != movieID || movie.SeriesID != 0 || movie.TVDBID != 0 ||
			movie.Title != "The Smurfs Movie" || movie.Year != 2011 || movie.IMDBID != "tt1234567" {
			t.Errorf("movie item = %+v", movie)
		}
		series := byType["series"]
		if series.LibraryCacheID != ep1 || series.SeriesID != seriesID || series.Title != "The Smurfs" ||
			series.Year != 1981 || series.TVDBID != 75719 || series.IMDBID != "tt7654321" {
			t.Errorf("series item = %+v", series)
		}
	}

	// Blank q is allowed and returns the deterministic first page.
	rec := env.request(http.MethodGet, "/api/library-import/search-titles")
	if rec.Code != http.StatusOK {
		t.Fatalf("blank search = %d, body %s", rec.Code, rec.Body.String())
	}
	var blank struct {
		Items []store.MatchTitleItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &blank); err != nil {
		t.Fatalf("decode blank search: %v", err)
	}
	if len(blank.Items) != 2 {
		t.Errorf("blank search items = %+v, want the two enabled titles", blank.Items)
	}
}

func TestReprocessPickerSeasonsAndEpisodesRoutes(t *testing.T) {
	env := newReprocessEnv(t)
	const seriesID = int64(707)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 10, 1, "", true)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 2, 1, "2010-02-01", false)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 0, 1, "2010-00-01", true)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 1, 1, "2010-01-01", false)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2010, 1, 2, "", true)
	disabledInstance := insertReprocessInstance(t, env.db, "sonarr-disabled", "sonarr", false)
	env.addEpisode(t, disabledInstance, 808, "Other", 2011, 1, 1, "", true)

	rec := env.request(http.MethodGet, fmt.Sprintf("/api/library-import/series/%d/seasons", seriesID))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET seasons = %d, body %s", rec.Code, rec.Body.String())
	}
	var seasons struct {
		Items []struct {
			SeasonNumber int `json:"season_number"`
			EpisodeCount int `json:"episode_count"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &seasons); err != nil {
		t.Fatalf("decode seasons: %v", err)
	}
	if len(seasons.Items) != 4 {
		t.Fatalf("seasons = %+v, want 0,1,2,10", seasons.Items)
	}
	wantSeasons := []int{0, 1, 2, 10}
	wantCounts := []int{1, 2, 1, 1}
	for i, item := range seasons.Items {
		if item.SeasonNumber != wantSeasons[i] || item.EpisodeCount != wantCounts[i] {
			t.Errorf("season[%d] = %+v, want %d/%d (unmonitored included, numeric order)",
				i, item, wantSeasons[i], wantCounts[i])
		}
	}

	rec = env.request(http.MethodGet, fmt.Sprintf("/api/library-import/series/%d/seasons/1/episodes", seriesID))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET episodes = %d, body %s", rec.Code, rec.Body.String())
	}
	var episodes struct {
		Items []struct {
			LibraryCacheID int64  `json:"library_cache_id"`
			SeriesID       int64  `json:"series_id"`
			SeasonNumber   int    `json:"season_number"`
			EpisodeNumber  int    `json:"episode_number"`
			Title          string `json:"title"`
			AirDate        string `json:"air_date"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &episodes); err != nil {
		t.Fatalf("decode episodes: %v", err)
	}
	if len(episodes.Items) != 2 {
		t.Fatalf("episodes = %+v, want the monitored and unmonitored season 1 rows", episodes.Items)
	}
	if episodes.Items[0].EpisodeNumber != 1 || episodes.Items[1].EpisodeNumber != 2 {
		t.Errorf("episode order = %+v, want 1 then 2", episodes.Items)
	}
	if episodes.Items[0].AirDate != "2010-01-01" || episodes.Items[1].AirDate != "" {
		t.Errorf("air dates = %q/%q, want mirrored date and empty string", episodes.Items[0].AirDate, episodes.Items[1].AirDate)
	}
	if episodes.Items[0].SeriesID != seriesID || episodes.Items[0].SeasonNumber != 1 ||
		episodes.Items[0].Title != "Episode 1" || episodes.Items[0].LibraryCacheID == 0 {
		t.Errorf("episode item = %+v", episodes.Items[0])
	}

	// Unknown series answers an empty list; bad path values answer 400.
	for _, path := range []string{
		"/api/library-import/series/99999/seasons",
		"/api/library-import/series/99999/seasons/1/episodes",
	} {
		rec := env.request(http.MethodGet, path)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, body %s", path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"items":[]`) {
			t.Errorf("GET %s body = %s, want empty items", path, rec.Body.String())
		}
	}
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/api/library-import/series/abc/seasons", "invalid series id"},
		{"/api/library-import/series/0/seasons", "invalid series id"},
		{"/api/library-import/series/1/seasons/abc/episodes", "invalid season number"},
		{"/api/library-import/series/1/seasons/-1/episodes", "invalid season number"},
	} {
		rec := env.request(http.MethodGet, tc.path)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("GET %s = %d, want 400", tc.path, rec.Code)
		}
		if msg := decodeErrorBody(t, rec); msg.Error != tc.want {
			t.Errorf("GET %s error = %q, want %q", tc.path, msg.Error, tc.want)
		}
	}

	// Picker routes require admin: no wrapper -> 503.
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{DB: env.db, Settings: env.settings})
	for _, path := range []string{
		"/api/library-import/search-titles",
		fmt.Sprintf("/api/library-import/series/%d/seasons", seriesID),
		fmt.Sprintf("/api/library-import/series/%d/seasons/1/episodes", seriesID),
	} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("admin-less GET %s = %d, want 503", path, rec.Code)
		}
	}
}

func TestClearOverridesBulkRoute(t *testing.T) {
	env := newReprocessEnv(t)
	movie := env.addMovie(t, env.radarrID, "Film", 2000)
	const seriesID = int64(404)
	repRow := env.addEpisode(t, env.sonarrID, seriesID, "Show", 2001, 1, 1, "", true)

	// Manual movie row with a preserved parsed identity and language
	// assignments; clear returns it to not_in_library while keeping both.
	manualID := env.seedQueue(t, seedQueueSpec{
		identity:            identityNotInLibrary("Parsed Title", 1999, "movie", nil, nil, false),
		languageAssignments: map[string]string{"1": "pl"},
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, manualID, movie)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("seed manual movie rows = %+v", resp.Rows)
	}
	// Manual series row with pinned override columns.
	seriesRow := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Show", 2001, "episode", []int{1}, []int{1}, false),
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, seriesRow, repRow)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("seed manual series rows = %+v", resp.Rows)
	}
	season := 1
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"season_number":%d}]`, seriesRow, season)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("seed season override rows = %+v", resp.Rows)
	}
	// Automatic exact row (no overrides) must skip no_overrides untouched.
	exactID := env.seedQueue(t, seedQueueSpec{
		identity: &store.ImportIdentity{
			Outcome: string(source.IdentityExact), MatchedBy: "lookup",
			Title: "Film", Year: 2000, MediaType: "movie",
		},
		exactCacheID: movie,
	})
	exactBefore := readQueueRowSnapshot(t, env.db, exactID)
	// Plain pending row with no manual assignment is no_overrides too.
	plainID := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Plain", 2002, "movie", nil, nil, false),
	})
	// Non-pending row skips not_pending without writing.
	ignoredID := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Ignored", 2003, "movie", nil, nil, false),
		status:   "ignored",
	})
	ignoredBefore := readQueueRowSnapshot(t, env.db, ignoredID)
	const unknownID = int64(888888)

	body := fmt.Sprintf(`{"ids":[%d,%d,%d,%d,%d,%d,%d]}`,
		manualID, seriesRow, exactID, plainID, ignoredID, unknownID, manualID)
	rec := env.postJSON(t, "/api/library-import/bulk/clear-overrides", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear = %d, body %s", rec.Code, rec.Body.String())
	}
	var resp bulkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode clear: %v", err)
	}
	if len(resp.Results) != 6 {
		t.Fatalf("results = %+v, want 6 after duplicate dedupe", resp.Results)
	}
	if resp.Results[0].ID != manualID || resp.Results[0].Outcome != bulkApplied ||
		resp.Results[0].Status != "pending_approval" {
		t.Errorf("manual movie result = %+v", resp.Results[0])
	}
	if resp.Results[1].ID != seriesRow || resp.Results[1].Outcome != bulkApplied {
		t.Errorf("manual series result = %+v", resp.Results[1])
	}
	if resp.Results[2].ID != exactID || resp.Results[2].Outcome != bulkSkipped ||
		resp.Results[2].Code != "no_overrides" || resp.Results[2].Reason != "no overrides to clear" {
		t.Errorf("exact row result = %+v, want skipped no_overrides", resp.Results[2])
	}
	if resp.Results[3].ID != plainID || resp.Results[3].Code != "no_overrides" {
		t.Errorf("plain row result = %+v, want skipped no_overrides", resp.Results[3])
	}
	if resp.Results[4].ID != ignoredID || resp.Results[4].Outcome != bulkSkipped ||
		resp.Results[4].Code != "not_pending" {
		t.Errorf("ignored row result = %+v, want skipped not_pending", resp.Results[4])
	}
	if resp.Results[5].ID != unknownID || resp.Results[5].Code != "not_found" ||
		resp.Results[5].Reason != "queue item not found" {
		t.Errorf("unknown row result = %+v, want skipped not_found", resp.Results[5])
	}

	// Manual movie row: overrides NULL, matched NULL, confidence unmatched,
	// parsed identity + language assignments preserved.
	snap := readQueueRowSnapshot(t, env.db, manualID)
	if snap.matchedID.Valid || snap.confidence.String != "unmatched" {
		t.Errorf("cleared manual movie matched/confidence = %+v/%q, want NULL/unmatched", snap.matchedID, snap.confidence.String)
	}
	if snap.overrideSeries.Valid || snap.overrideSeason.Valid || snap.overrideEps.Valid {
		t.Errorf("cleared manual movie overrides = %+v/%+v/%+v, want NULL", snap.overrideSeries, snap.overrideSeason, snap.overrideEps)
	}
	if snap.status != "pending_approval" {
		t.Errorf("cleared status = %q, want pending_approval", snap.status)
	}
	identityBlob := rawDocMember(t, env.db, manualID, "identity")
	var identity store.ImportIdentity
	if err := json.Unmarshal(identityBlob, &identity); err != nil {
		t.Fatalf("decode identity: %v", err)
	}
	if identity.Title != "Parsed Title" || identity.Year != 1999 ||
		identity.Outcome != string(source.IdentityNotInLibrary) || identity.MatchedBy != "" {
		t.Errorf("cleared identity = %+v, want preserved parse with no evidence", identity)
	}
	langBlob := rawDocMember(t, env.db, manualID, "language_assignments")
	var langs map[string]string
	if err := json.Unmarshal(langBlob, &langs); err != nil {
		t.Fatalf("decode language assignments: %v (%s)", err, langBlob)
	}
	if langs["1"] != "pl" {
		t.Errorf("language assignments = %v, want preserved 1:pl", langs)
	}
	summary, found, err := (&store.Store{DB: env.db}).ImportCandidateSummaryByID(context.Background(), manualID)
	if err != nil || !found {
		t.Fatalf("read cleared summary: found=%v err=%v", found, err)
	}
	if state := source.Derive(sourceObservationFor(summary)); state != source.StateNotInLibrary {
		t.Errorf("cleared row derived state = %q, want not_in_library (the preserved parse)", state)
	}

	// Manual series row: all pinned columns cleared.
	snap = readQueueRowSnapshot(t, env.db, seriesRow)
	if snap.matchedID.Valid || snap.overrideSeries.Valid || snap.overrideSeason.Valid ||
		snap.overrideEps.Valid || snap.confidence.String != "unmatched" {
		t.Errorf("cleared series row = %+v, want no match/overrides and unmatched", snap)
	}

	// Automatic exact row untouched, ignored row untouched.
	if after := readQueueRowSnapshot(t, env.db, exactID); after != exactBefore {
		t.Errorf("exact row changed: before %+v after %+v", exactBefore, after)
	}
	if after := readQueueRowSnapshot(t, env.db, ignoredID); after != ignoredBefore {
		t.Errorf("ignored row changed: before %+v after %+v", ignoredBefore, after)
	}
}

func TestReprocessRoutePrecedence(t *testing.T) {
	env := newReprocessEnv(t)
	env.addMovie(t, env.radarrID, "Film", 2020)

	// Literal /reprocess is not read as a {id} route: the envelope error proves
	// the handler ran rather than a path parse.
	rec := env.postJSON(t, "/api/library-import/reprocess", `[]`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /reprocess = %d, want 400", rec.Code)
	}
	if msg := decodeErrorBody(t, rec); msg.Error != "select at least one queue item" {
		t.Errorf("POST /reprocess error = %q, want the envelope sentence", msg.Error)
	}
	// Literal /bulk/clear-overrides is not captured by a {id} route.
	rec = env.postJSON(t, "/api/library-import/bulk/clear-overrides", `{"ids":[]}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /bulk/clear-overrides = %d, want 400", rec.Code)
	}
	if msg := decodeErrorBody(t, rec); msg.Error != "select at least one queue item" {
		t.Errorf("POST /bulk/clear-overrides error = %q, want the envelope sentence", msg.Error)
	}
	// Literal /search-titles and /series/... GET routes answer 200.
	for _, path := range []string{
		"/api/library-import/search-titles",
		"/api/library-import/series/1/seasons",
		"/api/library-import/series/1/seasons/1/episodes",
	} {
		if rec := env.request(http.MethodGet, path); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", path, rec.Code)
		}
	}
}

func TestIdentifyCandidateCarriesEpisodeCoordinates(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{Title: "The Show", Year: 2020},
	}, 2*time.Second)
	episode := h.seedCacheRowWithIDs(t, "episode", "The Show", 2020, 1, store.LibraryExternalID{Season: 2, Episode: 3})
	if _, err := h.db.Exec(`UPDATE arr_library_cache SET series_id = 77 WHERE id = ?`, episode); err != nil {
		t.Fatalf("set series id: %v", err)
	}
	movie := h.seedCacheRow(t, "movie", "The Show", 2021, 2)
	if _, err := h.db.Exec(`UPDATE arr_library_cache SET season_number = NULL, episode_number = NULL WHERE id = ?`, movie); err != nil {
		t.Fatalf("null movie coordinates: %v", err)
	}
	id := h.seedUnmatchedCandidate(t, "The.Show.S02E03.PL.mkv")
	var sourcePath string
	if err := h.db.QueryRow(`SELECT source_file_path FROM import_queue WHERE id = ?`, id).Scan(&sourcePath); err != nil {
		t.Fatalf("read source path: %v", err)
	}
	if err := os.WriteFile(sourcePath, []byte("source"), 0o644); err != nil {
		t.Fatalf("write source file: %v", err)
	}

	rec := h.post("/api/library-import/"+itoa(id)+"/identify", `{"kind":"sonarr"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("identify episode = %d, body %s", rec.Code, rec.Body.String())
	}
	var episodeBody struct {
		Candidates []struct {
			LibraryCacheID int64 `json:"library_cache_id"`
			SeasonNumber   *int  `json:"season_number"`
			EpisodeNumber  *int  `json:"episode_number"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &episodeBody); err != nil {
		t.Fatalf("decode episode identify: %v", err)
	}
	if len(episodeBody.Candidates) != 1 || episodeBody.Candidates[0].LibraryCacheID != episode {
		t.Fatalf("episode candidates = %+v, want %d", episodeBody.Candidates, episode)
	}
	cand := episodeBody.Candidates[0]
	if cand.SeasonNumber == nil || *cand.SeasonNumber != 2 || cand.EpisodeNumber == nil || *cand.EpisodeNumber != 3 {
		t.Errorf("episode candidate coords = %v/%v, want 2/3", cand.SeasonNumber, cand.EpisodeNumber)
	}
	if !strings.Contains(rec.Body.String(), `"season_number":2`) || !strings.Contains(rec.Body.String(), `"episode_number":3`) {
		t.Errorf("episode candidate JSON = %s, want coordinates", rec.Body.String())
	}

	// Movie candidates omit the coordinate fields entirely.
	rec = h.post("/api/library-import/"+itoa(id)+"/identify", `{"kind":"radarr"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("identify movie = %d, body %s", rec.Code, rec.Body.String())
	}
	var movieBody struct {
		Candidates []struct {
			LibraryCacheID int64 `json:"library_cache_id"`
			SeasonNumber   *int  `json:"season_number"`
			EpisodeNumber  *int  `json:"episode_number"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &movieBody); err != nil {
		t.Fatalf("decode movie identify: %v", err)
	}
	if len(movieBody.Candidates) != 1 || movieBody.Candidates[0].LibraryCacheID != movie {
		t.Fatalf("movie candidates = %+v, want %d", movieBody.Candidates, movie)
	}
	if movieBody.Candidates[0].SeasonNumber != nil || movieBody.Candidates[0].EpisodeNumber != nil {
		t.Errorf("movie candidate coords = %v/%v, want nil", movieBody.Candidates[0].SeasonNumber, movieBody.Candidates[0].EpisodeNumber)
	}
	if strings.Contains(rec.Body.String(), `"season_number"`) || strings.Contains(rec.Body.String(), `"episode_number"`) {
		t.Errorf("movie candidate JSON = %s, want coordinates omitted", rec.Body.String())
	}

	// An episode pick through one-element reprocess resolves the exact
	// coordinate even when the parse had none.
	pick := h.post("/api/library-import/reprocess",
		`[{"id":`+itoa(id)+`,"library_cache_id":`+itoa(episode)+`,"season_number":2,"episode_numbers":[3]}]`)
	if pick.Code != http.StatusOK {
		t.Fatalf("episode pick = %d, body %s", pick.Code, pick.Body.String())
	}
	picked := decodeReprocessResponse(t, pick)
	if len(picked.Rows) != 1 || picked.Rows[0].Outcome != bulkApplied || picked.Rows[0].Candidate == nil {
		t.Fatalf("episode pick rows = %+v", picked.Rows)
	}
	if picked.Rows[0].Candidate.State != string(source.StateReady) {
		t.Errorf("episode pick state = %q, want ready (%s)", picked.Rows[0].Candidate.State, picked.Rows[0].Candidate.StateReason)
	}
	var matchedID sql.NullInt64
	var overrideSeries sql.NullInt64
	if err := h.db.QueryRow(`SELECT matched_library_cache_id, override_series_id FROM import_queue WHERE id = ?`, id).
		Scan(&matchedID, &overrideSeries); err != nil {
		t.Fatalf("read picked row: %v", err)
	}
	if !matchedID.Valid || matchedID.Int64 != episode || !overrideSeries.Valid || overrideSeries.Int64 != 77 {
		t.Errorf("picked match/series = %+v/%+v, want %d/77", matchedID, overrideSeries, episode)
	}

	// Skipped pick reports the per-row outcome reason (HTTP 200 envelope).
	ignoredID := h.seedUnmatchedCandidate(t, "ignored.mkv")
	if _, err := h.db.Exec(`UPDATE import_queue SET status = 'ignored' WHERE id = ?`, ignoredID); err != nil {
		t.Fatalf("ignore row: %v", err)
	}
	skippedRec := h.post("/api/library-import/reprocess",
		`[{"id":`+itoa(ignoredID)+`,"library_cache_id":`+itoa(movie)+`}]`)
	if skippedRec.Code != http.StatusOK {
		t.Fatalf("skipped pick = %d, body %s", skippedRec.Code, skippedRec.Body.String())
	}
	skipped := decodeReprocessResponse(t, skippedRec)
	if len(skipped.Rows) != 1 || skipped.Rows[0].Outcome != bulkSkipped ||
		skipped.Rows[0].Code != "not_pending" || skipped.Rows[0].Reason == "" {
		t.Errorf("skipped pick rows = %+v", skipped.Rows)
	}
}

func TestManualOverrideStateDerivation(t *testing.T) {
	env := newReprocessEnv(t)
	watchDir := t.TempDir()
	env.setWatchDir(t, watchDir)
	const seriesID = int64(264)
	repRow := env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 1, 1, "1981-09-12", true)
	env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 1, 2, "1981-09-19", true)
	env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 1, 3, "", true)
	env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 2, 1, "", true)
	env.addEpisode(t, env.sonarrID, seriesID, "The Smurfs", 1981, 2, 3, "", true)

	// Resolved manual row: ready like a manual match today, with the pinned
	// series title/year and the resolved target's languages.
	resolvedName := "The.Smurfs.S01E02.PL.mkv"
	resolvedID := env.seedQueue(t, seedQueueSpec{
		filename:  resolvedName,
		sourceDir: watchDir,
		identity:  identityNotInLibrary("The Smurfs", 1981, "episode", []int{1}, []int{2}, false),
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, resolvedID, repRow)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("resolved seed rows = %+v", resp.Rows)
	}

	// Unresolved pinned row: keeps the pin and stays in its parsed state, with
	// the pinned title hydrated for the heading.
	unresolvedName := "Mystery.Show.PL.mkv"
	unresolvedID := env.seedQueue(t, seedQueueSpec{
		filename:  unresolvedName,
		sourceDir: watchDir,
		identity:  identityNotInLibrary("Mystery Show", 2000, "episode", nil, nil, false),
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, unresolvedID, repRow)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("unresolved seed rows = %+v", resp.Rows)
	}

	// Multi override parks a row and its reason names the effective numbers.
	seasonTwo := 2
	multiName := "The.Smurfs.Multi.PL.mkv"
	multiID := env.seedQueue(t, seedQueueSpec{
		filename:         multiName,
		sourceDir:        watchDir,
		identity:         identityNotInLibrary("The Smurfs", 1981, "episode", []int{2}, []int{1}, false),
		overrideSeriesID: seriesID,
		overrideSeason:   &seasonTwo,
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"episode_numbers":[3,4]}]`, multiID)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("multi seed rows = %+v", resp.Rows)
	}

	// Single override un-parks a parsed multi and resolves to ready.
	seasonOne := 1
	unparkName := "The.Smurfs.Unpark.PL.mkv"
	unparkID := env.seedQueue(t, seedQueueSpec{
		filename:         unparkName,
		sourceDir:        watchDir,
		identity:         identityNotInLibrary("The Smurfs", 1981, "episode", []int{1}, []int{1, 2}, true),
		overrideSeriesID: seriesID,
		overrideSeason:   &seasonOne,
	})
	if resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"episode_numbers":[3]}]`, unparkID)); resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("unpark seed rows = %+v", resp.Rows)
	}

	body := decodeWatchFiles(t, env.request(http.MethodGet, "/api/watch/files"))
	byID := map[int64]*WatchFileCandidate{}
	for _, item := range body.Items {
		if item.Candidate != nil {
			byID[item.Candidate.ID] = item.Candidate
		}
	}
	resolved := byID[resolvedID]
	if resolved == nil {
		t.Fatalf("listing missing resolved candidate %d", resolvedID)
	}
	if resolved.State != string(source.StateReady) {
		t.Errorf("resolved state = %q, want ready (%s)", resolved.State, resolved.StateReason)
	}
	if resolved.SeriesID != seriesID || resolved.OverrideSeriesID != seriesID ||
		resolved.OverrideSeriesTitle != "The Smurfs" || resolved.OverrideSeriesYear != 1981 ||
		!resolved.HasOverrides || resolved.MultiEpisode {
		t.Errorf("resolved fields = %+v", resolved)
	}
	if resolved.OriginalLanguage != "ja" || !slices.Equal(resolved.TargetLanguages, []string{"en"}) {
		t.Errorf("resolved languages = %q/%v, want target language/original language from resolved row",
			resolved.OriginalLanguage, resolved.TargetLanguages)
	}

	unresolved := byID[unresolvedID]
	if unresolved == nil {
		t.Fatalf("listing missing unresolved candidate %d", unresolvedID)
	}
	if unresolved.State != string(source.StateNotInLibrary) {
		t.Errorf("unresolved state = %q, want not_in_library (%s)", unresolved.State, unresolved.StateReason)
	}
	if unresolved.Matched || unresolved.OverrideSeriesID != seriesID ||
		unresolved.OverrideSeriesTitle != "The Smurfs" || unresolved.OverrideSeriesYear != 1981 ||
		!unresolved.HasOverrides {
		t.Errorf("unresolved fields = %+v, want pinned title/year", unresolved)
	}

	multi := byID[multiID]
	if multi == nil {
		t.Fatalf("listing missing multi candidate %d", multiID)
	}
	if multi.State != string(source.StateMultiEpisodeParked) {
		t.Errorf("multi state = %q, want multi_episode_parked (%s)", multi.State, multi.StateReason)
	}
	if !strings.Contains(multi.StateReason, "S02E03E04") {
		t.Errorf("multi reason = %q, want effective S02E03E04", multi.StateReason)
	}
	if !multi.MultiEpisode || !slices.Equal(multi.OverrideEpisodeNumbers, []int{3, 4}) {
		t.Errorf("multi candidate = %+v, want effective multi", multi)
	}

	unpark := byID[unparkID]
	if unpark == nil {
		t.Fatalf("listing missing unpark candidate %d", unparkID)
	}
	if unpark.State != string(source.StateReady) {
		t.Errorf("unpark state = %q, want ready (%s)", unpark.State, unpark.StateReason)
	}
	if unpark.MultiEpisode || !slices.Equal(unpark.OverrideEpisodeNumbers, []int{3}) {
		t.Errorf("unpark candidate = %+v, want single override un-parked", unpark)
	}
	if strings.Contains(unpark.StateReason, "cannot be muxed") {
		t.Errorf("unpark reason = %q, still reads as multi", unpark.StateReason)
	}
}

// TestManualOverrideEffectiveMulti approves/unparks checks through approveTarget
// directly over the effective coordinates.
func TestManualOverrideEffectiveMulti(t *testing.T) {
	env := newReprocessEnv(t)
	const seriesID = int64(909)
	repRow := env.addEpisode(t, env.sonarrID, seriesID, "Show", 2020, 2, 3, "", true)
	env.addEpisode(t, env.sonarrID, seriesID, "Show", 2020, 2, 4, "", true)

	seasonTwo := 2
	summaryID := env.seedQueue(t, seedQueueSpec{
		identity:         identityNotInLibrary("Show", 2020, "episode", []int{2}, []int{1}, false),
		overrideSeriesID: seriesID,
		overrideSeason:   &seasonTwo,
		overrideEpisodes: []int{3, 4},
		confidence:       "manual",
	})
	summary, found, err := (&store.Store{DB: env.db}).ImportCandidateSummaryByID(context.Background(), summaryID)
	if err != nil || !found {
		t.Fatalf("read summary: found=%v err=%v", found, err)
	}
	if !effectiveMulti(summary) {
		t.Errorf("effectiveMulti = false, want true for [3,4]")
	}
	if _, _, err := env.svc.approveTarget(context.Background(), summary, approveRequest{}, approveProbeTimeout); err == nil {
		t.Errorf("approveTarget accepted a multi override")
	} else if !strings.Contains(err.Error(), "S02E03E04") {
		t.Errorf("approveTarget refusal = %v, want effective S02E03E04", err)
	}
	if _, _, err := env.svc.upgradePreviewFor(context.Background(), summaryID, 1, ""); err == nil {
		t.Errorf("upgrade preview accepted a multi override")
	} else if !strings.Contains(err.Error(), "S02E03E04") {
		t.Errorf("upgrade preview refusal = %v, want effective S02E03E04", err)
	}
	if effectiveSeries(summary) != seriesID {
		t.Errorf("effectiveSeries = %d, want %d", effectiveSeries(summary), seriesID)
	}
	if !slices.Equal(effectiveSeasonNumbers(summary), []int{2}) ||
		!slices.Equal(effectiveEpisodeNumbers(summary), []int{3, 4}) {
		t.Errorf("effective coords = %v/%v", effectiveSeasonNumbers(summary), effectiveEpisodeNumbers(summary))
	}
	_ = repRow
}

func blockQueueUpdates(t *testing.T, db *sql.DB, id int64) {
	t.Helper()
	trigger := fmt.Sprintf("block_update_%d", id)
	statement := fmt.Sprintf(`CREATE TRIGGER %s
		BEFORE UPDATE ON import_queue
		WHEN NEW.id = %d
		BEGIN
			SELECT RAISE(IGNORE);
		END`, trigger, id)
	if _, err := db.Exec(statement); err != nil {
		t.Fatalf("create update-blocking trigger: %v", err)
	}
}

func TestReprocessInstanceGuardUsesRawQueueColumn(t *testing.T) {
	env := newReprocessEnv(t)
	altRadarr := insertReprocessInstance(t, env.db, "radarr-alt", "radarr", true)
	movieA := env.addMovie(t, env.radarrID, "Main Film", 2020)
	movieB := env.addMovie(t, altRadarr, "Alt Film", 2021)

	// Matched to movie A, but the queue's own matched_arr_instance_id is NULL:
	// the cache row's instance must not act as a queue-level instance guard.
	id := env.seedQueue(t, seedQueueSpec{
		identity:       identityNotInLibrary("Main Film", 2020, "movie", nil, nil, false),
		matchedCacheID: movieA,
	})
	resp := postReprocess(t, env.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, movieB))
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("rows = %+v, want applied (no instance_mismatch when the raw queue column is NULL)", resp.Rows)
	}
	if snap := readQueueRowSnapshot(t, env.db, id); !snap.matchedID.Valid || snap.matchedID.Int64 != movieB {
		t.Errorf("matched = %+v, want %d", snap.matchedID, movieB)
	}
}

func TestReprocessMissingTargetBranches(t *testing.T) {
	t.Run("target_removed", func(t *testing.T) {
		e := newReprocessEnv(t)
		disabled := insertReprocessInstance(t, e.db, "radarr-disabled", "radarr", false)
		disabledMovie := e.addMovie(t, disabled, "Disabled Film", 2020)
		id := e.seedQueue(t, seedQueueSpec{
			identity: identityNotInLibrary("Disabled Film", 2020, "movie", nil, nil, false),
		})
		before := readQueueRowSnapshot(t, e.db, id)
		resp := postReprocess(t, e.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, disabledMovie))
		if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkSkipped ||
			resp.Rows[0].Code != "target_removed" || resp.Rows[0].Reason != store.RemovedArrTargetRefusal {
			t.Fatalf("rows = %+v, want skipped target_removed", resp.Rows)
		}
		if after := readQueueRowSnapshot(t, e.db, id); after != before {
			t.Errorf("target_removed wrote the row: before %+v after %+v", before, after)
		}
	})

	t.Run("library_not_found_missing", func(t *testing.T) {
		e := newReprocessEnv(t)
		id := e.seedQueue(t, seedQueueSpec{
			identity: identityNotInLibrary("Missing", 2020, "movie", nil, nil, false),
		})
		before := readQueueRowSnapshot(t, e.db, id)
		resp := postReprocess(t, e.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":999999}]`, id))
		if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkSkipped ||
			resp.Rows[0].Code != "library_not_found" || resp.Rows[0].Reason != "library target not found" {
			t.Fatalf("rows = %+v, want skipped library_not_found", resp.Rows)
		}
		if after := readQueueRowSnapshot(t, e.db, id); after != before {
			t.Errorf("library_not_found wrote the row: before %+v after %+v", before, after)
		}
	})

	t.Run("library_not_found_zero_series", func(t *testing.T) {
		e := newReprocessEnv(t)
		zeroSeries := e.addEpisode(t, e.sonarrID, 0, "No Series", 2020, 1, 1, "", true)
		id := e.seedQueue(t, seedQueueSpec{
			identity: identityNotInLibrary("No Series", 2020, "episode", nil, nil, false),
		})
		before := readQueueRowSnapshot(t, e.db, id)
		resp := postReprocess(t, e.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, zeroSeries))
		if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkSkipped ||
			resp.Rows[0].Code != "library_not_found" || resp.Rows[0].Reason != "library target not found" {
			t.Fatalf("rows = %+v, want skipped library_not_found for zero-series target", resp.Rows)
		}
		if after := readQueueRowSnapshot(t, e.db, id); after != before {
			t.Errorf("zero-series refusal wrote the row: before %+v after %+v", before, after)
		}
	})

	t.Run("pinned coordinate only on disabled instance", func(t *testing.T) {
		e := newReprocessEnv(t)
		const seriesID = int64(321)
		repRow := e.addEpisode(t, e.sonarrID, seriesID, "Show", 2020, 1, 1, "", true)
		disabled := insertReprocessInstance(t, e.db, "sonarr-disabled-coord", "sonarr", false)
		disabledEpisode := e.addEpisode(t, disabled, seriesID, "Show", 2020, 1, 2, "", true)
		id := e.seedQueue(t, seedQueueSpec{
			identity: identityNotInLibrary("Show", 2020, "episode", []int{1}, []int{2}, false),
		})
		resp := postReprocess(t, e.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, repRow))
		if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied || resp.Rows[0].Candidate == nil {
			t.Fatalf("rows = %+v, want applied pinned unresolved", resp.Rows)
		}
		if resp.Rows[0].Candidate.Matched {
			t.Errorf("candidate matched = true via disabled instance row %d", disabledEpisode)
		}
		snap := readQueueRowSnapshot(t, e.db, id)
		if snap.matchedID.Valid {
			t.Errorf("matched = %+v, want NULL (disabled instance excluded)", snap.matchedID)
		}
		if snap.confidence.String != "unmatched" {
			t.Errorf("confidence = %q, want unmatched", snap.confidence.String)
		}
		if !snap.overrideSeries.Valid || snap.overrideSeries.Int64 != seriesID {
			t.Errorf("override_series_id = %+v, want pinned %d", snap.overrideSeries, seriesID)
		}
	})
}

func TestReprocessRowChangedSkip(t *testing.T) {
	t.Run("reprocess", func(t *testing.T) {
		e := newReprocessEnv(t)
		movie := e.addMovie(t, e.radarrID, "Film", 2020)
		id := e.seedQueue(t, seedQueueSpec{
			identity: identityNotInLibrary("Film", 2020, "movie", nil, nil, false),
		})
		before := readQueueRowSnapshot(t, e.db, id)
		blockQueueUpdates(t, e.db, id)
		resp := postReprocess(t, e.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, movie))
		if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkSkipped ||
			resp.Rows[0].Code != "row_changed" || resp.Rows[0].Reason != rowChangedReason {
			t.Fatalf("rows = %+v, want skipped row_changed", resp.Rows)
		}
		if after := readQueueRowSnapshot(t, e.db, id); after != before {
			t.Errorf("row_changed wrote the row: before %+v after %+v", before, after)
		}
	})

	t.Run("clear", func(t *testing.T) {
		e := newReprocessEnv(t)
		movie := e.addMovie(t, e.radarrID, "Film", 2020)
		id := e.seedQueue(t, seedQueueSpec{
			identity: identityNotInLibrary("Film", 2020, "movie", nil, nil, false),
		})
		if resp := postReprocess(t, e.harness, fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, id, movie)); resp.Rows[0].Outcome != bulkApplied {
			t.Fatalf("seed manual rows = %+v", resp.Rows)
		}
		before := readQueueRowSnapshot(t, e.db, id)
		blockQueueUpdates(t, e.db, id)
		rec := e.postJSON(t, "/api/library-import/bulk/clear-overrides", fmt.Sprintf(`{"ids":[%d]}`, id))
		if rec.Code != http.StatusOK {
			t.Fatalf("clear = %d, body %s", rec.Code, rec.Body.String())
		}
		var cleared bulkResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &cleared); err != nil {
			t.Fatalf("decode clear: %v", err)
		}
		if len(cleared.Results) != 1 || cleared.Results[0].Outcome != bulkSkipped ||
			cleared.Results[0].Code != "row_changed" || cleared.Results[0].Reason != rowChangedReason {
			t.Fatalf("clear results = %+v, want skipped row_changed", cleared.Results)
		}
		if after := readQueueRowSnapshot(t, e.db, id); after != before {
			t.Errorf("clear row_changed wrote the row: before %+v after %+v", before, after)
		}
	})
}

// TestSearchMatchTitlesRoute also covers the route's disabled-instance read
// through the store-backed search tests; this shim keeps the targeted test name
// available for the P3 command.
func TestSearchMatchTitlesRoute(t *testing.T) {
	env := newReprocessEnv(t)
	env.addMovie(t, env.radarrID, "Unique Title", 2020)
	rec := env.request(http.MethodGet, "/api/library-import/search-titles?q=Unique")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET search titles = %d, body %s", rec.Code, rec.Body.String())
	}
}

// TestMatchSeasonsRoutes / TestMatchEpisodesRoutes keep the plan's targeted
// test-name filters available; the full route matrix lives above.
func TestMatchSeasonsRoutes(t *testing.T) {
	env := newReprocessEnv(t)
	rec := env.request(http.MethodGet, "/api/library-import/series/123/seasons")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET seasons = %d, body %s", rec.Code, rec.Body.String())
	}
}

func TestMatchEpisodesRoutes(t *testing.T) {
	env := newReprocessEnv(t)
	rec := env.request(http.MethodGet, "/api/library-import/series/123/seasons/1/episodes")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET episodes = %d, body %s", rec.Code, rec.Body.String())
	}
}
