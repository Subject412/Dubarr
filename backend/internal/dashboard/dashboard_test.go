package dashboard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

type dashboardHarness struct {
	t        *testing.T
	db       *store.Store
	settings *settings.Store
	mux      *http.ServeMux
}

func newDashboardHarness(t *testing.T) *dashboardHarness {
	return newDashboardHarnessWith(t, nil)
}

func newDashboardHarnessWith(t *testing.T, configure func(*Dependencies)) *dashboardHarness {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	ss := settings.New(st.DB)
	mux := http.NewServeMux()
	deps := Dependencies{
		DB:       st.DB,
		Settings: ss,
		RequireAdmin: func(h http.Handler) http.Handler {
			return h
		},
	}
	if configure != nil {
		configure(&deps)
	}
	RegisterRoutes(mux, deps)
	return &dashboardHarness{t: t, db: st, settings: ss, mux: mux}
}

func (h *dashboardHarness) get(path string) *httptest.ResponseRecorder {
	h.t.Helper()
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return rec
}

func (h *dashboardHarness) dashboard() (int, Response, string) {
	h.t.Helper()
	rec := h.get("/api/dashboard")
	var body Response
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		h.t.Fatalf("decode dashboard response (status %d, body %s): %v", rec.Code, rec.Body.String(), err)
	}
	return rec.Code, body, rec.Body.String()
}

func (h *dashboardHarness) setJSON(key string, value any) {
	h.t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		h.t.Fatalf("marshal %s: %v", key, err)
	}
	if err := h.settings.Set(context.Background(), key, raw); err != nil {
		h.t.Fatalf("set %s: %v", key, err)
	}
}

func (h *dashboardHarness) putRawSetting(key, value string) {
	h.t.Helper()
	if _, err := h.db.DB.Exec(
		`INSERT OR REPLACE INTO settings (key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)`,
		key, value); err != nil {
		h.t.Fatalf("upsert raw setting %s: %v", key, err)
	}
}

func (h *dashboardHarness) insertInstance(name, kind string, enabled bool) int64 {
	h.t.Helper()
	flag := 0
	if enabled {
		flag = 1
	}
	res, err := h.db.DB.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, ?, 'http://arr.invalid', x'00', '0000', ?)`, name, kind, flag)
	if err != nil {
		h.t.Fatalf("insert instance %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		h.t.Fatalf("instance id: %v", err)
	}
	return id
}

func (h *dashboardHarness) insertCacheRow(instanceID int64, mediaType string, externalID int64,
	seriesID *int64, original string, audio []string, monitored bool) {
	h.t.Helper()
	audioJSON, err := json.Marshal(audio)
	if err != nil {
		h.t.Fatalf("marshal audio: %v", err)
	}
	var series any
	if seriesID != nil {
		series = *seriesID
	}
	monitoredFlag := 0
	if monitored {
		monitoredFlag = 1
	}
	if _, err := h.db.DB.Exec(
		`INSERT INTO arr_library_cache
		   (arr_instance_id, media_type, external_item_id, series_id, title,
		    original_language_iso2, audio_languages_json, monitored)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		instanceID, mediaType, externalID, series, "Title", original, string(audioJSON),
		monitoredFlag); err != nil {
		h.t.Fatalf("insert cache row %d: %v", externalID, err)
	}
}

func findInstance(t *testing.T, body Response, kind string) InstanceCoverage {
	t.Helper()
	for _, inst := range body.Library.Instances {
		if inst.Kind == kind {
			return inst
		}
	}
	t.Fatalf("instance kind %q missing from %+v", kind, body.Library.Instances)
	return InstanceCoverage{}
}

