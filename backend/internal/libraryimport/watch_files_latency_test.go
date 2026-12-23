package libraryimport

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// latencyRunner is the deterministic ffprobe fake the large-queue listing
// tests use: it counts invocations, can sleep like a cold network-backed
// probe, and fails every failEvery-th call so failure caching is exercised.
type latencyRunner struct {
	calls     atomic.Int64
	failures  atomic.Int64
	delay     time.Duration
	failEvery int64
}

func (r *latencyRunner) run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	n := r.calls.Add(1)
	if r.delay > 0 {
		timer := time.NewTimer(r.delay)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		}
	}
	if r.failEvery > 0 && n%r.failEvery == 0 {
		r.failures.Add(1)
		return nil, errors.New("ffprobe: exit status 1")
	}
	return []byte(harnessProbeJSON), nil
}

func (r *latencyRunner) snapshot() (calls, failures int64) {
	return r.calls.Load(), r.failures.Load()
}

// seedLargeWatchQueue records one matched pending candidate per source file in
// watchDir, all linked to one existing library target, so every row is
// probe-eligible when listed.
func seedLargeWatchQueue(t *testing.T, h *harness, watchDir string, rows int) (cacheID int64, targetPath string) {
	t.Helper()
	cacheID, targetPath = h.seedLibraryRow(t, "Large Queue Movie", 2026)
	for i := 0; i < rows; i++ {
		name := filepath.Join("large-queue", "Large Queue "+itoa(int64(i))+" 2026 PL.DUB.MD.1080p.mkv")
		_, id := h.seedWatchCandidate(t, watchDir, name, 10)
		h.linkCandidate(t, id, cacheID)
	}
	return cacheID, targetPath
}

// TestWatchFilesLargeQueueWarmListingDoesNotReprobe is the Bug 2 regression:
// more than the old 256-entry cache cap of matched pending rows must still be
// served warm from the bounded LRU, including deterministic probe failures
// cached for their TTL, with zero additional ffprobe invocations and an
// identical listing on the second GET.
func TestWatchFilesLargeQueueWarmListingDoesNotReprobe(t *testing.T) {
	const rows = 300
	runner := &latencyRunner{failEvery: 50}
	prober := probe.New(probe.Dependencies{
		FFprobePath: "ffprobe",
		LookPath:    func(string) (string, error) { return "ffprobe", nil },
		Run:         runner.run,
	})
	h := newHarnessWithDeps(t, func(d *Dependencies) { d.Prober = prober })
	watchDir := t.TempDir()
	h.setWatchDir(t, watchDir)
	_, targetPath := seedLargeWatchQueue(t, h, watchDir, rows)

	call0, fail0 := runner.snapshot()
	start := time.Now()
	body1 := decodeWatchFiles(t, h.request(http.MethodGet, "/api/watch/files"))
	firstElapsed := time.Since(start)
	call1, fail1 := runner.snapshot()
	cacheAfterFirst := prober.CacheLen()

	start = time.Now()
	body2 := decodeWatchFiles(t, h.request(http.MethodGet, "/api/watch/files"))
	secondElapsed := time.Since(start)
	call2, fail2 := runner.snapshot()
	cacheAfterSecond := prober.CacheLen()

	// Measure the walk/DB/vault-read share in the same harness by making the
	// shared target missing: every row is still matched and listed, but
	// source.NeedsProbe becomes false, so the request spends no probe time.
	if err := os.Rename(targetPath, targetPath+".bak"); err != nil {
		t.Fatalf("hide target: %v", err)
	}
	start = time.Now()
	_ = decodeWatchFiles(t, h.request(http.MethodGet, "/api/watch/files"))
	dbShare := time.Since(start)
	if err := os.Rename(targetPath+".bak", targetPath); err != nil {
		t.Fatalf("restore target: %v", err)
	}

	firstProbes, firstFailures := call1-call0, fail1-fail0
	secondProbes, secondFailures := call2-call1, fail2-fail1
	t.Logf("large-queue listing (%d rows): first probes=%d failures=%d elapsed=%v cache_len=%d; "+
		"second probes=%d failures=%d elapsed=%v cache_len=%d; db+walk+vault share elapsed=%v",
		rows, firstProbes, firstFailures, firstElapsed, cacheAfterFirst,
		secondProbes, secondFailures, secondElapsed, cacheAfterSecond, dbShare)

	if firstProbes != rows {
		t.Fatalf("first listing probes = %d, want %d (every row probe-eligible)", firstProbes, rows)
	}
	if wantFailures := int64(rows / 50); firstFailures != wantFailures {
		t.Fatalf("first listing failures = %d, want %d", firstFailures, wantFailures)
	}
	if len(body1.Items) != rows || len(body2.Items) != rows {
		t.Fatalf("listed items = %d then %d, want %d", len(body1.Items), len(body2.Items), rows)
	}
	if secondProbes != 0 {
		t.Errorf("warm listing probes = %d, want 0 (bounded cache must hold the whole queue)", secondProbes)
	}
	if secondFailures != 0 {
		t.Errorf("warm listing probe failures = %d, want 0", secondFailures)
	}
	if cacheAfterSecond != rows {
		t.Errorf("cache len after warm listing = %d, want %d (success and failure entries)", cacheAfterSecond, rows)
	}
	if !reflect.DeepEqual(body1.Items, body2.Items) {
		t.Error("warm listing candidates differ from the first listing")
	}
}

