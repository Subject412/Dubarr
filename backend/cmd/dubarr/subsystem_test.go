package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/library"
	"github.com/Subject412/dubarr/backend/internal/logs"
	"github.com/Subject412/dubarr/backend/internal/preview"
	"github.com/Subject412/dubarr/backend/internal/secrets"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// supervisorRig is a seeded store plus a supervisor whose settings are still
// the empty defaults the first-run wizard has not overwritten yet.
type supervisorRig struct {
	t        *testing.T
	dir      string
	store    *store.Store
	settings *settings.Store
	logger   *logs.Logger
	sup      *subsystemSupervisor
	attached []library.Refresher
}

func newSupervisorRig(t *testing.T) *supervisorRig {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	settingsStore := settings.New(st.DB)
	if err := settingsStore.Seed(context.Background(), dir); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	sec, err := secrets.Open(st, secrets.Options{DataDir: dir})
	if err != nil {
		t.Fatalf("secrets.Open: %v", err)
	}
	logger, err := logs.New(logs.Options{Level: "debug", Stderr: io.Discard})
	if err != nil {
		t.Fatalf("logs.New: %v", err)
	}
	t.Cleanup(func() { _ = logger.Close() })

	rig := &supervisorRig{t: t, dir: dir, store: st, settings: settingsStore, logger: logger}
	rig.sup = newSubsystemSupervisor(supervisorWiring{
		Settings: settingsStore,
		Store:    st,
		Secrets:  sec,
		DataDir:  dir,
		Logger:   logger,
		AttachLibrary: func(r library.Refresher) {
			rig.attached = append(rig.attached, r)
		},
	})
	t.Cleanup(rig.sup.Stop)
	return rig
}

// enableArrInstance writes an enabled arr.connections section, which is what a
// finished wizard leaves behind. The base URL is a closed local port: the
// poller's first pass fails fast and never leaves the machine.
func (r *supervisorRig) enableArrInstance() {
	r.t.Helper()
	conns, err := json.Marshal(settings.ArrConnections{Instances: []settings.ArrConnection{{
		Kind:    "radarr",
		BaseURL: "http://127.0.0.1:1",
		Enabled: true,
	}}})
	if err != nil {
		r.t.Fatalf("marshal arr connections: %v", err)
	}
	if err := r.settings.Set(context.Background(), settings.KeyArrConnections, conns); err != nil {
		r.t.Fatalf("set arr connections: %v", err)
	}
}

// setStoragePaths writes the wizard's storage.paths section.
func (r *supervisorRig) setStoragePaths(paths settings.StoragePaths) {
	r.t.Helper()
	raw, err := json.Marshal(paths)
	if err != nil {
		r.t.Fatalf("marshal storage paths: %v", err)
	}
	if err := r.settings.Set(context.Background(), settings.KeyStoragePaths, raw); err != nil {
		r.t.Fatalf("set storage paths: %v", err)
	}
}

// setWatchOptions writes the watch.options section.
func (r *supervisorRig) setWatchOptions(opts settings.WatchOptions) {
	r.t.Helper()
	raw, err := json.Marshal(opts)
	if err != nil {
		r.t.Fatalf("marshal watch options: %v", err)
	}
	if err := r.settings.Set(context.Background(), settings.KeyWatchOptions, raw); err != nil {
		r.t.Fatalf("set watch options: %v", err)
	}
}

// mkdir makes a directory under the rig root and returns it.
func (r *supervisorRig) mkdir(name string) string {
	r.t.Helper()
	dir := filepath.Join(r.dir, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		r.t.Fatalf("mkdir %s: %v", name, err)
	}
	return dir
}

// hasLog reports whether the ring holds a message at or above minLevel for the
// component containing substr.
func (r *supervisorRig) hasLog(minLevel, component, substr string) bool {
	r.t.Helper()
	for _, entry := range r.logger.Entries(logs.Query{MinLevel: minLevel, Component: component}) {
		if strings.Contains(entry.Message, substr) {
			return true
		}
	}
	return false
}