func TestDashboardEmptyInstallShape(t *testing.T) {
	h := newDashboardHarness(t)
	rec := h.get("/api/dashboard")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/dashboard = %d, body %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}

	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw: %v", err)
	}
	library, ok := raw["library"].(map[string]any)
	if !ok {
		t.Fatalf("library missing: %s", rec.Body.String())
	}
	instances, ok := library["instances"].([]any)
	if !ok || len(instances) != 0 {
		t.Errorf("library.instances = %#v, want []", library["instances"])
	}
	if got, ok := library["target_languages"].([]any); !ok || len(got) != 2 ||
		got[0] != "pl" || got[1] != "org" {
		t.Errorf("library.target_languages = %#v, want [pl org]", library["target_languages"])
	}
	vault, ok := raw["vault"].(map[string]any)
	if !ok {
		t.Fatalf("vault missing: %s", rec.Body.String())
	}
	for _, key := range []string{"tracks", "complete_sets", "incomplete_sets", "missing_files"} {
		if v, ok := vault[key]; !ok || v != float64(0) {
			t.Errorf("vault.%s = %#v (present %v), want 0", key, v, ok)
		}
	}
	if v, ok := vault["size_bytes"]; !ok || v != nil {
		t.Errorf("vault.size_bytes = %#v (present %v), want null", v, ok)
	}
	health, ok := raw["health"].(map[string]any)
	if !ok {
		t.Fatalf("health missing: %s", rec.Body.String())
	}
	root, ok := health["vault_root"].(map[string]any)
	if !ok {
		t.Fatalf("health.vault_root missing: %s", rec.Body.String())
	}
	if root["configured"] != false || root["available"] != false ||
		root["free_bytes"] != float64(0) || root["total_bytes"] != float64(0) ||
		root["error"] != "" {
		t.Errorf("vault_root = %#v", root)
	}
}

func TestDashboardInstancesHealthAndDisabledStoreRow(t *testing.T) {
	h := newDashboardHarness(t)
	h.setJSON(settings.KeyArrConnections, settings.ArrConnections{
		Instances: []settings.ArrConnection{
			{Kind: "radarr", BaseURL: "http://radarr.invalid", Enabled: true},
		},
	})
	radarrID := h.insertInstance("Radarr", "radarr", true)
	h.insertCacheRow(radarrID, "movie", 1, nil, "ja", []string{"ja", "pl"}, true)
	// A disabled/removed store row of another kind with no configured
	// connection must not be listed.
	h.insertInstance("Old Sonarr", "sonarr", false)
	if _, err := h.db.DB.Exec(
		`UPDATE arr_instances
		    SET last_sync_at = '2026-01-02 03:04:05', last_attempt_at = '2026-01-03 04:05:06',
		        last_sync_ok = 1, last_sync_error = NULL WHERE id = ?`, radarrID); err != nil {
		t.Fatalf("update instance health: %v", err)
	}

	code, body, raw := h.dashboard()
	if code != http.StatusOK {
		t.Fatalf("GET /api/dashboard = %d, body %s", code, raw)
	}
	if len(body.Library.Instances) != 1 {
		t.Fatalf("instances = %+v, want only enabled radarr", body.Library.Instances)
	}
	inst := body.Library.Instances[0]
	if inst.Kind != "radarr" || inst.Name != "Radarr" || !inst.Enabled || !inst.Configured {
		t.Errorf("instance identity = %+v", inst)
	}
	if inst.LastSyncAt == nil || *inst.LastSyncAt == "" {
		t.Errorf("last_sync_at = %v, want a timestamp", inst.LastSyncAt)
	}
	if inst.LastAttemptAt == nil || *inst.LastAttemptAt == "" {
		t.Errorf("last_attempt_at = %v, want a timestamp", inst.LastAttemptAt)
	}
	if inst.LastOK == nil || !*inst.LastOK || inst.LastError != "" {
		t.Errorf("last_ok/last_error = %v/%q", inst.LastOK, inst.LastError)
	}
	if inst.ItemsSeen != 1 || inst.Titles != 1 || inst.WithDub != 1 || inst.MissingWanted != 0 {
		t.Errorf("coverage = %+v", inst)
	}
	if inst.MissingByLanguage == nil || len(inst.MissingByLanguage) != 0 {
		t.Errorf("missing_by_language = %#v, want []", inst.MissingByLanguage)
	}
}

