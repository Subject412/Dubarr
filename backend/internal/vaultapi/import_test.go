package vaultapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/naming"
	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

const importDefaultProbeJSON = `{
  "streams": [
    {"index":0,"codec_type":"video","codec_name":"h264","avg_frame_rate":"25/1"},
    {"index":1,"codec_type":"audio","codec_name":"eac3","channels":6,"channel_layout":"5.1",
     "bit_rate":"768000","sample_rate":"48000","duration":"123.45"}
  ],
  "format": {"format_name":"matroska","duration":"123.456"}
}`

const importNullableProbeJSON = `{
  "streams": [
    {"index":0,"codec_type":"audio","codec_name":"aac","channels":1,"channel_layout":"mono"}
  ],
  "format": {"format_name":"matroska","duration":"10.5"}
}`

const importNoVideoTwoAudioProbeJSON = `{
  "streams": [
    {"index":0,"codec_type":"audio","codec_name":"eac3","channels":2,"channel_layout":"stereo"},
    {"index":1,"codec_type":"audio","codec_name":"aac","channels":2,"channel_layout":"stereo"}
  ],
  "format": {"format_name":"matroska","duration":"10"}
}`

const importNoAudioProbeJSON = `{
  "streams": [
    {"index":0,"codec_type":"video","codec_name":"h264","avg_frame_rate":"25/1"}
  ],
  "format": {"format_name":"matroska","duration":"10"}
}`

type importHarness struct {
	t        *testing.T
	svc      *Service
	mux      *http.ServeMux
	db       *store.Store
	vaultDir string
}

func importProber(run func(context.Context, string, ...string) ([]byte, error)) *probe.Prober {
	return probe.New(probe.Dependencies{
		LookPath: func(string) (string, error) { return "/bin/fake-ffprobe", nil },
		Run:      run,
	})
}

func newImportHarness(t *testing.T) *importHarness {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ss := settings.New(st.DB)
	if err := ss.Seed(context.Background(), t.TempDir()); err != nil {
		t.Fatalf("settings.Seed: %v", err)
	}
	vaultDir := filepath.Join(t.TempDir(), "vault")
	if err := os.MkdirAll(vaultDir, 0o755); err != nil {
		t.Fatalf("mkdir vault: %v", err)
	}
	mux := http.NewServeMux()
	svc := RegisterRoutes(mux, Dependencies{
		DB: st.DB,
		RequireAdmin: func(h http.Handler) http.Handler {
			return h
		},
		Prober: importProber(func(context.Context, string, ...string) ([]byte, error) {
			return []byte(importDefaultProbeJSON), nil
		}),
	})
	h := &importHarness{t: t, svc: svc, mux: mux, db: st, vaultDir: vaultDir}
	h.setVaultDir(vaultDir)
	return h
}

func (h *importHarness) setVaultDir(dir string) {
	h.t.Helper()
	raw, err := json.Marshal(settings.StoragePaths{VaultDir: dir})
	if err != nil {
		h.t.Fatalf("marshal storage paths: %v", err)
	}
	ss := settings.New(h.db.DB)
	if err := ss.Set(context.Background(), settings.KeyStoragePaths, raw); err != nil {
		h.t.Fatalf("set storage.paths: %v", err)
	}
}

func (h *importHarness) useProbeFunc(fn func(context.Context, string, ...string) ([]byte, error)) {
	h.svc.prober = importProber(fn)
}

func (h *importHarness) useProbeJSON(body string) {
	h.useProbeFunc(func(context.Context, string, ...string) ([]byte, error) {
		return []byte(body), nil
	})
}

func (h *importHarness) request(method, path string, body any) *httptest.ResponseRecorder {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			h.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest(method, path, reader))
	return rec
}

type importConflictTestBody struct {
	Code  string `json:"code"`
	Error string `json:"error"`
}

func (h *importHarness) status() importStatusResponse {
	h.t.Helper()
	rec := h.request("GET", "/api/vault/import/status", nil)
	if rec.Code != http.StatusOK {
		h.t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var out importStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		h.t.Fatalf("decode status: %v", err)
	}
	return out
}

func (h *importHarness) scan(overrides []importOverride) importScanResponse {
	h.t.Helper()
	rec := h.request("POST", "/api/vault/import/scan", importScanRequest{Overrides: overrides})
	if rec.Code != http.StatusOK {
		h.t.Fatalf("scan = %d: %s", rec.Code, rec.Body.String())
	}
	var out importScanResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		h.t.Fatalf("decode scan: %v", err)
	}
	return out
}

func (h *importHarness) applyRows(rows []importApplyRow) importApplyResponse {
	h.t.Helper()
	rec := h.request("POST", "/api/vault/import/apply", importApplyRequest{Rows: rows})
	if rec.Code != http.StatusOK {
		h.t.Fatalf("apply = %d: %s", rec.Code, rec.Body.String())
	}
	var out importApplyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		h.t.Fatalf("decode apply: %v", err)
	}
	return out
}

func (h *importHarness) writeVaultFile(rel, content string) (int64, int64) {
	h.t.Helper()
	full := filepath.Join(h.vaultDir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		h.t.Fatalf("mkdir for %s: %v", rel, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		h.t.Fatalf("write %s: %v", rel, err)
	}
	return importFileStats(h.t, full)
}

func importFileStats(t *testing.T, full string) (int64, int64) {
	t.Helper()
	info, err := os.Lstat(full)
	if err != nil {
		t.Fatalf("lstat %s: %v", full, err)
	}
	return info.Size(), info.ModTime().UnixNano()
}

func findImportRow(rows []importRow, path string) (importRow, bool) {
	for _, row := range rows {
		if row.Path == path {
			return row, true
		}
	}
	return importRow{}, false
}

type testImportCacheRow struct {
	instanceID  int64
	mediaType   string
	seriesID    int64
	tmdbID      int64
	tvdbID      int64
	imdbID      string
	title       string
	origLang    string
	year        int
	season      *int
	episode     *int
	mediaFolder string
	targetFile  string
	rootFolder  string
	lastSeenAt  string
}

func testImportID(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func testImportStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func testImportInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func testImportOptInt(p *int) any {
	if p == nil {
		return nil
	}
	return *p
}

func (h *importHarness) insertInstance(name, kind string, enabled bool) int64 {
	h.t.Helper()
	res, err := h.db.DB.ExecContext(context.Background(),
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, ?, 'http://arr.invalid', x'00', '0000', ?)`, name, kind, enabled)
	if err != nil {
		h.t.Fatalf("insert arr instance %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		h.t.Fatalf("arr instance id: %v", err)
	}
	return id
}

func (h *importHarness) insertCache(row testImportCacheRow) int64 {
	h.t.Helper()
	ctx := context.Background()
	var next int64
	if err := h.db.DB.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(external_item_id), 0) + 1 FROM arr_library_cache
		  WHERE arr_instance_id = ? AND media_type = ?`,
		row.instanceID, row.mediaType).Scan(&next); err != nil {
		h.t.Fatalf("next external item id: %v", err)
	}
	res, err := h.db.DB.ExecContext(ctx, `
		INSERT INTO arr_library_cache
		    (arr_instance_id, media_type, external_item_id, series_id, tmdb_id, tvdb_id,
		     imdb_id, title, original_language_iso2, year, season_number, episode_number,
		     media_folder_path, target_file_path, root_folder_path, last_seen_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		row.instanceID, row.mediaType, next, testImportID(row.seriesID),
		testImportID(row.tmdbID), testImportID(row.tvdbID),
		testImportStr(row.imdbID), row.title, testImportStr(row.origLang),
		testImportInt(row.year), testImportOptInt(row.season), testImportOptInt(row.episode),
		testImportStr(row.mediaFolder), testImportStr(row.targetFile),
		testImportStr(row.rootFolder), testImportStr(row.lastSeenAt))
	if err != nil {
		h.t.Fatalf("insert cache row %s: %v", row.title, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		h.t.Fatalf("cache row id: %v", err)
	}
	return id
}

// seedArrWithMovie adds an enabled connection and one movie mirror row so all
// preconditions are met.
func (h *importHarness) seedArrWithMovie(tmdbID int64, title string) int64 {
	h.t.Helper()
	inst := h.insertInstance("Radarr", "radarr", true)
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: tmdbID,
		title: title, year: 2000, origLang: "en",
		rootFolder: "/media/movies", mediaFolder: "/media/" + title,
		targetFile: "/media/" + title + "/source.mkv",
	})
	return inst
}

func (h *importHarness) seedVaultMedia(m store.VaultMediaRecord) int64 {
	h.t.Helper()
	id, err := h.db.EnsureVaultMedia(context.Background(), m)
	if err != nil {
		h.t.Fatalf("EnsureVaultMedia: %v", err)
	}
	return id
}

func (h *importHarness) recordTrack(rec store.VaultTrackRecord) int64 {
	h.t.Helper()
	id, err := h.db.RecordVaultTrack(context.Background(), rec)
	if err != nil {
		h.t.Fatalf("RecordVaultTrack: %v", err)
	}
	return id
}

func (h *importHarness) createSet(rec store.VaultSetCreate) int64 {
	h.t.Helper()
	set, err := h.db.CreateVaultSet(context.Background(), rec)
	if err != nil {
		h.t.Fatalf("CreateVaultSet: %v", err)
	}
	return set.ID
}

func (h *importHarness) countTable(table string) int {
	h.t.Helper()
	var n int
	if err := h.db.DB.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM `+table).Scan(&n); err != nil {
		h.t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func intPtrForTest(v int) *int { return &v }

func TestVaultImportAdminWrapping(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	routes := []struct {
		method string
		path   string
	}{
		{"GET", "/api/vault/import/status"},
		{"POST", "/api/vault/import/scan"},
		{"GET", "/api/vault/import/search-titles?q=a"},
		{"POST", "/api/vault/import/apply"},
	}

	guardCalls := 0
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{
		DB: st.DB,
		RequireAdmin: func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				guardCalls++
				if r.Header.Get("X-Admin") != "ok" {
					writeError(w, http.StatusUnauthorized, "admin required")
					return
				}
				next.ServeHTTP(w, r)
			})
		},
		Prober: importProber(func(context.Context, string, ...string) ([]byte, error) {
			return []byte(importDefaultProbeJSON), nil
		}),
	})

	for _, route := range routes {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(route.method, route.path, nil))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s without admin = %d, want 401", route.method, route.path, rec.Code)
		}
		req := httptest.NewRequest(route.method, route.path, nil)
		req.Header.Set("X-Admin", "ok")
		rec = httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusServiceUnavailable {
			t.Errorf("%s %s with admin = %d: %s", route.method, route.path, rec.Code, rec.Body.String())
		}
	}
	if guardCalls < len(routes) {
		t.Errorf("admin guard calls = %d, want at least %d", guardCalls, len(routes))
	}

	nilMux := http.NewServeMux()
	RegisterRoutes(nilMux, Dependencies{DB: st.DB})
	for _, route := range routes {
		rec := httptest.NewRecorder()
		nilMux.ServeHTTP(rec, httptest.NewRequest(route.method, route.path, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s %s with nil RequireAdmin = %d, want 503", route.method, route.path, rec.Code)
		}
	}
}

