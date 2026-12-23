package libraryimport

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/watch"
)

// TestWatchFilesCarriesWatchScanStatus pins the additive watch_scan object on
// GET /api/watch/files: the injected provider is read once per request and its
// scan state is mapped with millisecond conversion.
func TestWatchFilesCarriesWatchScanStatus(t *testing.T) {
	calls := 0
	h := newHarnessWithDeps(t, func(d *Dependencies) {
		d.WatchScan = func() (watch.ScanStatus, bool) {
			calls++
			return watch.ScanStatus{
				Scanning:         true,
				PendingStability: 405,
				StabilityWindow:  4500 * time.Millisecond,
			}, true
		}
	})
	watchDir := t.TempDir()
	h.setWatchDir(t, watchDir)
	writeWatchFile(t, watchDir, "One.2026.PL.DUB.mkv", 1)
	writeWatchFile(t, watchDir, "Two.2026.PL.DUB.mkv", 2)

	body, raw, _ := watchFilesRaw(t, h.mux)
	if calls != 1 {
		t.Fatalf("WatchScan calls = %d, want 1 per request", calls)
	}
	if body.WatchScan == nil {
		t.Fatal("watch_scan = nil, want the injected status")
	}
	want := WatchScanStatus{Scanning: true, PendingStability: 405, StabilityWindowMS: 4500}
	if *body.WatchScan != want {
		t.Errorf("watch_scan = %+v, want %+v", *body.WatchScan, want)
	}
	rawStatus, ok := raw["watch_scan"]
	if !ok {
		t.Fatalf("raw response lacks watch_scan: %s", raw)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(rawStatus, &fields); err != nil {
		t.Fatalf("decode watch_scan: %v", err)
	}
	if len(fields) != 3 {
		t.Errorf("watch_scan fields = %v, want exactly scanning/pending_stability/stability_window_ms", fields)
	}
	for key, expected := range map[string]string{
		"scanning":            "true",
		"pending_stability":   "405",
		"stability_window_ms": "4500",
	} {
		if got := string(fields[key]); got != expected {
			t.Errorf("watch_scan.%s = %s, want %s", key, got, expected)
		}
	}
}

// TestWatchFilesWatchScanWindowClampedToOneMillisecond keeps the advertised
// window at least 1 ms even if a provider reports a zero or sub-millisecond
// duration.
func TestWatchFilesWatchScanWindowClampedToOneMillisecond(t *testing.T) {
	for _, window := range []time.Duration{0, 500 * time.Microsecond} {
		window := window
		t.Run(window.String(), func(t *testing.T) {
			h := newHarnessWithDeps(t, func(d *Dependencies) {
				d.WatchScan = func() (watch.ScanStatus, bool) {
					return watch.ScanStatus{StabilityWindow: window}, true
				}
			})
			h.setWatchDir(t, t.TempDir())
			body := decodeWatchFiles(t, h.request("GET", "/api/watch/files"))
			if body.WatchScan == nil {
				t.Fatal("watch_scan = nil, want status")
			}
			if body.WatchScan.StabilityWindowMS != 1 {
				t.Errorf("stability_window_ms = %d, want 1", body.WatchScan.StabilityWindowMS)
			}
		})
	}
}

// TestWatchFilesOmitsWatchScanWhenUnavailable proves both a nil provider and a
// provider reporting ok=false omit watch_scan from the raw JSON, leaving the
// existing response contract intact.
func TestWatchFilesOmitsWatchScanWhenUnavailable(t *testing.T) {
	cases := []struct {
		name     string
		provider func() (watch.ScanStatus, bool)
	}{
		{name: "nil provider", provider: nil},
		{name: "provider false", provider: func() (watch.ScanStatus, bool) {
			return watch.ScanStatus{Scanning: true, PendingStability: 9}, false
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarnessWithDeps(t, func(d *Dependencies) { d.WatchScan = tc.provider })
			watchDir := t.TempDir()
			h.setWatchDir(t, watchDir)
			writeWatchFile(t, watchDir, "One.2026.PL.DUB.mkv", 1)

			body, raw, _ := watchFilesRaw(t, h.mux)
			if body.WatchScan != nil {
				t.Errorf("watch_scan = %+v, want nil", *body.WatchScan)
			}
			if _, ok := raw["watch_scan"]; ok {
				t.Errorf("raw response carries watch_scan: %s", raw["watch_scan"])
			}
			if !body.Configured || body.WatchDir != watchDir || len(body.Items) != 1 {
				t.Errorf("existing listing fields changed: %+v", body)
			}
		})
	}
}

// TestWatchFilesWatchScanAttachedOnEarlyAndErrorPaths proves the status is
// attached once on the unconfigured and scan_error responses without changing
// their existing 200 / configured / scan_error contract.
func TestWatchFilesWatchScanAttachedOnEarlyAndErrorPaths(t *testing.T) {
	newStatusHarness := func(t *testing.T) (*harness, *int) {
		t.Helper()
		calls := 0
		h := newHarnessWithDeps(t, func(d *Dependencies) {
			d.WatchScan = func() (watch.ScanStatus, bool) {
				calls++
				return watch.ScanStatus{PendingStability: 7, StabilityWindow: 4 * time.Second}, true
			}
		})
		return h, &calls
	}

	t.Run("unconfigured", func(t *testing.T) {
		h, calls := newStatusHarness(t)
		body, raw, _ := watchFilesRaw(t, h.mux)
		if body.Configured {
			t.Error("configured = true with a blank watch_dir")
		}
		if *calls != 1 {
			t.Errorf("WatchScan calls = %d, want 1", *calls)
		}
		if body.WatchScan == nil || body.WatchScan.PendingStability != 7 || body.WatchScan.StabilityWindowMS != 4000 {
			t.Errorf("watch_scan = %+v, want pending 7 window 4000", body.WatchScan)
		}
		if _, ok := raw["watch_scan"]; !ok {
			t.Errorf("unconfigured response lacks watch_scan: %s", raw)
		}
	})

	t.Run("scan error", func(t *testing.T) {
		h, calls := newStatusHarness(t)
		missing := filepath.Join(t.TempDir(), "not-there")
		h.setWatchDir(t, missing)
		body, raw, _ := watchFilesRaw(t, h.mux)
		if !body.Configured || body.ScanError == "" {
			t.Fatalf("configured/scan_error = %v/%q, want true and a sentence", body.Configured, body.ScanError)
		}
		if *calls != 1 {
			t.Errorf("WatchScan calls = %d, want 1", *calls)
		}
		if body.WatchScan == nil || body.WatchScan.PendingStability != 7 || body.WatchScan.StabilityWindowMS != 4000 {
			t.Errorf("watch_scan = %+v, want pending 7 window 4000", body.WatchScan)
		}
		if _, ok := raw["watch_scan"]; !ok {
			t.Errorf("scan-error response lacks watch_scan: %s", raw)
		}
	})
}