func TestDashboardInstancesConfiguredUnsyncedUnion(t *testing.T) {
	h := newDashboardHarness(t)
	h.setJSON(settings.KeyArrConnections, settings.ArrConnections{
		Instances: []settings.ArrConnection{
			{Kind: "radarr", BaseURL: "http://radarr.invalid", Enabled: true},
			{Kind: "sonarr", BaseURL: "http://sonarr.invalid", Enabled: false},
		},
	})
	// A disabled store row whose name differs from the connection display name
	// proves store rows that are disabled are not listed and the union entry
	// supplies the configured product name.
	h.insertInstance("Old Sonarr", "sonarr", false)

	code, body, raw := h.dashboard()
	if code != http.StatusOK {
		t.Fatalf("GET /api/dashboard = %d, body %s", code, raw)
	}
	if len(body.Library.Instances) != 2 {
		t.Fatalf("instances = %+v, want radarr+sonarr", body.Library.Instances)
	}
	radarr := body.Library.Instances[0]
	if radarr.Kind != "radarr" || radarr.Name != "Radarr" || !radarr.Configured || !radarr.Enabled ||
		radarr.LastOK != nil || radarr.LastSyncAt != nil || radarr.LastAttemptAt != nil ||
		radarr.LastError != "" || radarr.ItemsSeen != 0 || radarr.Titles != 0 {
		t.Errorf("configured unsynced radarr = %+v", radarr)
	}
	sonarr := body.Library.Instances[1]
	if sonarr.Kind != "sonarr" || sonarr.Name != "Sonarr" || !sonarr.Configured || sonarr.Enabled ||
		sonarr.LastOK != nil || sonarr.ItemsSeen != 0 || sonarr.Titles != 0 {
		t.Errorf("disabled configured sonarr = %+v", sonarr)
	}
	if sonarr.MissingByLanguage == nil || len(sonarr.MissingByLanguage) != 0 {
		t.Errorf("missing_by_language = %#v, want []", sonarr.MissingByLanguage)
	}
}

func TestDashboardRequiresAdminMiddleware(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{DB: st.DB}) // nil RequireAdmin
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/dashboard", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil RequireAdmin = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}

	// A configured rejecting middleware wraps the mounted route, short-circuits
	// with its own marker response and never invokes the dashboard handler.
	var middlewareCalls int
	var gotMethod, gotPath string
	mux = http.NewServeMux()
	RegisterRoutes(mux, Dependencies{
		DB: st.DB,
		RequireAdmin: func(http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				middlewareCalls++
				gotMethod = r.Method
				gotPath = r.URL.Path
				http.Error(w, "denied by middleware", http.StatusUnauthorized)
			})
		},
	})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/dashboard", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("rejecting RequireAdmin = %d, want 401 (body %s)", rec.Code, rec.Body.String())
	}
	if body := strings.TrimSpace(rec.Body.String()); body != "denied by middleware" {
		t.Errorf("rejecting body = %q, want middleware marker", body)
	}
	if middlewareCalls != 1 || gotMethod != http.MethodGet || gotPath != "/api/dashboard" {
		t.Errorf("middleware calls = %d (%s %s), want one GET /api/dashboard",
			middlewareCalls, gotMethod, gotPath)
	}
	if strings.Contains(rec.Body.String(), `"library"`) || strings.Contains(rec.Body.String(), `"vault"`) {
		t.Errorf("dashboard payload leaked through rejecting middleware: %s", rec.Body.String())
	}
}

func TestDashboardNilDB(t *testing.T) {
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{
		RequireAdmin: func(h http.Handler) http.Handler { return h },
	})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/dashboard", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil DB = %d, want 503 (body %s)", rec.Code, rec.Body.String())
	}
}

func TestDashboardPolicyFallbackAndExplicitEmpty(t *testing.T) {
	t.Run("nil settings uses default policy", func(t *testing.T) {
		st, err := store.Open(t.TempDir())
		if err != nil {
			t.Fatalf("store.Open: %v", err)
		}
		t.Cleanup(func() { _ = st.Close() })
		mux := http.NewServeMux()
		RegisterRoutes(mux, Dependencies{
			DB:           st.DB,
			RequireAdmin: func(h http.Handler) http.Handler { return h },
		})
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/dashboard", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body %s", rec.Code, rec.Body.String())
		}
		var body Response
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !reflect.DeepEqual(body.Library.TargetLanguages, []string{"pl", "org"}) {
			t.Errorf("target_languages = %v, want [pl org]", body.Library.TargetLanguages)
		}
	})

	t.Run("malformed row uses default policy", func(t *testing.T) {
		h := newDashboardHarness(t)
		h.putRawSetting(settings.KeyLanguagesPolicy, "not-json")
		_, body, _ := h.dashboard()
		if !reflect.DeepEqual(body.Library.TargetLanguages, []string{"pl", "org"}) {
			t.Errorf("target_languages = %v, want [pl org]", body.Library.TargetLanguages)
		}
	})

	t.Run("configured policy is normalized", func(t *testing.T) {
		h := newDashboardHarness(t)
		h.setJSON(settings.KeyLanguagesPolicy, settings.LanguagesPolicy{
			SourceLanguages:    []string{"pl", "de", "org"},
			TargetLanguages:    []string{"de", "org", "de"},
			ReferenceLanguages: []string{},
		})
		_, body, _ := h.dashboard()
		if !reflect.DeepEqual(body.Library.TargetLanguages, []string{"de", "org"}) {
			t.Errorf("target_languages = %v, want [de org]", body.Library.TargetLanguages)
		}
	})

	t.Run("explicit empty target languages stays empty", func(t *testing.T) {
		h := newDashboardHarness(t)
		h.setJSON(settings.KeyLanguagesPolicy, settings.LanguagesPolicy{
			SourceLanguages:    []string{"pl"},
			TargetLanguages:    []string{},
			ReferenceLanguages: []string{},
		})
		_, body, raw := h.dashboard()
		if body.Library.TargetLanguages == nil || len(body.Library.TargetLanguages) != 0 {
			t.Errorf("target_languages = %#v, want [] (body %s)", body.Library.TargetLanguages, raw)
		}
	})
}