func TestVaultImportPreconditionsAndStatus(t *testing.T) {
	t.Run("no connections nor cache blocks with arr_not_configured", func(t *testing.T) {
		h := newImportHarness(t)
		resolvedRoot, _ := filepath.EvalSymlinks(h.vaultDir)
		st := h.status()
		if st.Ready || len(st.Reasons) != 2 ||
			st.Reasons[0].Code != importReasonArrNotConfigured ||
			st.Reasons[1].Code != importReasonLibraryNotSynced {
			t.Fatalf("status = %+v, want arr_not_configured then library_not_synced", st)
		}
		if st.VaultRoot != resolvedRoot {
			t.Errorf("vault_root = %q, want resolved %q", st.VaultRoot, resolvedRoot)
		}
		if st.Reasons[0].Link != "settings-connections" || st.Reasons[1].Link != "library-refresh" {
			t.Errorf("links = %+v", st.Reasons)
		}
		if st.Reasons[0].Message == "" || st.Reasons[1].Message == "" {
			t.Errorf("messages empty: %+v", st.Reasons)
		}

		for _, tc := range []struct {
			method string
			path   string
			body   any
		}{
			{"POST", "/api/vault/import/scan", importScanRequest{}},
			{"POST", "/api/vault/import/apply", importApplyRequest{}},
		} {
			rec := h.request(tc.method, tc.path, tc.body)
			if rec.Code != http.StatusConflict {
				t.Fatalf("%s = %d, want 409: %s", tc.path, rec.Code, rec.Body.String())
			}
			var body importConflictTestBody
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("decode conflict: %v", err)
			}
			if body.Code != st.Reasons[0].Code || body.Error != st.Reasons[0].Message {
				t.Errorf("%s conflict = %+v, want first status reason %+v", tc.path, body, st.Reasons[0])
			}
		}
	})

	t.Run("enabled connection without cache blocks with library_not_synced", func(t *testing.T) {
		h := newImportHarness(t)
		h.insertInstance("Radarr", "radarr", true)
		st := h.status()
		if st.Ready || len(st.Reasons) != 1 || st.Reasons[0].Code != importReasonLibraryNotSynced {
			t.Fatalf("status = %+v, want only library_not_synced", st)
		}
		rec := h.request("POST", "/api/vault/import/scan", importScanRequest{})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), importReasonLibraryNotSynced) {
			t.Fatalf("scan = %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("disabled connection does not count", func(t *testing.T) {
		h := newImportHarness(t)
		inst := h.insertInstance("Removed", "radarr", false)
		h.insertCache(testImportCacheRow{instanceID: inst, mediaType: "movie", tmdbID: 1, title: "Cached"})
		st := h.status()
		if st.Ready || len(st.Reasons) != 1 || st.Reasons[0].Code != importReasonArrNotConfigured {
			t.Fatalf("status = %+v, want arr_not_configured", st)
		}
	})

	t.Run("failed last sync with cached rows stays ready", func(t *testing.T) {
		h := newImportHarness(t)
		inst := h.seedArrWithMovie(1, "Ready")
		if _, err := h.db.DB.ExecContext(context.Background(),
			`UPDATE arr_instances SET last_sync_ok = 0, last_sync_error = 'arr timed out' WHERE id = ?`,
			inst); err != nil {
			t.Fatalf("mark failed sync: %v", err)
		}
		st := h.status()
		if !st.Ready || len(st.Reasons) != 0 {
			t.Fatalf("status = %+v, want ready", st)
		}
		// scan and apply must not be refused by a failed last sync.
		scan := h.scan(nil)
		if len(scan.Rows) != 0 {
			t.Errorf("empty vault scan rows = %+v", scan.Rows)
		}
		resp := h.applyRows(nil)
		if resp.Imported != 0 || resp.Failed != 0 || len(resp.Results) != 0 {
			t.Errorf("empty apply = %+v", resp)
		}
	})

	t.Run("vault root unconfigured or missing blocks", func(t *testing.T) {
		h := newImportHarness(t)
		h.seedArrWithMovie(1, "Ready")
		h.setVaultDir("")
		st := h.status()
		if st.Ready || len(st.Reasons) != 1 || st.Reasons[0].Code != importReasonVaultNotConfigured {
			t.Fatalf("unset vault status = %+v", st)
		}
		if st.VaultRoot != "" {
			t.Errorf("vault_root = %q, want empty", st.VaultRoot)
		}
		for _, tc := range []struct {
			path string
			body any
		}{
			{"/api/vault/import/scan", importScanRequest{}},
			{"/api/vault/import/apply", importApplyRequest{}},
		} {
			rec := h.request("POST", tc.path, tc.body)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), importReasonVaultNotConfigured) {
				t.Fatalf("%s = %d: %s", tc.path, rec.Code, rec.Body.String())
			}
		}

		missing := filepath.Join(t.TempDir(), "missing-vault")
		h.setVaultDir(missing)
		st = h.status()
		if st.Ready || len(st.Reasons) != 1 || st.Reasons[0].Code != importReasonVaultNotConfigured {
			t.Fatalf("missing vault status = %+v", st)
		}
		if st.VaultRoot != missing {
			t.Errorf("missing vault_root = %q, want configured %q", st.VaultRoot, missing)
		}
		rec := h.request("POST", "/api/vault/import/scan", importScanRequest{})
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), importReasonVaultNotConfigured) {
			t.Fatalf("missing vault scan = %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("vault root symlink is displayed resolved", func(t *testing.T) {
		h := newImportHarness(t)
		h.seedArrWithMovie(1, "Ready")
		actual := filepath.Join(t.TempDir(), "actual-vault")
		if err := os.MkdirAll(actual, 0o755); err != nil {
			t.Fatalf("mkdir actual: %v", err)
		}
		link := filepath.Join(t.TempDir(), "vault-link")
		if err := os.Symlink(actual, link); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		h.setVaultDir(link)
		want, _ := filepath.EvalSymlinks(actual)
		st := h.status()
		if !st.Ready || st.VaultRoot != want {
			t.Fatalf("status = %+v, want ready with vault_root %q", st, want)
		}
	})
}