// BenchmarkWatchFilesListingLargeQueue measures the 447-row listing with a
// 44 ms fake probe: the first GET pays the cold probe cost, the warm GET must
// invoke ffprobe zero more times.
func BenchmarkWatchFilesListingLargeQueue(b *testing.B) {
	const (
		rows      = 447
		probeCost = 44 * time.Millisecond
	)
	dir := b.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		b.Fatalf("store.Open: %v", err)
	}
	b.Cleanup(func() { _ = st.Close() })

	settingsStore := settings.New(st.DB)
	if err := settingsStore.Seed(context.Background(), dir); err != nil {
		b.Fatalf("seed settings: %v", err)
	}
	watchDir := b.TempDir()
	raw, err := json.Marshal(settings.StoragePaths{WatchDir: watchDir})
	if err != nil {
		b.Fatalf("marshal storage: %v", err)
	}
	if err := settingsStore.Set(context.Background(), settings.KeyStoragePaths, raw); err != nil {
		b.Fatalf("set storage: %v", err)
	}

	runner := &latencyRunner{delay: probeCost}
	prober := probe.New(probe.Dependencies{
		FFprobePath: "ffprobe",
		LookPath:    func(string) (string, error) { return "ffprobe", nil },
		Run:         runner.run,
	})
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{
		DB:       st.DB,
		Settings: settingsStore,
		Prober:   prober,
		RequireAdmin: func(h http.Handler) http.Handler {
			return h
		},
	})

	mediaDir := b.TempDir()
	targetPath := filepath.Join(mediaDir, "Large Queue Movie (2026).mkv")
	if err := os.WriteFile(targetPath, []byte("target"), 0o644); err != nil {
		b.Fatalf("write target: %v", err)
	}
	tx, err := st.DB.Begin()
	if err != nil {
		b.Fatalf("begin: %v", err)
	}
	res, err := tx.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4)
		 VALUES ('main', 'radarr', 'http://radarr.invalid', x'00', '0000')`)
	if err != nil {
		b.Fatalf("insert arr instance: %v", err)
	}
	instanceID, err := res.LastInsertId()
	if err != nil {
		b.Fatalf("instance id: %v", err)
	}
	res, err = tx.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, original_language_iso2, year,
		  target_file_path, audio_languages_json, eligibility_status)
		 VALUES (?, 'movie', 1, 'Large Queue Movie', 'en', 2026, ?, '["en"]', 'eligible')`,
		instanceID, targetPath)
	if err != nil {
		b.Fatalf("insert library cache: %v", err)
	}
	cacheID, err := res.LastInsertId()
	if err != nil {
		b.Fatalf("cache id: %v", err)
	}
	stmt, err := tx.Prepare(
		`INSERT INTO import_queue (source_file_path, filename, file_size, status, matched_library_cache_id)
		 VALUES (?, ?, 10, 'pending_approval', ?)`)
	if err != nil {
		b.Fatalf("prepare import_queue: %v", err)
	}
	for i := 0; i < rows; i++ {
		name := "Large Queue " + itoa(int64(i)) + " 2026 PL.DUB.MD.1080p.mkv"
		path := filepath.Join(watchDir, name)
		if err := os.WriteFile(path, []byte("source"), 0o600); err != nil {
			b.Fatalf("write source %d: %v", i, err)
		}
		canonical, err := filepath.EvalSymlinks(path)
		if err != nil {
			b.Fatalf("eval symlinks %s: %v", path, err)
		}
		if _, err := stmt.Exec(canonical, name, cacheID); err != nil {
			b.Fatalf("insert queue %d: %v", i, err)
		}
	}
	if err := stmt.Close(); err != nil {
		b.Fatalf("close stmt: %v", err)
	}
	if err := tx.Commit(); err != nil {
		b.Fatalf("commit: %v", err)
	}

	get := func() (probes int64, elapsed time.Duration) {
		before, _ := runner.snapshot()
		start := time.Now()
		req := httptest.NewRequest(http.MethodGet, "/api/watch/files", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		elapsed = time.Since(start)
		if rec.Code != http.StatusOK {
			b.Fatalf("GET /api/watch/files = %d: %s", rec.Code, rec.Body.String())
		}
		var body WatchFilesResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			b.Fatalf("decode body: %v", err)
		}
		if len(body.Items) != rows {
			b.Fatalf("items = %d, want %d", len(body.Items), rows)
		}
		after, _ := runner.snapshot()
		return after - before, elapsed
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		firstProbes, firstElapsed := get()
		warmProbes, warmElapsed := get()
		if i == 0 {
			b.Logf("large-queue benchmark (%d rows, %v/probe): first probes=%d elapsed=%v; warm probes=%d elapsed=%v cache_len=%d",
				rows, probeCost, firstProbes, firstElapsed, warmProbes, warmElapsed, prober.CacheLen())
			b.ReportMetric(float64(firstElapsed.Microseconds())/1000, "first_ms")
			b.ReportMetric(float64(warmElapsed.Microseconds())/1000, "warm_ms")
			b.ReportMetric(float64(firstProbes), "first_probes")
			b.ReportMetric(float64(warmProbes), "warm_probes")
		}
	}
}