func TestDashboardCoverageTotalsMatchLibraryRoutes(t *testing.T) {
	h := newDashboardHarness(t)
	radarrID := h.insertInstance("Radarr", "radarr", true)
	sonarrID := h.insertInstance("Sonarr", "sonarr", true)
	h.insertCacheRow(radarrID, "movie", 1, nil, "ja", []string{"ja"}, true)
	h.insertCacheRow(radarrID, "movie", 2, nil, "en", []string{"en"}, false)
	series10, series11 := int64(10), int64(11)
	h.insertCacheRow(sonarrID, "episode", 101, &series10, "en", []string{"en"}, true)
	h.insertCacheRow(sonarrID, "episode", 102, &series10, "en", []string{"en"}, false)
	h.insertCacheRow(sonarrID, "episode", 103, &series11, "ja", []string{"ja"}, false)

	cases := []struct {
		name             string
		hideMovies       bool
		hideEpisodes     bool
		wantMovieTitles  int
		wantSeriesTitles int
	}{
		{"both hidden (shipped default)", true, true, 1, 2},
		{"movies shown", false, true, 2, 2},
		{"episodes shown", true, false, 1, 2},
		{"both shown", false, false, 2, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h.setJSON(settings.KeyArrRadarrOptions, settings.ArrRadarrOptions{
				PollIntervalSec:       300,
				HideUnmonitoredMovies: tc.hideMovies,
			})
			h.setJSON(settings.KeyArrSonarrOptions, settings.ArrSonarrOptions{
				PollIntervalSec:         300,
				HideUnmonitoredEpisodes: tc.hideEpisodes,
			})
			code, body, raw := h.dashboard()
			if code != http.StatusOK {
				t.Fatalf("status = %d, body %s", code, raw)
			}
			radarr := findInstance(t, body, "radarr")
			sonarr := findInstance(t, body, "sonarr")
			if radarr.Titles != tc.wantMovieTitles || sonarr.Titles != tc.wantSeriesTitles {
				t.Errorf("titles = radarr %d sonarr %d, want %d/%d",
					radarr.Titles, sonarr.Titles, tc.wantMovieTitles, tc.wantSeriesTitles)
			}

			ctx := context.Background()
			movieTotal, _, err := h.db.ListMovies(ctx, store.HierarchyFilter{
				InstanceID:         radarrID,
				IncludeUnmonitored: !tc.hideMovies,
			})
			if err != nil {
				t.Fatalf("ListMovies: %v", err)
			}
			seriesTotal, _, err := h.db.ListSeries(ctx, store.HierarchyFilter{
				InstanceID:         sonarrID,
				IncludeUnmonitored: !tc.hideEpisodes,
			})
			if err != nil {
				t.Fatalf("ListSeries: %v", err)
			}
			if int64(radarr.Titles) != movieTotal {
				t.Errorf("radarr titles = %d, ListMovies total = %d", radarr.Titles, movieTotal)
			}
			if int64(sonarr.Titles) != seriesTotal {
				t.Errorf("sonarr titles = %d, ListSeries total = %d", sonarr.Titles, seriesTotal)
			}
		})
	}
}

func TestDashboardMalformedCacheRowReturns500(t *testing.T) {
	h := newDashboardHarness(t)
	id := h.insertInstance("Radarr", "radarr", true)
	h.insertCacheRow(id, "movie", 1, nil, "ja", []string{"ja"}, true)
	if _, err := h.db.DB.Exec(`UPDATE arr_library_cache SET audio_languages_json = 'not-json'`); err != nil {
		t.Fatalf("corrupt cache row: %v", err)
	}
	rec := h.get("/api/dashboard")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (body %s)", rec.Code, rec.Body.String())
	}
}