func TestVaultImportSearchTitles(t *testing.T) {
	h := newImportHarness(t)
	inst := h.insertInstance("Radarr", "radarr", true)
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 329865, imdbID: "tt2543164",
		title: "Arrival", year: 2016,
	})
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 808, title: "Shrek", year: 2001,
	})
	s1, e1 := 1, 1
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "episode", seriesID: 3, tvdbID: 81189,
		title: "The Office", year: 2005, season: &s1, episode: &e1,
		imdbID: "tt0386676",
	})
	disabled := h.insertInstance("Disabled", "sonarr", false)
	h.insertCache(testImportCacheRow{
		instanceID: disabled, mediaType: "episode", seriesID: 9, tvdbID: 999,
		title: "Hidden Show", season: &s1, episode: &e1,
	})

	rec := h.request("GET", "/api/vault/import/search-titles?q=arr", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("search = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode search: %v", err)
	}
	// The search does not require vault/arr readiness; it only reads the mirror.
	if len(body.Items) != 1 || body.Items[0]["title"] != "Arrival" {
		t.Fatalf("search arr = %+v", body.Items)
	}
	for _, key := range []string{"media_type", "tmdb_id", "tvdb_id", "series_id", "title", "year", "imdb_id"} {
		if _, ok := body.Items[0][key]; !ok {
			t.Errorf("search item missing payload key %q: %+v", key, body.Items[0])
		}
	}
	if body.Items[0]["media_type"] != "movie" || body.Items[0]["tmdb_id"] != float64(329865) ||
		body.Items[0]["imdb_id"] != "tt2543164" || body.Items[0]["year"] != float64(2016) {
		t.Errorf("search item = %+v", body.Items[0])
	}

	rec = h.request("GET", "/api/vault/import/search-titles?q=", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("blank search = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode blank search: %v", err)
	}
	if len(body.Items) != 3 || body.Items[0]["title"] != "Arrival" ||
		body.Items[1]["title"] != "Shrek" || body.Items[2]["title"] != "The Office" ||
		body.Items[2]["media_type"] != "series" || body.Items[2]["series_id"] != float64(3) ||
		body.Items[2]["tvdb_id"] != float64(81189) {
		t.Errorf("blank search = %+v", body.Items)
	}

	rec = h.request("GET", "/api/vault/import/search-titles?q=no-such", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("no-match search = %d: %s", rec.Code, rec.Body.String())
	}

	// Mirror-only picker works even when the vault setup is not ready.
	h2 := newImportHarness(t)
	h2.setVaultDir("")
	rec = h2.request("GET", "/api/vault/import/search-titles?q=", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"items":[]`) {
		t.Errorf("unready mirror search = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestVaultImportScanFilteringAndUnimportable(t *testing.T) {
	h := newImportHarness(t)
	h.seedArrWithMovie(100, "Ready")

	statsTop := h.mustWriteVaultFile("top.mka", "top-bytes")
	statsNested := h.mustWriteVaultFile("nested/also.mka", "nested-bytes")
	h.mustWriteVaultFile(".hidden.mka", "hidden-file")
	h.mustWriteVaultFile(".trash/old.mka", "trash-file")
	h.mustWriteVaultFile("sub/.trash/old.mka", "nested-trash")
	h.mustWriteVaultFile("sub/.hidden/secret.mka", "nested-hidden")
	h.mustWriteVaultFile("ok.txt", "not audio")
	h.mustWriteVaultFile("upper.MKA", "uppercase suffix")
	if err := os.MkdirAll(filepath.Join(h.vaultDir, "dir.mka"), 0o755); err != nil {
		t.Fatalf("mkdir dir.mka: %v", err)
	}
	outside := filepath.Join(t.TempDir(), "outside.mka")
	if err := os.WriteFile(outside, []byte("outside-bytes"), 0o644); err != nil {
		t.Fatalf("write outside: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(h.vaultDir, "link.mka")); err != nil {
		t.Fatalf("symlink file: %v", err)
	}
	if err := os.Symlink(outside, filepath.Join(h.vaultDir, "nested", "link.mka")); err != nil {
		t.Fatalf("symlink nested: %v", err)
	}
	outsideDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outsideDir, "escaped.mka"), []byte("escaped"), 0o644); err != nil {
		t.Fatalf("write outside dir: %v", err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(h.vaultDir, "linkdir")); err != nil {
		t.Fatalf("symlink dir: %v", err)
	}

	resp := h.scan(nil)
	if len(resp.Rows) != 2 {
		t.Fatalf("rows = %+v, want exactly nested/also.mka and top.mka", resp.Rows)
	}
	gotPaths := []string{resp.Rows[0].Path, resp.Rows[1].Path}
	wantPaths := []string{"nested/also.mka", "top.mka"}
	if gotPaths[0] != wantPaths[0] || gotPaths[1] != wantPaths[1] {
		t.Errorf("paths = %v, want %v", gotPaths, wantPaths)
	}
	for i, wantStats := range [][2]int64{statsNested, statsTop} {
		row := resp.Rows[i]
		if row.Status != importRowUnimportable || row.Selectable || row.Recommended ||
			row.Parsed != nil || row.VaultMedia != nil || row.Reason == "" {
			t.Errorf("unimportable row = %+v", row)
		}
		if !strings.Contains(row.Reason, ".mka") {
			t.Errorf("reason %q does not name the parser refusal", row.Reason)
		}
		if row.Size != wantStats[0] || row.MtimeNS != wantStats[1] {
			t.Errorf("row stats = (%d,%d), want (%d,%d)", row.Size, row.MtimeNS, wantStats[0], wantStats[1])
		}
	}
}

func (h *importHarness) mustWriteVaultFile(rel, content string) [2]int64 {
	h.t.Helper()
	size, mtime := h.writeVaultFile(rel, content)
	return [2]int64{size, mtime}
}

func TestVaultImportScanMatchingOrphansAndFlags(t *testing.T) {
	h := newImportHarness(t)
	inst := h.insertInstance("Mixed", "radarr", true)
	s1, e2 := 1, 2
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 100, imdbID: "tt1000001",
		title: "Matched Movie", year: 2001, origLang: "en",
		rootFolder: "/media/movies", mediaFolder: "/media/movies/Matched Movie (2001)",
		targetFile: "/media/movies/Matched Movie (2001)/source.mkv",
	})
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "episode", seriesID: 7, tvdbID: 200, imdbID: "tt2000002",
		title: "Matched Show", year: 2010, origLang: "pl", season: &s1, episode: &e2,
		rootFolder: "/media/tv", mediaFolder: "/media/tv/Matched Show",
		targetFile: "/media/tv/Matched Show/Season 01/S01E02.mkv",
	})
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 101, imdbID: "tt1000010",
		title: "Fallback Movie", year: 2005, origLang: "en",
		rootFolder: "", mediaFolder: "/other/Fallback Movie (2005)",
		targetFile: "/other/Fallback Movie (2005)/source.mkv",
	})

	matchedMovie := "movies/Matched Movie (2001) [tmdb-100] [imdb-tt1000001] [Dubbing] [Archival].en.mka"
	matchedEpisode := "tv/Matched Show - S01E02 [tvdb-200] [imdb-tt2000002] [Lektor] [Reference].pl.mka"
	orphanMovie := "orphans/Orphan Film (1999) [tmdb-999] [imdb-tt9999999] [Standard] [Archival].pl.mka"
	orphanSeries := "orphans/Orphan Show - S02E03 [tvdb-777] [imdb-tt7777777] [Original] [Reference].de.mka"
	fallback := "fallback/Fallback Movie (2005) [tmdb-101] [imdb-tt1000010] [Standard] [Archival].en.mka"
	for _, rel := range []string{matchedMovie, matchedEpisode, orphanMovie, orphanSeries, fallback} {
		h.writeVaultFile(rel, "bytes-"+rel)
	}

	resp := h.scan(nil)
	if len(resp.Rows) != 5 {
		t.Fatalf("rows = %d, want 5: %+v", len(resp.Rows), resp.Rows)
	}

	row, _ := findImportRow(resp.Rows, matchedMovie)
	if row.Status != importRowMatched || !row.Selectable || !row.Recommended ||
		row.Warning != "" || row.Reason != "" || row.Parsed == nil || row.VaultMedia == nil {
		t.Errorf("matched movie row = %+v", row)
	}
	if row.Parsed.MediaType != "movie" || row.Parsed.Title != "Matched Movie" ||
		row.Parsed.Year != 2001 || row.Parsed.TMDBID != 100 || row.Parsed.IMDBID != "tt1000001" ||
		row.Parsed.Variant != "dubbing" || row.Parsed.Role != "archival" ||
		row.Parsed.LangISO2 != "en" || row.Parsed.Season != nil || row.Parsed.Episode != nil {
		t.Errorf("matched movie parsed = %+v", row.Parsed)
	}
	if row.VaultMedia.MediaType != "movie" || row.VaultMedia.Title != "Matched Movie" ||
		row.VaultMedia.Year != 2001 || row.VaultMedia.TMDBID != 100 || row.VaultMedia.TVDBID != 0 ||
		row.VaultMedia.IMDBID != "tt1000001" || row.VaultMedia.OriginalLanguageISO2 != "en" ||
		row.VaultMedia.VaultFolderPath != "movies/Matched Movie (2001)" {
		t.Errorf("matched movie vault_media = %+v", row.VaultMedia)
	}

	row, _ = findImportRow(resp.Rows, matchedEpisode)
	if row.Status != importRowMatched || !row.Selectable || !row.Recommended ||
		row.Parsed == nil || row.Parsed.Season == nil || *row.Parsed.Season != 1 ||
		row.Parsed.Episode == nil || *row.Parsed.Episode != 2 {
		t.Errorf("matched episode row = %+v", row)
	}
	if row.VaultMedia == nil || row.VaultMedia.MediaType != "series" || row.VaultMedia.Title != "Matched Show" ||
		row.VaultMedia.Year != 2010 || row.VaultMedia.TVDBID != 200 || row.VaultMedia.TMDBID != 0 ||
		row.VaultMedia.IMDBID != "tt2000002" || row.VaultMedia.OriginalLanguageISO2 != "pl" ||
		row.VaultMedia.VaultFolderPath != "tv/Matched Show" {
		t.Errorf("matched episode vault_media = %+v", row.VaultMedia)
	}

	row, _ = findImportRow(resp.Rows, orphanMovie)
	if row.Status != importRowNotInMirror || !row.Selectable || row.Recommended ||
		row.Warning != "" || row.VaultMedia == nil {
		t.Errorf("orphan movie row = %+v", row)
	}
	if row.VaultMedia.MediaType != "movie" || row.VaultMedia.Title != "Orphan Film" ||
		row.VaultMedia.Year != 1999 || row.VaultMedia.TMDBID != 999 || row.VaultMedia.TVDBID != 0 ||
		row.VaultMedia.IMDBID != "tt9999999" || row.VaultMedia.OriginalLanguageISO2 != "" ||
		row.VaultMedia.VaultFolderPath != "orphans" {
		t.Errorf("orphan movie vault_media = %+v", row.VaultMedia)
	}

	row, _ = findImportRow(resp.Rows, orphanSeries)
	if row.Status != importRowNotInMirror || !row.Selectable || row.Recommended || row.VaultMedia == nil {
		t.Errorf("orphan series row = %+v", row)
	}
	if row.Parsed == nil || row.Parsed.Season == nil || *row.Parsed.Season != 2 ||
		row.Parsed.Episode == nil || *row.Parsed.Episode != 3 {
		t.Errorf("orphan series parsed = %+v", row.Parsed)
	}
	if row.VaultMedia.MediaType != "series" || row.VaultMedia.Title != "Orphan Show" ||
		row.VaultMedia.Year != 0 || row.VaultMedia.TVDBID != 777 || row.VaultMedia.TMDBID != 0 ||
		row.VaultMedia.IMDBID != "tt7777777" || row.VaultMedia.OriginalLanguageISO2 != "" ||
		row.VaultMedia.VaultFolderPath != "orphans" {
		t.Errorf("orphan series vault_media = %+v", row.VaultMedia)
	}

	row, _ = findImportRow(resp.Rows, fallback)
	if row.Status != importRowMatched || !row.Selectable || !row.Recommended || row.VaultMedia == nil {
		t.Errorf("fallback row = %+v", row)
	}
	if row.VaultMedia.VaultFolderPath != "fallback" {
		t.Errorf("fallback folder = %q, want file's relative folder", row.VaultMedia.VaultFolderPath)
	}
}

func TestVaultImportScanManualOverrides(t *testing.T) {
	h := newImportHarness(t)
	inst := h.insertInstance("Radarr", "radarr", true)
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 500, imdbID: "tt5000005",
		title: "Picked Movie", year: 2020, origLang: "en",
		rootFolder: "/media/movies", mediaFolder: "/media/movies/Picked Movie (2020)",
		targetFile: "/media/movies/Picked Movie (2020)/source.mkv",
	})
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 100, imdbID: "tt1000001",
		title: "Same Movie", year: 2001, origLang: "en",
		rootFolder: "/media/movies", mediaFolder: "/media/movies/Same Movie (2001)",
		targetFile: "/media/movies/Same Movie (2001)/source.mkv",
	})
	s9, e9 := 9, 9
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "episode", seriesID: 4, tvdbID: 200, imdbID: "tt2000002",
		title: "Picked Show", year: 2010, origLang: "pl", season: &s9, episode: &e9,
		rootFolder: "/media/tv", mediaFolder: "/media/tv/Picked Show",
		targetFile: "/media/tv/Picked Show/Season 09/S09E09.mkv",
	})

	disagree := "inbox/Old Movie (1998) [tmdb-999] [Dubbing] [Archival].pl.mka"
	same := "inbox/Same Movie (2001) [tmdb-100] [imdb-tt1000001] [Dubbing] [Archival].en.mka"
	series := "inbox/Series - S02E03 [tvdb-777] [Lektor] [Reference].pl.mka"
	unknown := "inbox/Unknown (2001) [tmdb-404] [Standard] [Archival].en.mka"
	wrongKind := "inbox/Kind (2001) [tmdb-500] [Standard] [Archival].en.mka"
	unparseable := "inbox/Unparseable.mka"
	dupeA := "dupes/a/Dupe (2004) [tmdb-103] [Dubbing] [Archival].pl.mka"
	dupeB := "dupes/b/Dupe (2004) [tmdb-103] [Dubbing] [Archival].pl.mka"
	for _, rel := range []string{disagree, same, series, unknown, wrongKind, unparseable, dupeA, dupeB} {
		h.writeVaultFile(rel, "bytes-"+rel)
	}

	// dupeA is overridden to a different mirror identity (movie 100) than the
	// other file in its directory (orphan tmdb 103), so the override resolves
	// the duplicate conflict.
	resp := h.scan([]importOverride{
		{Path: disagree, MediaType: "movie", TMDBID: 500},
		{Path: same, MediaType: "movie", TMDBID: 100},
		{Path: series, MediaType: "series", TVDBID: 200},
		{Path: unknown, MediaType: "movie", TMDBID: 404},
		{Path: wrongKind, MediaType: "series", TVDBID: 200},
		{Path: unparseable, MediaType: "movie", TMDBID: 500},
		{Path: dupeA, MediaType: "movie", TMDBID: 100},
	})

	row, _ := findImportRow(resp.Rows, disagree)
	if row.Status != importRowManual || row.Warning != importWarningFilenameDisagrees ||
		!row.Selectable || row.Recommended || row.Reason != "" || row.VaultMedia == nil {
		t.Errorf("disagree manual row = %+v", row)
	}
	if row.Parsed == nil || row.Parsed.Title != "Old Movie" || row.Parsed.TMDBID != 999 ||
		row.Parsed.Variant != "dubbing" || row.Parsed.Role != "archival" ||
		row.Parsed.LangISO2 != "pl" {
		t.Errorf("manual row parsed must stay from filename: %+v", row.Parsed)
	}
	if row.VaultMedia.Title != "Picked Movie" || row.VaultMedia.TMDBID != 500 ||
		row.VaultMedia.VaultFolderPath != "movies/Picked Movie (2020)" {
		t.Errorf("manual vault_media = %+v", row.VaultMedia)
	}

	row, _ = findImportRow(resp.Rows, same)
	if row.Status != importRowManual || row.Warning != "" || !row.Selectable || row.Recommended {
		t.Errorf("same-identity manual row = %+v", row)
	}

	row, _ = findImportRow(resp.Rows, series)
	if row.Status != importRowManual || row.Warning != importWarningFilenameDisagrees ||
		!row.Selectable || row.Recommended || row.VaultMedia == nil {
		t.Errorf("manual series row = %+v", row)
	}
	if row.Parsed == nil || row.Parsed.Season == nil || *row.Parsed.Season != 2 ||
		row.Parsed.Episode == nil || *row.Parsed.Episode != 3 ||
		row.Parsed.Variant != "lektor" || row.Parsed.Role != "reference" ||
		row.Parsed.LangISO2 != "pl" {
		t.Errorf("manual series filename fields changed: %+v", row.Parsed)
	}
	if row.VaultMedia.MediaType != "series" || row.VaultMedia.Title != "Picked Show" ||
		row.VaultMedia.TVDBID != 200 || row.VaultMedia.VaultFolderPath != "tv/Picked Show" {
		t.Errorf("manual series vault_media = %+v", row.VaultMedia)
	}

	row, _ = findImportRow(resp.Rows, unknown)
	if row.Status != importRowManual || row.Reason != importReasonMatchNotFound ||
		row.Warning != importWarningFilenameDisagrees || row.Selectable || row.Recommended ||
		row.VaultMedia != nil {
		t.Errorf("unknown override row = %+v", row)
	}

	row, _ = findImportRow(resp.Rows, wrongKind)
	if row.Status != importRowManual || row.Reason != importReasonMediaTypeMismatch ||
		row.Warning != importWarningFilenameDisagrees || row.Selectable || row.Recommended ||
		row.VaultMedia != nil {
		t.Errorf("wrong-kind override row = %+v", row)
	}

	row, _ = findImportRow(resp.Rows, unparseable)
	if row.Status != importRowUnimportable || row.Parsed != nil || row.VaultMedia != nil ||
		row.Selectable || row.Recommended || row.Reason == "" {
		t.Errorf("override on unparseable row = %+v", row)
	}

	// The override changed one duplicate's identity, so neither is a conflict.
	rowA, _ := findImportRow(resp.Rows, dupeA)
	rowB, _ := findImportRow(resp.Rows, dupeB)
	if rowA.Status != importRowManual || !rowA.Selectable || rowA.Warning != importWarningFilenameDisagrees {
		t.Errorf("resolved duplicate override row = %+v", rowA)
	}
	if rowB.Status != importRowNotInMirror || !rowB.Selectable || rowB.Recommended {
		t.Errorf("other duplicate row after override = %+v", rowB)
	}
}

func TestVaultImportScanDuplicates(t *testing.T) {
	h := newImportHarness(t)
	inst := h.insertInstance("Radarr", "radarr", true)
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 100, imdbID: "tt1000001",
		title: "Movie", year: 2001, origLang: "en",
		rootFolder: "/media/movies", mediaFolder: "/media/movies/Movie (2001)",
		targetFile: "/media/movies/Movie (2001)/movie.mkv",
	})
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 555, imdbID: "tt5550005",
		title: "Clean", year: 2005, origLang: "en",
		rootFolder: "/media/movies", mediaFolder: "/media/movies/Clean (2005)",
		targetFile: "/media/movies/Clean (2005)/movie.mkv",
	})

	relDup := "dup-relative/Movie (2001) [tmdb-100] [imdb-tt1000001] [Dubbing] [Archival].en.mka"
	legacyRel := "dup-legacy/Legacy (2002) [tmdb-101] [Standard] [Archival].en.mka"
	memberRel := "member/Member (2003) [tmdb-102] [Lektor] [Archival].pl.mka"
	dupeA := "dupes/a/Dupe (2004) [tmdb-103] [Dubbing] [Archival].pl.mka"
	dupeB := "dupes/b/Dupe (2004) [tmdb-103] [Dubbing] [Archival].pl.mka"
	clean := "clean/Clean (2005) [tmdb-555] [imdb-tt5550005] [Dubbing] [Archival].en.mka"
	for _, rel := range []string{relDup, legacyRel, memberRel, dupeA, dupeB, clean} {
		h.writeVaultFile(rel, "bytes-"+rel)
	}

	// Existing path collision (relative).
	mediaDup := h.seedVaultMedia(store.VaultMediaRecord{
		MediaType: "movie", Title: "Movie", Year: 2001, TMDBID: 100,
		IMDBID: "tt1000001", OriginalLanguageISO2: "en", FolderPath: "movies/Movie (2001)",
	})
	existingDupID := h.recordTrack(store.VaultTrackRecord{
		VaultMediaID: mediaDup, GroupUUID: "g-dup", LangISO2: "en", Variant: "dubbing",
		FilePath: relDup, SHA256: "sha-dup", Codec: "eac3", Channels: "2.0", ChannelCount: 2,
	})

	// Existing path collision stored as a legacy absolute path.
	mediaLegacy := h.seedVaultMedia(store.VaultMediaRecord{
		MediaType: "movie", Title: "Legacy", Year: 2002, TMDBID: 101, FolderPath: "dup-legacy",
	})
	existingLegacyID := h.recordTrack(store.VaultTrackRecord{
		VaultMediaID: mediaLegacy, GroupUUID: "g-legacy", LangISO2: "en", Variant: "standard",
		FilePath: filepath.Join(h.vaultDir, legacyRel), SHA256: "sha-legacy",
		Codec: "eac3", Channels: "2.0", ChannelCount: 2,
	})

	// Existing member key in a set (different file path).
	mediaMember := h.seedVaultMedia(store.VaultMediaRecord{
		MediaType: "movie", Title: "Member", Year: 2003, TMDBID: 102, FolderPath: "member",
	})
	setMember := h.createSet(store.VaultSetCreate{
		GroupUUID: "g-member-set", VaultMediaID: mediaMember, State: store.VaultSetActive,
	})
	existingMemberID := h.recordTrack(store.VaultTrackRecord{
		VaultMediaID: mediaMember, GroupUUID: "g-member-set", LangISO2: "pl", Variant: "lektor",
		FilePath: "existing/member.pl.mka", SHA256: "sha-member", Codec: "eac3",
		Channels: "2.0", ChannelCount: 2, SetID: setMember,
	})

	resp := h.scan(nil)

	row, _ := findImportRow(resp.Rows, relDup)
	if row.Status != importRowAlreadyInVault || row.Reason != importReasonPathExists ||
		row.Selectable || row.Recommended || row.ExistingTrackID == nil ||
		*row.ExistingTrackID != existingDupID || row.VaultMedia == nil {
		t.Errorf("path-existing row = %+v", row)
	}

	row, _ = findImportRow(resp.Rows, legacyRel)
	if row.Status != importRowAlreadyInVault || row.Reason != importReasonPathExists ||
		row.Selectable || row.Recommended || row.ExistingTrackID == nil ||
		*row.ExistingTrackID != existingLegacyID {
		t.Errorf("legacy-path-existing row = %+v", row)
	}

	row, _ = findImportRow(resp.Rows, memberRel)
	if row.Status != importRowAlreadyInVault || row.Reason != importReasonMemberExists ||
		row.Selectable || row.Recommended || row.ExistingTrackID == nil ||
		*row.ExistingTrackID != existingMemberID {
		t.Errorf("member-existing row = %+v", row)
	}

	for _, rel := range []string{dupeA, dupeB} {
		row, _ = findImportRow(resp.Rows, rel)
		if row.Status != importRowDuplicateConflict || row.Reason != importReasonDuplicateConflict ||
			row.Selectable || row.Recommended || row.VaultMedia == nil {
			t.Errorf("duplicate-conflict row %s = %+v", rel, row)
		}
	}

	row, _ = findImportRow(resp.Rows, clean)
	if row.Status != importRowMatched || !row.Selectable || !row.Recommended ||
		row.Warning != "" || row.Reason != "" {
		t.Errorf("clean row = %+v", row)
	}
}

type storedImportMedia struct {
	mediaType  string
	title      string
	year       sql.NullInt64
	tmdbID     sql.NullInt64
	tvdbID     sql.NullInt64
	imdbID     sql.NullString
	origLang   sql.NullString
	folderPath string
}

func readImportMedia(t *testing.T, db *sql.DB, id int64) storedImportMedia {
	t.Helper()
	var m storedImportMedia
	if err := db.QueryRowContext(context.Background(), `
		SELECT media_type, title, year, tmdb_id, tvdb_id, imdb_id,
		       original_language_iso2, vault_folder_path
		  FROM vault_media WHERE id = ?`, id).Scan(
		&m.mediaType, &m.title, &m.year, &m.tmdbID, &m.tvdbID, &m.imdbID,
		&m.origLang, &m.folderPath); err != nil {
		t.Fatalf("read vault_media %d: %v", id, err)
	}
	return m
}

type storedImportSet struct {
	groupUUID     string
	vaultMediaID  int64
	season        sql.NullInt64
	episode       sql.NullInt64
	state         string
	importQueueID sql.NullInt64
	sourceLabel   sql.NullString
}

func readImportSet(t *testing.T, db *sql.DB, id int64) storedImportSet {
	t.Helper()
	var s storedImportSet
	if err := db.QueryRowContext(context.Background(), `
		SELECT group_uuid, vault_media_id, season_number, episode_number, state,
		       import_queue_id, source_label
		  FROM vault_sets WHERE id = ?`, id).Scan(
		&s.groupUUID, &s.vaultMediaID, &s.season, &s.episode, &s.state,
		&s.importQueueID, &s.sourceLabel); err != nil {
		t.Fatalf("read vault_sets %d: %v", id, err)
	}
	return s
}

type storedImportTrack struct {
	vaultMediaID       int64
	season             sql.NullInt64
	episode            sql.NullInt64
	groupUUID          string
	langISO2           string
	langISO3           sql.NullString
	variant            string
	isOriginalLang     int
	filePath           string
	sha256             string
	codec              string
	channels           string
	channelCount       int
	bitrateBPS         sql.NullInt64
	sampleRate         sql.NullInt64
	sourceFPS          sql.NullFloat64
	durationMS         sql.NullInt64
	sourceReleaseName  sql.NullString
	notes              sql.NullString
	importQueueID      sql.NullInt64
	setID              sql.NullInt64
	trackRole          string
	sourceCodec        sql.NullString
	sourceChannelCount sql.NullInt64
}

func readImportTrack(t *testing.T, db *sql.DB, id int64) storedImportTrack {
	t.Helper()
	var tr storedImportTrack
	if err := db.QueryRowContext(context.Background(), `
		SELECT vault_media_id, season_number, episode_number, group_uuid, lang_iso2,
		       lang_iso3, variant, is_original_lang, file_path, sha256, codec,
		       channels, channel_count, bitrate_bps, sample_rate, source_fps,
		       duration_ms, source_release_name, notes, import_queue_id, set_id,
		       track_role, source_codec, source_channel_count
		  FROM audio_tracks WHERE id = ?`, id).Scan(
		&tr.vaultMediaID, &tr.season, &tr.episode, &tr.groupUUID, &tr.langISO2,
		&tr.langISO3, &tr.variant, &tr.isOriginalLang, &tr.filePath, &tr.sha256,
		&tr.codec, &tr.channels, &tr.channelCount, &tr.bitrateBPS, &tr.sampleRate,
		&tr.sourceFPS, &tr.durationMS, &tr.sourceReleaseName, &tr.notes,
		&tr.importQueueID, &tr.setID, &tr.trackRole, &tr.sourceCodec,
		&tr.sourceChannelCount); err != nil {
		t.Fatalf("read audio_tracks %d: %v", id, err)
	}
	return tr
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestVaultImportApplyImportsAndRebuildsFields(t *testing.T) {
	h := newImportHarness(t)
	inst := h.insertInstance("Mixed", "radarr", true)
	s1, e2 := 1, 2
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 100, imdbID: "tt0000100",
		title: "Movie", year: 2001, origLang: "en",
		rootFolder: "/media/movies", mediaFolder: "/media/movies/Movie (2001)",
		targetFile: "/media/movies/Movie (2001)/movie.mkv",
	})
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "episode", seriesID: 7, tvdbID: 200, imdbID: "tt0000200",
		title: "Show", year: 2010, origLang: "pl", season: &s1, episode: &e2,
		rootFolder: "/media/tv", mediaFolder: "/media/tv/Show",
		targetFile: "/media/tv/Show/Season 01/S01E02.mkv",
	})

	type fileSpec struct {
		rel     string
		content string
	}
	files := []fileSpec{
		{"matched/Movie (2001) [tmdb-100] [imdb-tt0000100] [Dubbing] [Archival].en.mka", "movie-bytes"},
		{"matched/Show - S01E02 [tvdb-200] [imdb-tt0000200] [Lektor] [Reference].pl.mka", "episode-bytes"},
		{"orphans/Orphan Movie (1999) [tmdb-999] [imdb-tt0000999] [Standard] [Archival].pl.mka", "orphan-movie-bytes"},
		{"orphans/Orphan Show - S02E03 [tvdb-777] [imdb-tt0000777] [Original] [Archival].de.mka", "orphan-episode-bytes"},
	}
	stats := make(map[string][2]int64, len(files))
	before := make(map[string]string, len(files))
	for _, f := range files {
		stats[f.rel] = h.mustWriteVaultFile(f.rel, f.content)
		before[f.rel] = f.content
	}

	h.useProbeFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		path := args[len(args)-1]
		if strings.Contains(filepath.Base(path), "Orphan Movie") {
			return []byte(importNullableProbeJSON), nil
		}
		return []byte(importDefaultProbeJSON), nil
	})

	scan := h.scan(nil)
	if len(scan.Rows) != len(files) {
		t.Fatalf("scan rows = %+v", scan.Rows)
	}
	applyRows := make([]importApplyRow, 0, len(scan.Rows))
	for _, row := range scan.Rows {
		if !row.Selectable {
			t.Fatalf("scan row not selectable: %+v", row)
		}
		applyRows = append(applyRows, importApplyRow{Path: row.Path, Size: row.Size, MtimeNS: row.MtimeNS})
	}

	resp := h.applyRows(applyRows)
	if resp.Imported != len(files) || resp.Failed != 0 || len(resp.Results) != len(files) {
		t.Fatalf("apply = %+v", resp)
	}
	for i := 1; i < len(resp.Results); i++ {
		if resp.Results[i-1].Path >= resp.Results[i].Path {
			t.Errorf("apply results not sorted by path: %+v", resp.Results)
		}
	}
	resultsByPath := make(map[string]importApplyResult, len(resp.Results))
	for _, res := range resp.Results {
		if res.Status != importResultImported || res.TrackID <= 0 || res.VaultMediaID <= 0 || res.SetID <= 0 {
			t.Errorf("import result = %+v", res)
		}
		resultsByPath[res.Path] = res
	}

	seenGroups := map[string]bool{}
	checkSetAndTrack := func(path string, wantSeason, wantEpisode *int, wantLang, wantVariant, wantRole string,
		wantOrig int, wantCodec, wantChannels string, wantCount int, wantBitrate, wantSample sql.NullInt64,
		wantFPS sql.NullFloat64, wantDuration int64) storedImportTrack {
		t.Helper()
		res := resultsByPath[path]
		set := readImportSet(t, h.db.DB, res.SetID)
		if set.state != string(store.VaultSetActive) || set.vaultMediaID != res.VaultMediaID ||
			set.importQueueID.Valid || set.sourceLabel.Valid || set.groupUUID == "" {
			t.Errorf("set %q = %+v", path, set)
		}
		if seenGroups[set.groupUUID] {
			t.Errorf("group_uuid %q reused", set.groupUUID)
		}
		seenGroups[set.groupUUID] = true
		var members int
		if err := h.db.DB.QueryRowContext(context.Background(),
			`SELECT COUNT(*) FROM audio_tracks WHERE set_id = ?`, res.SetID).Scan(&members); err != nil {
			t.Fatalf("count set members: %v", err)
		}
		if members != 1 {
			t.Errorf("set %q member count = %d, want 1", path, members)
		}
		track := readImportTrack(t, h.db.DB, res.TrackID)
		if !track.setID.Valid || track.setID.Int64 != res.SetID {
			t.Errorf("track %q set_id = %+v, want %d", path, track.setID, res.SetID)
		}
		if track.groupUUID != set.groupUUID {
			t.Errorf("track %q group %q != set group %q", path, track.groupUUID, set.groupUUID)
		}
		if track.vaultMediaID != res.VaultMediaID {
			t.Errorf("track %q vault_media_id = %d, want %d", path, track.vaultMediaID, res.VaultMediaID)
		}
		if track.season.Valid != (wantSeason != nil) || track.episode.Valid != (wantEpisode != nil) {
			t.Errorf("track %q coords = (%+v,%+v), want (%v,%v)", path, track.season, track.episode, wantSeason, wantEpisode)
		}
		if wantSeason != nil && track.season.Int64 != int64(*wantSeason) {
			t.Errorf("track %q season = %d, want %d", path, track.season.Int64, *wantSeason)
		}
		if wantEpisode != nil && track.episode.Int64 != int64(*wantEpisode) {
			t.Errorf("track %q episode = %d, want %d", path, track.episode.Int64, *wantEpisode)
		}
		if set.season.Valid != (wantSeason != nil) || set.episode.Valid != (wantEpisode != nil) {
			t.Errorf("set %q coords = (%+v,%+v)", path, set.season, set.episode)
		}
		if track.langISO2 != wantLang || track.variant != wantVariant || track.trackRole != wantRole {
			t.Errorf("track %q lang/variant/role = %q/%q/%q", path, track.langISO2, track.variant, track.trackRole)
		}
		if track.isOriginalLang != wantOrig {
			t.Errorf("track %q is_original_lang = %d, want %d", path, track.isOriginalLang, wantOrig)
		}
		if track.langISO3.Valid || track.sourceReleaseName.Valid || track.notes.Valid ||
			track.importQueueID.Valid || track.sourceCodec.Valid || track.sourceChannelCount.Valid {
			t.Errorf("track %q has forbidden non-null fields: %+v", path, track)
		}
		if track.codec != wantCodec || track.channels != wantChannels || track.channelCount != wantCount {
			t.Errorf("track %q codec/channels/count = %q/%q/%d, want %q/%q/%d",
				path, track.codec, track.channels, track.channelCount, wantCodec, wantChannels, wantCount)
		}
		if track.bitrateBPS != wantBitrate || track.sampleRate != wantSample {
			t.Errorf("track %q bitrate/sample = %+v/%+v, want %+v/%+v",
				path, track.bitrateBPS, track.sampleRate, wantBitrate, wantSample)
		}
		if track.sourceFPS != wantFPS {
			t.Errorf("track %q source_fps = %+v, want %+v", path, track.sourceFPS, wantFPS)
		}
		if !track.durationMS.Valid || track.durationMS.Int64 != wantDuration {
			t.Errorf("track %q duration_ms = %+v, want %d", path, track.durationMS, wantDuration)
		}
		return track
	}

	nullableInt64 := func(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }
	nullFloat := sql.NullFloat64{}
	fps25 := sql.NullFloat64{Float64: 25, Valid: true}

	moviePath := files[0].rel
	tr := checkSetAndTrack(moviePath, nil, nil, "en", "dubbing", "archival", 1,
		"eac3", "5.1", 6, nullableInt64(768000), nullableInt64(48000), fps25, 123450)
	if tr.filePath != moviePath || tr.sha256 != sha256Hex(files[0].content) {
		t.Errorf("movie track path/hash = %q/%q", tr.filePath, tr.sha256)
	}
	media := readImportMedia(t, h.db.DB, resultsByPath[moviePath].VaultMediaID)
	if media.mediaType != "movie" || media.title != "Movie" || !media.year.Valid || media.year.Int64 != 2001 ||
		!media.tmdbID.Valid || media.tmdbID.Int64 != 100 || media.tvdbID.Valid ||
		!media.imdbID.Valid || media.imdbID.String != "tt0000100" ||
		!media.origLang.Valid || media.origLang.String != "en" ||
		media.folderPath != "movies/Movie (2001)" {
		t.Errorf("matched movie media = %+v", media)
	}

	episodePath := files[1].rel
	tr = checkSetAndTrack(episodePath, intPtrForTest(1), intPtrForTest(2), "pl", "lektor", "reference", 1,
		"eac3", "5.1", 6, nullableInt64(768000), nullableInt64(48000), fps25, 123450)
	if tr.filePath != episodePath || tr.sha256 != sha256Hex(files[1].content) {
		t.Errorf("episode track path/hash = %q/%q", tr.filePath, tr.sha256)
	}
	media = readImportMedia(t, h.db.DB, resultsByPath[episodePath].VaultMediaID)
	if media.mediaType != "series" || media.title != "Show" || !media.year.Valid || media.year.Int64 != 2010 ||
		media.tmdbID.Valid || !media.tvdbID.Valid || media.tvdbID.Int64 != 200 ||
		!media.imdbID.Valid || media.imdbID.String != "tt0000200" ||
		!media.origLang.Valid || media.origLang.String != "pl" ||
		media.folderPath != "tv/Show" {
		t.Errorf("matched series media = %+v", media)
	}

	orphanMoviePath := files[2].rel
	tr = checkSetAndTrack(orphanMoviePath, nil, nil, "pl", "standard", "archival", 0,
		"aac", "1.0", 1, sql.NullInt64{}, sql.NullInt64{}, nullFloat, 10500)
	if tr.filePath != orphanMoviePath || tr.sha256 != sha256Hex(files[2].content) {
		t.Errorf("orphan movie track path/hash = %q/%q", tr.filePath, tr.sha256)
	}
	media = readImportMedia(t, h.db.DB, resultsByPath[orphanMoviePath].VaultMediaID)
	if media.mediaType != "movie" || media.title != "Orphan Movie" ||
		!media.year.Valid || media.year.Int64 != 1999 ||
		!media.tmdbID.Valid || media.tmdbID.Int64 != 999 || media.tvdbID.Valid ||
		!media.imdbID.Valid || media.imdbID.String != "tt0000999" ||
		media.origLang.Valid || media.folderPath != "orphans" {
		t.Errorf("orphan movie media = %+v", media)
	}

	orphanEpisodePath := files[3].rel
	tr = checkSetAndTrack(orphanEpisodePath, intPtrForTest(2), intPtrForTest(3), "de", "original", "archival", 0,
		"eac3", "5.1", 6, nullableInt64(768000), nullableInt64(48000), fps25, 123450)
	if tr.filePath != orphanEpisodePath || tr.sha256 != sha256Hex(files[3].content) {
		t.Errorf("orphan episode track path/hash = %q/%q", tr.filePath, tr.sha256)
	}
	media = readImportMedia(t, h.db.DB, resultsByPath[orphanEpisodePath].VaultMediaID)
	if media.mediaType != "series" || media.title != "Orphan Show" || media.year.Valid ||
		media.tmdbID.Valid || !media.tvdbID.Valid || media.tvdbID.Int64 != 777 ||
		!media.imdbID.Valid || media.imdbID.String != "tt0000777" ||
		media.origLang.Valid || media.folderPath != "orphans" {
		t.Errorf("orphan series media = %+v", media)
	}

	// Nothing was renamed, moved or written in the vault.
	for rel, content := range before {
		full := filepath.Join(h.vaultDir, rel)
		got, err := os.ReadFile(full)
		if err != nil || string(got) != content {
			t.Errorf("vault file %s changed during apply: err=%v bytes=%q", rel, err, got)
		}
		info, err := os.Lstat(full)
		if err != nil {
			t.Errorf("lstat %s after apply: %v", rel, err)
			continue
		}
		if info.Size() != stats[rel][0] || info.ModTime().UnixNano() != stats[rel][1] {
			t.Errorf("vault file %s stats changed: got (%d,%d), want (%d,%d)",
				rel, info.Size(), info.ModTime().UnixNano(), stats[rel][0], stats[rel][1])
		}
	}
	var afterFiles []string
	if err := filepath.WalkDir(h.vaultDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(h.vaultDir, path)
		afterFiles = append(afterFiles, filepath.Clean(rel))
		return nil
	}); err != nil {
		t.Fatalf("walk vault after apply: %v", err)
	}
	sort.Strings(afterFiles)
	wantFiles := make([]string, 0, len(files))
	for _, f := range files {
		wantFiles = append(wantFiles, f.rel)
	}
	sort.Strings(wantFiles)
	if strings.Join(afterFiles, "\n") != strings.Join(wantFiles, "\n") {
		t.Errorf("vault file set changed: got %v, want %v", afterFiles, wantFiles)
	}

	// Idempotent re-scan reports imported files as already_in_vault.
	rescan := h.scan(nil)
	if len(rescan.Rows) != len(files) {
		t.Fatalf("rescan rows = %+v", rescan.Rows)
	}
	for _, path := range []string{moviePath, episodePath, orphanMoviePath, orphanEpisodePath} {
		row, _ := findImportRow(rescan.Rows, path)
		if row.Status != importRowAlreadyInVault || row.Selectable || row.Recommended ||
			row.ExistingTrackID == nil || *row.ExistingTrackID != resultsByPath[path].TrackID {
			t.Errorf("rescan row %s = %+v", path, row)
		}
	}

	// Re-applying the same request fails every row without adding catalogue rows.
	mediaCount := h.countTable("vault_media")
	setCount := h.countTable("vault_sets")
	trackCount := h.countTable("audio_tracks")
	again := h.applyRows(applyRows)
	if again.Imported != 0 || again.Failed != len(files) {
		t.Errorf("re-apply = %+v", again)
	}
	for _, res := range again.Results {
		if res.Status != importResultFailed || res.Code == "" {
			t.Errorf("re-apply result = %+v", res)
		}
	}
	if h.countTable("vault_media") != mediaCount || h.countTable("vault_sets") != setCount ||
		h.countTable("audio_tracks") != trackCount {
		t.Errorf("re-apply changed catalogue row counts")
	}
}

func TestVaultImportApplyManualMatchKeepsFilenameFields(t *testing.T) {
	h := newImportHarness(t)
	inst := h.insertInstance("Radarr", "radarr", true)
	h.insertCache(testImportCacheRow{
		instanceID: inst, mediaType: "movie", tmdbID: 500, imdbID: "tt5000005",
		title: "Picked", year: 2020, origLang: "pl",
		rootFolder: "/media/movies", mediaFolder: "/media/movies/Picked (2020)",
		targetFile: "/media/movies/Picked (2020)/source.mkv",
	})
	rel := "inbox/Old Name (1998) [tmdb-999] [Lektor] [Reference].pl.mka"
	h.writeVaultFile(rel, "manual-bytes")

	scan := h.scan([]importOverride{{Path: rel, MediaType: "movie", TMDBID: 500}})
	if len(scan.Rows) != 1 {
		t.Fatalf("scan rows = %+v", scan.Rows)
	}
	row := scan.Rows[0]
	if row.Status != importRowManual || row.Warning != importWarningFilenameDisagrees ||
		!row.Selectable || row.Recommended {
		t.Fatalf("manual scan row = %+v", row)
	}
	resp := h.applyRows([]importApplyRow{{
		Path: rel, Size: row.Size, MtimeNS: row.MtimeNS,
		Match: &importApplyMatch{MediaType: "movie", TMDBID: 500},
	}})
	if resp.Imported != 1 || resp.Failed != 0 {
		t.Fatalf("apply = %+v", resp)
	}
	res := resp.Results[0]
	track := readImportTrack(t, h.db.DB, res.TrackID)
	if track.filePath != rel || track.variant != "lektor" || track.trackRole != "reference" ||
		track.langISO2 != "pl" || track.isOriginalLang != 1 {
		t.Errorf("manual track = %+v", track)
	}
	media := readImportMedia(t, h.db.DB, res.VaultMediaID)
	if media.title != "Picked" || !media.tmdbID.Valid || media.tmdbID.Int64 != 500 ||
		media.folderPath != "movies/Picked (2020)" {
		t.Errorf("manual media = %+v", media)
	}
	// The file was not renamed; Organise will later propose the picked title.
	if got, err := os.ReadFile(filepath.Join(h.vaultDir, rel)); err != nil || string(got) != "manual-bytes" {
		t.Errorf("manual apply changed file: err=%v bytes=%q", err, got)
	}
	stem, err := naming.Render("movie", naming.Track{
		Title: "Picked", Year: 2020, TMDBID: 500, IMDBID: "tt5000005",
		Variant: "lektor", Role: "reference", LangISO2: "pl",
	})
	if err != nil {
		t.Fatalf("naming.Render: %v", err)
	}
	if stem+".pl.mka" == filepath.Base(rel) {
		t.Errorf("expected Organise to later rename the manual-matched file")
	}
}

func TestVaultImportApplyPerRowFailuresAndIndependence(t *testing.T) {
	h := newImportHarness(t)
	h.seedArrWithMovie(1, "Ready")

	relGood := "a/Good (2001) [tmdb-700] [Dubbing] [Archival].en.mka"
	relSize := "b/Size (2001) [tmdb-701] [Dubbing] [Archival].en.mka"
	relMtime := "c/Mtime (2001) [tmdb-702] [Dubbing] [Archival].en.mka"
	relNoncanon := "d/Old (2001) [tmdb-703].en.mka"
	relProbe := "e/Probe (2001) [tmdb-704] [Dubbing] [Archival].en.mka"
	relNoAudio := "f/NoAudio (2001) [tmdb-705] [Dubbing] [Archival].en.mka"
	relMulti := "g/Multi (2001) [tmdb-706] [Dubbing] [Archival].en.mka"
	relPathCollide := "h/PathCollide (2001) [tmdb-707] [Dubbing] [Archival].en.mka"
	relMemberCollide := "i/MemberCollide (2001) [tmdb-708] [Dubbing] [Archival].en.mka"
	relManualMissing := "l/Manual (2001) [tmdb-710] [Dubbing] [Archival].en.mka"
	relMissing := "j/Missing (2001) [tmdb-709] [Dubbing] [Archival].en.mka"

	stats := map[string][2]int64{
		relGood:          h.mustWriteVaultFile(relGood, "good-bytes"),
		relSize:          h.mustWriteVaultFile(relSize, "size-bytes"),
		relMtime:         h.mustWriteVaultFile(relMtime, "mtime-bytes"),
		relNoncanon:      h.mustWriteVaultFile(relNoncanon, "noncanon-bytes"),
		relProbe:         h.mustWriteVaultFile(relProbe, "probe-bytes"),
		relNoAudio:       h.mustWriteVaultFile(relNoAudio, "noaudio-bytes"),
		relMulti:         h.mustWriteVaultFile(relMulti, "multi-bytes"),
		relPathCollide:   h.mustWriteVaultFile(relPathCollide, "pathcollide-bytes"),
		relMemberCollide: h.mustWriteVaultFile(relMemberCollide, "membercollide-bytes"),
		relManualMissing: h.mustWriteVaultFile(relManualMissing, "manual-bytes"),
	}

	// Seed the two catalogue collisions.
	mediaPath := h.seedVaultMedia(store.VaultMediaRecord{
		MediaType: "movie", Title: "PathCollide", Year: 2001, TMDBID: 707, FolderPath: "h",
	})
	h.recordTrack(store.VaultTrackRecord{
		VaultMediaID: mediaPath, GroupUUID: "g-path", LangISO2: "en", Variant: "dubbing",
		FilePath: relPathCollide, SHA256: "sha-path", Codec: "eac3", Channels: "2.0", ChannelCount: 2,
	})
	mediaMember := h.seedVaultMedia(store.VaultMediaRecord{
		MediaType: "movie", Title: "MemberCollide", Year: 2001, TMDBID: 708, FolderPath: "i",
	})
	setMember := h.createSet(store.VaultSetCreate{
		GroupUUID: "g-member-set", VaultMediaID: mediaMember, State: store.VaultSetActive,
	})
	h.recordTrack(store.VaultTrackRecord{
		VaultMediaID: mediaMember, GroupUUID: "g-member-set", LangISO2: "en", Variant: "dubbing",
		FilePath: "existing/member-collide.en.mka", SHA256: "sha-member", Codec: "eac3",
		Channels: "2.0", ChannelCount: 2, SetID: setMember,
	})
	seededMedia := h.countTable("vault_media")
	seededSets := h.countTable("vault_sets")
	seededTracks := h.countTable("audio_tracks")

	h.useProbeFunc(func(_ context.Context, _ string, args ...string) ([]byte, error) {
		path := args[len(args)-1]
		base := filepath.Base(path)
		switch {
		case strings.Contains(base, "Probe"):
			return nil, errors.New("ffprobe exploded")
		case strings.Contains(base, "NoAudio"):
			return []byte(importNoAudioProbeJSON), nil
		case strings.Contains(base, "Multi"):
			return []byte(importNoVideoTwoAudioProbeJSON), nil
		}
		return []byte(importDefaultProbeJSON), nil
	})

	rowFor := func(rel string) importApplyRow {
		st := stats[rel]
		return importApplyRow{Path: rel, Size: st[0], MtimeNS: st[1]}
	}
	sizeRow := rowFor(relSize)
	sizeRow.Size++
	mtimeRow := rowFor(relMtime)
	mtimeRow.MtimeNS--
	manualRow := rowFor(relManualMissing)
	manualRow.Match = &importApplyMatch{MediaType: "movie", TMDBID: 404}
	missingRow := importApplyRow{Path: relMissing, Size: 10, MtimeNS: 10}
	escapeRow := importApplyRow{Path: "../outside.mka", Size: 10, MtimeNS: 10}

	// Deliberately unsorted: apply sorts by path, so the good row (a/...) runs
	// first and stays committed regardless of the later failures.
	rows := []importApplyRow{
		escapeRow, missingRow, manualRow, rowFor(relMemberCollide), rowFor(relPathCollide),
		rowFor(relMulti), rowFor(relNoAudio), rowFor(relProbe), rowFor(relNoncanon),
		mtimeRow, sizeRow, rowFor(relGood),
	}
	resp := h.applyRows(rows)
	if resp.Imported != 1 || resp.Failed != len(rows)-1 {
		t.Fatalf("apply counts = imported %d failed %d, want 1/%d: %+v",
			resp.Imported, resp.Failed, len(rows)-1, resp.Results)
	}
	if len(resp.Results) != len(rows) {
		t.Fatalf("results = %+v", resp.Results)
	}
	byPath := make(map[string]importApplyResult, len(resp.Results))
	for i, res := range resp.Results {
		if i > 0 && resp.Results[i-1].Path > res.Path {
			t.Errorf("apply results not sorted by path: %+v", resp.Results)
		}
		byPath[res.Path] = res
	}
	want := map[string]struct {
		status string
		code   string
	}{
		relGood:          {importResultImported, ""},
		relSize:          {importResultFailed, importCodeChangedSincePreview},
		relMtime:         {importResultFailed, importCodeChangedSincePreview},
		relNoncanon:      {importResultFailed, importCodeUnimportable},
		relProbe:         {importResultFailed, importCodeProbeFailed},
		relNoAudio:       {importResultFailed, importCodeProbeFailed},
		relMulti:         {importResultFailed, importCodeAmbiguousAudio},
		relPathCollide:   {importResultFailed, importReasonPathExists},
		relMemberCollide: {importResultFailed, importReasonMemberExists},
		relMissing:       {importResultFailed, importCodeChangedSincePreview},
		"../outside.mka": {importResultFailed, importCodeChangedSincePreview},
		relManualMissing: {importResultFailed, importReasonMatchNotFound},
	}
	for path, exp := range want {
		res, ok := byPath[path]
		if !ok {
			t.Errorf("missing result for %s", path)
			continue
		}
		if res.Status != exp.status || res.Code != exp.code {
			t.Errorf("result %s = %+v, want status=%s code=%s", path, res, exp.status, exp.code)
		}
		if exp.status == importResultFailed && res.Message == "" {
			t.Errorf("failed result %s has no message", path)
		}
	}

	// Only the good row added catalogue rows; failed rows left nothing behind.
	if h.countTable("vault_media") != seededMedia+1 ||
		h.countTable("vault_sets") != seededSets+1 ||
		h.countTable("audio_tracks") != seededTracks+1 {
		t.Errorf("row counts after partial apply = media %d sets %d tracks %d, want %d/%d/%d",
			h.countTable("vault_media"), h.countTable("vault_sets"), h.countTable("audio_tracks"),
			seededMedia+1, seededSets+1, seededTracks+1)
	}
	goodRes := byPath[relGood]
	goodTrack := readImportTrack(t, h.db.DB, goodRes.TrackID)
	if goodTrack.filePath != relGood || goodTrack.sha256 != sha256Hex("good-bytes") ||
		goodTrack.trackRole != string(store.TrackRoleArchival) {
		t.Errorf("good track = %+v", goodTrack)
	}
	for _, tmdb := range []int64{701, 702, 703, 704, 705, 706, 709, 710} {
		if id, found, err := h.db.VaultImportMediaIDByIdentity(context.Background(), "movie", tmdb, 0); err != nil || found {
			t.Errorf("failed row inserted media for tmdb %d: id=%d found=%v err=%v", tmdb, id, found, err)
		}
	}
}