// TestSupervisorStartsPollerWhenInstanceAppears pins the #53 path: a fresh
// install has no poller, the wizard saves one instance, and the settings write
// hook starts the poller (and publishes it to the library API) with an info
// log naming arr.connections.
func TestSupervisorStartsPollerWhenInstanceAppears(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.settings.OnWrite(rig.sup.HandleSettingsWrite)

	// Boot-equivalent: no instance configured, so reconcile starts nothing.
	rig.sup.reconcile(context.Background())
	if rig.sup.library != nil {
		t.Fatal("supervisor built a poller with no arr instance configured")
	}

	rig.enableArrInstance()

	if rig.sup.library == nil {
		t.Fatal("supervisor did not start a poller after an enabled instance appeared")
	}
	if len(rig.attached) != 1 || rig.attached[0] != rig.sup.library {
		t.Fatalf("library API got %v, want the poller the supervisor started", rig.attached)
	}
	if !rig.hasLog("info", "arrsync", "subsystem started after a settings save") {
		t.Error("no info log naming the arr.connections activation")
	}
}

// TestSupervisorDoesNotStartPollerTwice pins idempotency: a second settings save
// must not build (and start) a second poller.
func TestSupervisorDoesNotStartPollerTwice(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.enableArrInstance()

	rig.sup.reconcile(context.Background())
	first := rig.sup.library
	if first == nil {
		t.Fatal("supervisor did not start a poller for an enabled instance")
	}

	rig.sup.reconcile(context.Background())
	if rig.sup.library != first {
		t.Error("second reconcile replaced the running poller")
	}
	if len(rig.attached) != 1 {
		t.Errorf("library API received %d pollers, want 1", len(rig.attached))
	}
}

// canonicalRoot resolves a directory the way watch.New does, so the assertion
// survives a symlinked temp root.
func canonicalRoot(t *testing.T, dir string) string {
	t.Helper()
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatalf("eval symlinks %s: %v", dir, err)
	}
	return resolved
}

// TestSupervisorWarnsInsteadOfSwappingPaths pins the safety rule: a save that
// changes watch_dir while the scanner runs must not cancel or replace it, and
// must log a restart warning instead.
func TestSupervisorWarnsInsteadOfSwappingPaths(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.settings.OnWrite(rig.sup.HandleSettingsWrite)

	firstWatch := rig.mkdir("watch-a")
	rig.setStoragePaths(settings.StoragePaths{WatchDir: firstWatch, WorkDir: filepath.Join(rig.dir, "work")})
	if rig.sup.scanner == nil {
		t.Fatal("supervisor did not start a scanner for a configured watch_dir")
	}
	running := rig.sup.scanner

	secondWatch := rig.mkdir("watch-b")
	rig.setStoragePaths(settings.StoragePaths{WatchDir: secondWatch, WorkDir: filepath.Join(rig.dir, "work")})

	if rig.sup.scanner != running {
		t.Error("a path change replaced the running scanner")
	}
	if roots := running.Roots(); len(roots) != 1 || roots[0] != canonicalRoot(t, firstWatch) {
		t.Errorf("running scanner roots = %v, want the original %v", roots, firstWatch)
	}
	if !rig.hasLog("warn", "watch", "restart") {
		t.Error("no restart-required warning logged for the changed watch_dir")
	}
}

// TestBootCreatesTheTempFolder pins U13: a fresh install stages under
// <DATA_DIR>/temp, the folder boot creates with 0700, and that same path is what
// the settings section serves — so the operator sees where work happens instead
// of an empty field that falls back at job time.
func TestBootCreatesTheTempFolder(t *testing.T) {
	dir := t.TempDir()
	srv, err := newServerWithSecrets(
		Config{DataDir: dir, Listen: "127.0.0.1:0"},
		secrets.Options{DataDir: dir},
	)
	if err != nil {
		t.Fatalf("newServerWithSecrets: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })

	root := filepath.Join(dir, "temp")
	info, err := os.Stat(root)
	if err != nil {
		t.Fatalf("boot did not create the temp folder %s: %v", root, err)
	}
	if !info.IsDir() {
		t.Fatalf("%s mode = %v, want a directory", root, info.Mode())
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("%s mode = %o, want 700", root, perm)
	}

	paths, err := loadStoragePaths(context.Background(), srv.settings)
	if err != nil {
		t.Fatalf("loadStoragePaths: %v", err)
	}
	if paths.WorkDir != root {
		t.Errorf("seeded work_dir = %q, want %q", paths.WorkDir, root)
	}
	// jobs/ belongs to the first stage, not to boot: an empty root is correct.
	if _, err := os.Stat(filepath.Join(root, "jobs")); !os.IsNotExist(err) {
		t.Errorf("boot created the per-job jobs folder (stat err = %v)", err)
	}
}

// TestBootSurvivesAnUnwritableTempFolder pins the appliance rule: a bad mount
// must not stop boot. The supervisor warns and the server keeps serving; the
// job that needs the folder fails with its own error.
func TestBootSurvivesAnUnwritableTempFolder(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	rig := newSupervisorRig(t)
	parent := rig.mkdir("read-only")
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatalf("chmod parent: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(parent, 0o700) })

	workDir := filepath.Join(parent, "temp")
	rig.setStoragePaths(settings.StoragePaths{WorkDir: workDir, VaultDir: rig.mkdir("vault")})

	rig.sup.adoptBoot(context.Background(), bootSubsystems{})

	if !rig.hasLog("warn", "storage", "temp folder is not usable") {
		t.Error("boot did not warn about an unwritable temp folder")
	}
	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Errorf("an unwritable parent grew %s (stat err = %v)", workDir, err)
	}
}

// TestBootRefusesATempFolderInsideTheVault pins the containment rule: a stored
// row from before the check existed must not make boot create a staging root
// inside the vault, where the next pass would reorganise the staged copies. The
// save route refuses the value; this is the upgrade path.
func TestBootRefusesATempFolderInsideTheVault(t *testing.T) {
	ctx := context.Background()
	rig := newSupervisorRig(t)
	vault := rig.mkdir("vault")
	workDir := filepath.Join(vault, "temp")

	legacy, err := json.Marshal(settings.StoragePaths{VaultDir: vault, WorkDir: workDir})
	if err != nil {
		t.Fatalf("marshal storage paths: %v", err)
	}
	if _, err := rig.store.DB.ExecContext(ctx,
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		settings.KeyStoragePaths, string(legacy)); err != nil {
		t.Fatalf("seed legacy storage.paths: %v", err)
	}

	rig.sup.adoptBoot(ctx, bootSubsystems{})

	if _, err := os.Stat(workDir); !os.IsNotExist(err) {
		t.Fatalf("boot created %s inside the vault (stat err = %v)", workDir, err)
	}
	if !rig.hasLog("warn", "storage", "temp folder is not usable") {
		t.Error("boot did not warn that the temp folder is inside the vault")
	}
}

// TestSupervisorKeepsAndStopsThePreviewManager pins the boot-lifecycle holes the
// sync worker's own context exposed: the manager survives into a post-settings
// re-wire, and Stop cancels the generation/sweep loops even when no sync worker
// was started.
func TestSupervisorKeepsAndStopsThePreviewManager(t *testing.T) {
	rig := newSupervisorRig(t)
	manager, err := preview.New(preview.Dependencies{CacheDir: t.TempDir(), Store: rig.store})
	if err != nil {
		t.Fatalf("preview.New: %v", err)
	}
	sup := newSubsystemSupervisor(supervisorWiring{
		Settings:  rig.settings,
		Store:     rig.store,
		Logger:    rig.logger,
		Previewer: manager,
	})
	if sup.previewer != manager {
		t.Fatal("supervisor did not keep the preview manager for a later worker re-wire")
	}

	ctx, cancel := context.WithCancel(context.Background())
	sup.adoptBoot(context.Background(), bootSubsystems{PreviewStop: cancel})
	sup.Stop()
	select {
	case <-ctx.Done():
	default:
		t.Fatal("Stop did not cancel the preview loops' context")
	}
}

// TestPendingRestartKeysTable pins the pure comparison: only running
// subsystems can be pending, keys come in fixed order, vault_dir is reported
// once even when both extract and sync diverge, and values compare after trim.
func TestPendingRestartKeysTable(t *testing.T) {
	tests := []struct {
		name    string
		applied appliedPaths
		current settings.StoragePaths
		want    []string
	}{
		{
			name:    "no running subsystems, changed paths",
			applied: appliedPaths{},
			current: settings.StoragePaths{WatchDir: "/w2", VaultDir: "/v2", WorkDir: "/t2"},
			want:    []string{},
		},
		{
			name: "running subsystems match saved paths",
			applied: appliedPaths{
				scannerRunning: true, scannerWatchDir: "/w",
				extractRunning: true, extractVaultDir: "/v",
				syncRunning: true, syncVaultDir: "/v", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w", VaultDir: "/v", WorkDir: "/t"},
			want:    []string{},
		},
		{
			name: "watch dir changed",
			applied: appliedPaths{
				scannerRunning: true, scannerWatchDir: "/w",
				extractRunning: true, extractVaultDir: "/v",
				syncRunning: true, syncVaultDir: "/v", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w2", VaultDir: "/v", WorkDir: "/t"},
			want:    []string{"storage.paths.watch_dir"},
		},
		{
			name: "vault dir changed for extract",
			applied: appliedPaths{
				extractRunning: true, extractVaultDir: "/v",
			},
			current: settings.StoragePaths{WatchDir: "/w2", VaultDir: "/v2", WorkDir: "/t2"},
			want:    []string{"storage.paths.vault_dir"},
		},
		{
			name: "vault dir changed for sync",
			applied: appliedPaths{
				syncRunning: true, syncVaultDir: "/v", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w2", VaultDir: "/v2", WorkDir: "/t"},
			want:    []string{"storage.paths.vault_dir"},
		},
		{
			name: "vault dir changed for both is deduplicated",
			applied: appliedPaths{
				extractRunning: true, extractVaultDir: "/v",
				syncRunning: true, syncVaultDir: "/v", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w", VaultDir: "/v2", WorkDir: "/t"},
			want:    []string{"storage.paths.vault_dir"},
		},
		{
			name: "vault matches for one and diverges for the other",
			applied: appliedPaths{
				extractRunning: true, extractVaultDir: "/v",
				syncRunning: true, syncVaultDir: "/v2", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w", VaultDir: "/v", WorkDir: "/t"},
			want:    []string{"storage.paths.vault_dir"},
		},
		{
			name: "work dir changed for sync",
			applied: appliedPaths{
				syncRunning: true, syncVaultDir: "/v", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w", VaultDir: "/v", WorkDir: "/t2"},
			want:    []string{"storage.paths.work_dir"},
		},
		{
			name: "work dir changed without sync is not pending",
			applied: appliedPaths{
				extractRunning: true, extractVaultDir: "/v",
			},
			current: settings.StoragePaths{WatchDir: "/w", VaultDir: "/v", WorkDir: "/t2"},
			want:    []string{},
		},
		{
			name: "vault and work changed for sync",
			applied: appliedPaths{
				syncRunning: true, syncVaultDir: "/v", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w", VaultDir: "/v2", WorkDir: "/t2"},
			want:    []string{"storage.paths.vault_dir", "storage.paths.work_dir"},
		},
		{
			name: "all keys in fixed order",
			applied: appliedPaths{
				scannerRunning: true, scannerWatchDir: "/w",
				extractRunning: true, extractVaultDir: "/v",
				syncRunning: true, syncVaultDir: "/v", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w2", VaultDir: "/v2", WorkDir: "/t2"},
			want:    []string{"storage.paths.watch_dir", "storage.paths.vault_dir", "storage.paths.work_dir"},
		},
		{
			name: "trimmed values compare equal",
			applied: appliedPaths{
				scannerRunning: true, scannerWatchDir: " /w ",
				extractRunning: true, extractVaultDir: "/v\t",
				syncRunning: true, syncVaultDir: " /v", syncWorkDir: "\t/t ",
			},
			current: settings.StoragePaths{WatchDir: "/w\n", VaultDir: " /v ", WorkDir: "/t"},
			want:    []string{},
		},
		{
			name: "trimmed comparison detects real change",
			applied: appliedPaths{
				scannerRunning: true, scannerWatchDir: " /w ",
			},
			current: settings.StoragePaths{WatchDir: " /w2 "},
			want:    []string{"storage.paths.watch_dir"},
		},
		{
			name: "output dir is never restart required",
			applied: appliedPaths{
				scannerRunning: true, scannerWatchDir: "/w",
				extractRunning: true, extractVaultDir: "/v",
				syncRunning: true, syncVaultDir: "/v", syncWorkDir: "/t",
			},
			current: settings.StoragePaths{WatchDir: "/w", VaultDir: "/v", WorkDir: "/t", OutputDir: "/out2"},
			want:    []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := pendingRestartKeys(tc.applied, tc.current)
			if got == nil {
				t.Fatal("pendingRestartKeys returned nil, want non-nil slice")
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("pendingRestartKeys() = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestPendingRestartKeysNilSubsystemsNotPending pins that nothing is pending
// when no subsystem is running: the saved path belongs to a future start.
func TestPendingRestartKeysNilSubsystemsNotPending(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.setStoragePaths(settings.StoragePaths{
		WatchDir: rig.mkdir("watch"),
		VaultDir: rig.mkdir("vault"),
		WorkDir:  filepath.Join(rig.dir, "work"),
	})
	rig.sup.adoptBoot(context.Background(), bootSubsystems{})

	got := rig.sup.PendingRestartKeys(context.Background())
	if got == nil || len(got) != 0 {
		t.Fatalf("PendingRestartKeys with no running subsystems = %v, want non-nil empty", got)
	}
}

// TestPendingRestartKeysJustStartedNotPending pins that a subsystem started by
// the supervisor after a save adopts the saved paths, and that diverging after
// it started reports the key until the saved value is reverted.
func TestPendingRestartKeysJustStartedNotPending(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.settings.OnWrite(rig.sup.HandleSettingsWrite)

	initial := settings.StoragePaths{
		WatchDir: rig.mkdir("watch-a"),
		VaultDir: rig.mkdir("vault-a"),
		WorkDir:  filepath.Join(rig.dir, "work-a"),
	}
	rig.setStoragePaths(initial)
	if rig.sup.scanner == nil || rig.sup.extract == nil || rig.sup.sync == nil {
		t.Fatalf("supervisor did not start all subsystems: scanner=%v extract=%v sync=%v",
			rig.sup.scanner != nil, rig.sup.extract != nil, rig.sup.sync != nil)
	}

	if got := rig.sup.PendingRestartKeys(context.Background()); len(got) != 0 {
		t.Fatalf("just-started subsystems reported pending keys %v, want none", got)
	}

	changed := settings.StoragePaths{
		WatchDir: rig.mkdir("watch-b"),
		VaultDir: rig.mkdir("vault-b"),
		WorkDir:  filepath.Join(rig.dir, "work-b"),
	}
	rig.setStoragePaths(changed)
	want := []string{"storage.paths.watch_dir", "storage.paths.vault_dir", "storage.paths.work_dir"}
	if got := rig.sup.PendingRestartKeys(context.Background()); !slices.Equal(got, want) {
		t.Fatalf("PendingRestartKeys after path change = %v, want %v", got, want)
	}

	rig.setStoragePaths(initial)
	if got := rig.sup.PendingRestartKeys(context.Background()); len(got) != 0 {
		t.Fatalf("PendingRestartKeys after revert = %v, want none", got)
	}
}

// TestPendingRestartKeysReadErrorTolerant pins that a corrupt or unreadable
// storage.paths row is logged and reported as no pending keys rather than
// breaking the settings API.
func TestPendingRestartKeysReadErrorTolerant(t *testing.T) {
	rig := newSupervisorRig(t)
	if _, err := rig.store.DB.ExecContext(context.Background(),
		`INSERT INTO settings (key, value) VALUES (?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		settings.KeyStoragePaths, "{not json"); err != nil {
		t.Fatalf("seed corrupt storage.paths: %v", err)
	}

	got := rig.sup.PendingRestartKeys(context.Background())
	if got == nil || len(got) != 0 {
		t.Fatalf("PendingRestartKeys on read error = %v, want non-nil empty", got)
	}
	if !rig.hasLog("warn", "supervisor", "could not re-read storage.paths") {
		t.Error("no warning logged for the storage.paths read error")
	}
}

// TestWatchScanStatusNoScannerReportsUnavailable pins that a supervisor with no
// running scanner (watch_dir unconfigured or scanner disabled at boot) reports
// ok=false rather than a zero-valued status.
func TestWatchScanStatusNoScannerReportsUnavailable(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.sup.adoptBoot(context.Background(), bootSubsystems{})

	status, ok := rig.sup.WatchScanStatus()
	if ok {
		t.Fatalf("WatchScanStatus with no scanner = (%+v, true), want ok=false", status)
	}
	if status.Scanning || status.PendingStability != 0 || status.StabilityWindow != 0 {
		t.Errorf("WatchScanStatus with no scanner = %+v, want zero status", status)
	}
}

// TestWatchScanStatusReportsBootAdoptedScanner pins that the scanner boot
// adopted is visible with its adopted stability window.
func TestWatchScanStatusReportsBootAdoptedScanner(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.setWatchOptions(settings.WatchOptions{ScanIntervalSec: 60, StabilityCheckIntervalSec: 8})
	rig.setStoragePaths(settings.StoragePaths{WatchDir: rig.mkdir("watch")})

	scanner, err := wireScanner(context.Background(), scannerWiring{
		Settings: rig.settings,
		Store:    rig.store,
		Logf:     func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("wireScanner: %v", err)
	}
	if scanner == nil {
		t.Fatal("wireScanner returned nil for a configured watch_dir")
	}
	rig.sup.adoptBoot(context.Background(), bootSubsystems{Scanner: scanner})

	status, ok := rig.sup.WatchScanStatus()
	if !ok {
		t.Fatal("WatchScanStatus with an adopted scanner = ok=false, want true")
	}
	if status.StabilityWindow != 8*time.Second {
		t.Errorf("StabilityWindow = %v, want 8s", status.StabilityWindow)
	}
}

// TestWatchScanStatusReportsSupervisorStartedScanner pins that a scanner the
// supervisor starts after a settings save is reported too.
func TestWatchScanStatusReportsSupervisorStartedScanner(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.settings.OnWrite(rig.sup.HandleSettingsWrite)
	rig.sup.adoptBoot(context.Background(), bootSubsystems{})
	rig.setWatchOptions(settings.WatchOptions{ScanIntervalSec: 60, StabilityCheckIntervalSec: 8})

	if _, ok := rig.sup.WatchScanStatus(); ok {
		t.Fatal("WatchScanStatus before watch_dir is configured = ok=true, want false")
	}

	rig.setStoragePaths(settings.StoragePaths{WatchDir: rig.mkdir("watch")})
	if rig.sup.scanner == nil {
		t.Fatal("supervisor did not start a scanner for a configured watch_dir")
	}

	status, ok := rig.sup.WatchScanStatus()
	if !ok {
		t.Fatal("WatchScanStatus after a supervisor-started scanner = ok=false, want true")
	}
	if status.StabilityWindow != 8*time.Second {
		t.Errorf("StabilityWindow = %v, want 8s", status.StabilityWindow)
	}
}

// TestWatchScanStatusConcurrentWithReconcile pins that reading the status does
// not deadlock against settings reconciliation or concurrent status readers.
func TestWatchScanStatusConcurrentWithReconcile(t *testing.T) {
	rig := newSupervisorRig(t)
	rig.settings.OnWrite(rig.sup.HandleSettingsWrite)
	rig.sup.adoptBoot(context.Background(), bootSubsystems{})
	rig.setWatchOptions(settings.WatchOptions{ScanIntervalSec: 60, StabilityCheckIntervalSec: 8})
	rig.setStoragePaths(settings.StoragePaths{WatchDir: rig.mkdir("watch")})

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 2000; i++ {
			if _, ok := rig.sup.WatchScanStatus(); !ok {
				t.Errorf("WatchScanStatus iteration %d = ok=false", i)
				return
			}
			rig.sup.HandleSettingsWrite(nil)
		}
	}()
	select {
	case <-done:
	case <-time.After(testPollDeadline):
		t.Fatal("WatchScanStatus deadlocked with settings reconciliation")
	}
}

// TestBootedServerWatchFilesCarriesWatchScanStatus pins the composition-root
// wiring: a booted server with a seeded watch_dir serves watch_scan on
// GET /api/watch/files, and an unconfigured watch_dir omits it.
func TestBootedServerWatchFilesCarriesWatchScanStatus(t *testing.T) {
	tests := []struct {
		name        string
		seedWatch   bool
		wantPresent bool
	}{
		{name: "seeded watch_dir", seedWatch: true, wantPresent: true},
		{name: "unconfigured watch_dir", seedWatch: false, wantPresent: false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			dataDir := t.TempDir()
			if tc.seedWatch {
				pre, err := store.Open(dataDir)
				if err != nil {
					t.Fatalf("store.Open: %v", err)
				}
				preSettings := settings.New(pre.DB)
				if err := preSettings.Seed(ctx, dataDir); err != nil {
					_ = pre.Close()
					t.Fatalf("seed settings: %v", err)
				}
				watchDir := filepath.Join(dataDir, "watch")
				if err := os.MkdirAll(watchDir, 0o700); err != nil {
					_ = pre.Close()
					t.Fatalf("mkdir watch: %v", err)
				}
				rawPaths, err := json.Marshal(settings.StoragePaths{
					WatchDir: watchDir,
					WorkDir:  filepath.Join(dataDir, "temp"),
				})
				if err != nil {
					_ = pre.Close()
					t.Fatalf("marshal storage paths: %v", err)
				}
				if err := preSettings.Set(ctx, settings.KeyStoragePaths, rawPaths); err != nil {
					_ = pre.Close()
					t.Fatalf("set storage paths: %v", err)
				}
				watchRaw, err := json.Marshal(settings.WatchOptions{
					ScanIntervalSec:           60,
					StabilityCheckIntervalSec: 8,
				})
				if err != nil {
					_ = pre.Close()
					t.Fatalf("marshal watch options: %v", err)
				}
				if err := preSettings.Set(ctx, settings.KeyWatchOptions, watchRaw); err != nil {
					_ = pre.Close()
					t.Fatalf("set watch options: %v", err)
				}
				if err := pre.Close(); err != nil {
					t.Fatalf("close pre-seed store: %v", err)
				}
			}

			srv, err := newServerWithSecrets(
				Config{DataDir: dataDir, Listen: "127.0.0.1:0"},
				secrets.Options{DataDir: dataDir},
			)
			if err != nil {
				t.Fatalf("newServerWithSecrets: %v", err)
			}
			t.Cleanup(func() {
				if err := srv.Close(); err != nil {
					t.Errorf("Close: %v", err)
				}
			})

			serveCtx, serveCancel := context.WithCancel(ctx)
			defer serveCancel()
			base, _ := serveForTest(t, srv, serveCtx)

			jar, _ := cookiejar.New(nil)
			client := &http.Client{Jar: jar, Timeout: testHTTPTimeout}
			if code, _, body := doRestartHTTP(t, client, http.MethodPost, base+"/api/auth/setup",
				[]byte(`{"username":"admin","password":"correct horse"}`)); code != http.StatusOK && code != http.StatusCreated {
				t.Fatalf("POST /api/auth/setup = %d: %s", code, body)
			}

			code, _, body := doRestartHTTP(t, client, http.MethodGet, base+"/api/watch/files", nil)
			if code != http.StatusOK {
				t.Fatalf("GET /api/watch/files = %d: %s", code, body)
			}
			var listing struct {
				WatchScan *struct {
					Scanning          bool  `json:"scanning"`
					PendingStability  int   `json:"pending_stability"`
					StabilityWindowMS int64 `json:"stability_window_ms"`
				} `json:"watch_scan"`
			}
			if err := json.Unmarshal(body, &listing); err != nil {
				t.Fatalf("decode watch files: %v (%s)", err, body)
			}
			if !tc.wantPresent {
				if listing.WatchScan != nil {
					t.Fatalf("watch_scan = %+v, want omitted for an unconfigured watch_dir", *listing.WatchScan)
				}
				return
			}
			if listing.WatchScan == nil {
				t.Fatalf("watch_scan omitted for a seeded watch_dir: %s", body)
			}
			if listing.WatchScan.StabilityWindowMS != 8000 {
				t.Errorf("stability_window_ms = %d, want 8000", listing.WatchScan.StabilityWindowMS)
			}
		})
	}
}
