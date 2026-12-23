package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/secrets"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

func TestRestartSignalRequestBeforeBindCancelsOnBind(t *testing.T) {
	var sig restartSignal
	if sig.Requested() {
		t.Fatal("fresh restartSignal reports requested")
	}
	sig.request()
	if !sig.Requested() {
		t.Fatal("restartSignal.Requested() = false after request")
	}
	cancelled := 0
	sig.bind(func() { cancelled++ })
	if cancelled != 1 {
		t.Fatalf("bind after request called cancel %d times, want 1", cancelled)
	}
}

func TestRestartSignalBindBeforeRequestCancelsOnRequest(t *testing.T) {
	var sig restartSignal
	cancelled := 0
	sig.bind(func() { cancelled++ })
	if cancelled != 0 {
		t.Fatalf("bind without request called cancel %d times, want 0", cancelled)
	}
	if sig.Requested() {
		t.Fatal("restartSignal.Requested() = true before request")
	}
	sig.request()
	if cancelled != 1 {
		t.Fatalf("request after bind called cancel %d times, want 1", cancelled)
	}
	if !sig.Requested() {
		t.Fatal("restartSignal.Requested() = false after request")
	}
}

type restartSettingsEnvelope struct {
	Settings        map[string]json.RawMessage `json:"settings"`
	RestartRequired []string                   `json:"restart_required"`
}

func doRestartHTTP(t *testing.T, client *http.Client, method, url string, body []byte) (int, http.Header, []byte) {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rdr)
	if err != nil {
		t.Fatalf("new request %s %s: %v", method, url, err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read %s %s: %v", method, url, err)
	}
	return resp.StatusCode, resp.Header, raw
}

func decodeRestartSettings(t *testing.T, raw []byte) restartSettingsEnvelope {
	t.Helper()
	var env restartSettingsEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode settings envelope: %v (%s)", err, raw)
	}
	if env.RestartRequired == nil {
		t.Fatalf("restart_required is null, want an array: %s", raw)
	}
	return env
}

// seedActiveRestartTestJob inserts one active (queued) sync job so the restart
// endpoint's active-job guard has a real row to refuse.
func seedActiveRestartTestJob(t *testing.T, srv *server, dir string) int64 {
	t.Helper()
	res, err := srv.store.DB.Exec(
		`INSERT INTO vault_media (media_type, title, year, vault_folder_path)
		 VALUES ('movie', 'Restart Test', 2020, ?)`, filepath.Join(dir, "vault"))
	if err != nil {
		t.Fatalf("insert vault_media: %v", err)
	}
	mediaID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("vault_media id: %v", err)
	}
	res, err = srv.store.DB.Exec(
		`INSERT INTO audio_tracks
		    (vault_media_id, group_uuid, lang_iso2, variant, file_path, sha256, codec, channels, channel_count)
		 VALUES (?, 'restart-group', 'pl', 'dubbing', ?, 'sha', 'pcm_s16le', '5.1', 6)`,
		mediaID, filepath.Join(dir, "Restart Test.pl.mka"))
	if err != nil {
		t.Fatalf("insert audio_tracks: %v", err)
	}
	trackID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("audio_tracks id: %v", err)
	}
	res, err = srv.store.DB.Exec(
		`INSERT INTO sync_mux_jobs (target_track_id, target_video_path, target_lang_iso2, status)
		 VALUES (?, ?, 'pl', 'queued')`,
		trackID, filepath.Join(dir, "Restart Test (2020).mkv"))
	if err != nil {
		t.Fatalf("insert sync_mux_jobs: %v", err)
	}
	jobID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("sync_mux_jobs id: %v", err)
	}
	return jobID
}

// TestRestartWiringEndToEnd exercises the composition root: the settings
// envelope reports pending keys from the booted scanner, the restart route is
// admin-only and guarded by active sync jobs, and after a 202 plus fresh boot
// the saved path is applied and the pending list clears while the session
// cookie stays valid.
func TestRestartWiringEndToEnd(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	watchA := filepath.Join(root, "watch-a")
	watchB := filepath.Join(root, "watch-b")
	for _, dir := range []string{watchA, watchB} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	workDir := filepath.Join(dataDir, "temp")

	// Pre-seed the database so the real composition root boots a scanner
	// against watchA. A pending restart only exists when a saved path differs
	// from the one a running subsystem was built with.
	pre, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	preSettings := settings.New(pre.DB)
	if err := preSettings.Seed(ctx, dataDir); err != nil {
		_ = pre.Close()
		t.Fatalf("seed settings: %v", err)
	}
	rawPaths, err := json.Marshal(settings.StoragePaths{WatchDir: watchA, WorkDir: workDir})
	if err != nil {
		_ = pre.Close()
		t.Fatalf("marshal storage paths: %v", err)
	}
	if err := preSettings.Set(ctx, settings.KeyStoragePaths, rawPaths); err != nil {
		_ = pre.Close()
		t.Fatalf("set storage paths: %v", err)
	}
	if err := pre.Close(); err != nil {
		t.Fatalf("close pre-seed store: %v", err)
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
	if srv.restart == nil {
		t.Fatal("server.restart is nil")
	}
	if srv.sup == nil || srv.sup.scanner == nil {
		t.Fatal("boot did not start the watch scanner for the seeded watch_dir")
	}

	serveCtx, serveCancel := context.WithCancel(ctx)
	defer serveCancel()
	base, serveDone := serveForTest(t, srv, serveCtx)

	anon := &http.Client{Timeout: testHTTPTimeout}
	if code, _, body := doRestartHTTP(t, anon, http.MethodPost, base+"/api/system/restart", nil); code != http.StatusUnauthorized {
		t.Fatalf("anonymous POST restart = %d, want 401 (%s)", code, body)
	}

	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: testHTTPTimeout}
	if code, _, body := doRestartHTTP(t, client, http.MethodPost, base+"/api/auth/setup",
		[]byte(`{"username":"admin","password":"correct horse"}`)); code != http.StatusOK && code != http.StatusCreated {
		t.Fatalf("POST /api/auth/setup = %d: %s", code, body)
	}

	code, _, body := doRestartHTTP(t, client, http.MethodGet, base+"/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/settings = %d: %s", code, body)
	}
	env := decodeRestartSettings(t, body)
	if len(env.RestartRequired) != 0 {
		t.Fatalf("initial restart_required = %v, want []", env.RestartRequired)
	}

	putBody, err := json.Marshal(map[string]any{
		"settings": map[string]any{
			settings.KeyStoragePaths: settings.StoragePaths{WatchDir: watchB, WorkDir: workDir},
		},
	})
	if err != nil {
		t.Fatalf("marshal PUT: %v", err)
	}
	code, _, body = doRestartHTTP(t, client, http.MethodPut, base+"/api/settings", putBody)
	if code != http.StatusOK {
		t.Fatalf("PUT /api/settings = %d: %s", code, body)
	}
	env = decodeRestartSettings(t, body)
	if !slices.Equal(env.RestartRequired, []string{"storage.paths.watch_dir"}) {
		t.Fatalf("PUT restart_required = %v, want [storage.paths.watch_dir]", env.RestartRequired)
	}

	code, _, body = doRestartHTTP(t, client, http.MethodGet, base+"/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/settings after PUT = %d: %s", code, body)
	}
	env = decodeRestartSettings(t, body)
	if !slices.Equal(env.RestartRequired, []string{"storage.paths.watch_dir"}) {
		t.Fatalf("GET restart_required = %v, want [storage.paths.watch_dir]", env.RestartRequired)
	}

	jobID := seedActiveRestartTestJob(t, srv, root)
	code, _, body = doRestartHTTP(t, client, http.MethodPost, base+"/api/system/restart", nil)
	if code != http.StatusConflict {
		t.Fatalf("POST restart with active sync job = %d, want 409 (%s)", code, body)
	}
	if want := `{"error":"cannot restart while a sync job is active; finish or cancel it first"}`; string(body) != want {
		t.Errorf("active-job response body = %q, want %q", body, want)
	}
	if _, err := srv.store.DB.ExecContext(ctx, `DELETE FROM sync_mux_jobs WHERE id = ?`, jobID); err != nil {
		t.Fatalf("clear active sync job: %v", err)
	}

	code, _, body = doRestartHTTP(t, client, http.MethodPost, base+"/api/system/restart", nil)
	if code != http.StatusAccepted {
		t.Fatalf("POST restart = %d, want 202 (%s)", code, body)
	}
	if string(body) != `{"restarting":true}` {
		t.Errorf("restart response body = %q, want restarting ack", body)
	}

	select {
	case err := <-serveDone:
		if err != nil {
			t.Fatalf("Serve returned %v after restart, want nil", err)
		}
	case <-time.After(testServeStartTimeout):
		t.Fatal("restart request did not stop Serve")
	}
	if !srv.RestartRequested() {
		t.Fatal("RestartRequested() = false after the 202 restart request")
	}
	if err := srv.Close(); err != nil {
		t.Fatalf("Close after restart: %v", err)
	}

	// A fresh boot on the same DATA_DIR is the next process image: the saved
	// watch_dir is applied on boot, pending clears, and the persisted session
	// cookie still authenticates the same client.
	restarted, err := newServerWithSecrets(
		Config{DataDir: dataDir, Listen: "127.0.0.1:0"},
		secrets.Options{DataDir: dataDir},
	)
	if err != nil {
		t.Fatalf("newServerWithSecrets after restart: %v", err)
	}
	t.Cleanup(func() {
		if err := restarted.Close(); err != nil {
			t.Errorf("restarted Close: %v", err)
		}
	})
	if restarted.sup == nil || restarted.sup.scanner == nil {
		t.Fatal("restarted server did not start the watch scanner")
	}
	restartCtx, restartCancel := context.WithCancel(ctx)
	defer restartCancel()
	base2, serveDone2 := serveForTest(t, restarted, restartCtx)

	code, _, body = doRestartHTTP(t, client, http.MethodGet, base2+"/api/settings", nil)
	if code != http.StatusOK {
		t.Fatalf("GET /api/settings after restart with saved session = %d: %s", code, body)
	}
	env = decodeRestartSettings(t, body)
	if len(env.RestartRequired) != 0 {
		t.Fatalf("restart_required after boot = %v, want []", env.RestartRequired)
	}
	var stored settings.StoragePaths
	if err := json.Unmarshal(env.Settings[settings.KeyStoragePaths], &stored); err != nil {
		t.Fatalf("decode storage.paths after restart: %v", err)
	}
	if stored.WatchDir != watchB {
		t.Errorf("storage.paths.watch_dir after restart = %q, want %q", stored.WatchDir, watchB)
	}

	restartCancel()
	select {
	case err := <-serveDone2:
		if err != nil {
			t.Fatalf("restarted Serve returned %v", err)
		}
	case <-time.After(testServeStartTimeout):
		t.Fatal("restarted server did not shut down")
	}
}

// runRestartContext runs runContext against a keyfile-backed real server and
// requests a restart as soon as newServerFn returns, so Serve observes the
// request through the production wiring.
func runRestartContext(t *testing.T, configure func(*server)) (int, string, string) {
	t.Helper()
	dataDir := filepath.Join(t.TempDir(), "data")
	created := make(chan *server, 1)
	prevNew := newServerFn
	newServerFn = func(cfg Config) (*server, error) {
		s, err := newServerWithSecrets(cfg, secrets.Options{DataDir: cfg.DataDir})
		if err != nil {
			return nil, err
		}
		if configure != nil {
			configure(s)
		}
		created <- s
		return s, nil
	}
	t.Cleanup(func() { newServerFn = prevNew })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	go func() {
		done <- runContext(ctx, []string{"--data-dir", dataDir, "--listen", "127.0.0.1:0"}, &stdout, &stderr)
	}()

	select {
	case srv := <-created:
		srv.restart.request()
	case code := <-done:
		t.Fatalf("runContext exited %d before building the server (stderr: %q)", code, stderr.String())
	case <-time.After(testServeStartTimeout):
		t.Fatal("runContext did not build a server")
	}
	select {
	case code := <-done:
		return code, stdout.String(), stderr.String()
	case <-time.After(testServeStartTimeout):
		t.Fatal("runContext did not return after the restart request")
	}
	return 0, "", ""
}

func TestRestartRunContextReexecutesAfterClose(t *testing.T) {
	var (
		calls                  int
		gotExe                 string
		gotArgv, gotEnv        []string
		storeReachableAtReexec bool
		srvRef                 *server
	)
	prevReexec := reexec
	reexec = func(exe string, argv, env []string) error {
		calls++
		gotExe = exe
		gotArgv = append([]string(nil), argv...)
		gotEnv = append([]string(nil), env...)
		if srvRef != nil && srvRef.store.DB.Ping() == nil {
			storeReachableAtReexec = true
		}
		return nil
	}
	t.Cleanup(func() { reexec = prevReexec })

	code, stdout, stderr := runRestartContext(t, func(s *server) { srvRef = s })
	if code != 0 {
		t.Fatalf("runContext = %d, want 0 (stderr: %q)", code, stderr)
	}
	if calls != 1 {
		t.Fatalf("reexec calls = %d, want 1", calls)
	}
	wantExe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	if gotExe != wantExe {
		t.Errorf("reexec executable = %q, want %q", gotExe, wantExe)
	}
	if !slices.Equal(gotArgv, os.Args) {
		t.Errorf("reexec argv = %v, want %v", gotArgv, os.Args)
	}
	if !slices.Equal(gotEnv, os.Environ()) {
		t.Error("reexec environment does not match os.Environ()")
	}
	if storeReachableAtReexec {
		t.Error("store was still open when reexec ran; Close must finish first")
	}
	if !strings.Contains(stdout, "dubarr: restarting") {
		t.Errorf("stdout missing restarting line: %q", stdout)
	}
	if strings.Contains(stdout, "dubarr: shut down") {
		t.Errorf("stdout still reports ordinary shutdown: %q", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr = %q, want empty", stderr)
	}
}

func TestRestartRunContextReexecFailureExitsOne(t *testing.T) {
	prevReexec := reexec
	reexec = func(string, []string, []string) error {
		return errors.New("exec exploded")
	}
	t.Cleanup(func() { reexec = prevReexec })

	code, stdout, stderr := runRestartContext(t, nil)
	if code != 1 {
		t.Fatalf("runContext = %d, want 1", code)
	}
	if !strings.Contains(stderr, "dubarr: restart failed: exec exploded") {
		t.Errorf("stderr = %q, want restart failure diagnostic", stderr)
	}
	if !strings.Contains(stdout, "dubarr: restarting") {
		t.Errorf("stdout missing restarting line: %q", stdout)
	}
}

func TestRestartRunContextCloseFailureDoesNotReexec(t *testing.T) {
	calls := 0
	prevReexec := reexec
	reexec = func(string, []string, []string) error {
		calls++
		return nil
	}
	t.Cleanup(func() { reexec = prevReexec })

	code, stdout, stderr := runRestartContext(t, func(s *server) {
		s.closeErr = errors.New("store close failed")
	})
	if code != 1 {
		t.Fatalf("runContext = %d, want 1", code)
	}
	if calls != 0 {
		t.Fatalf("reexec calls = %d, want 0 when Close failed", calls)
	}
	if !strings.Contains(stderr, "dubarr: close before restart: store close failed") {
		t.Errorf("stderr = %q, want close-before-restart diagnostic", stderr)
	}
	if strings.Contains(stderr, "dubarr: close: store close failed") {
		t.Errorf("stderr has duplicate deferred Close error: %q", stderr)
	}
	if strings.Contains(stdout, "dubarr: restarting") {
		t.Errorf("stdout reported restarting after Close failed: %q", stdout)
	}
}

func TestRunContextOrdinaryShutdownNeverReexecs(t *testing.T) {
	calls := 0
	prevReexec := reexec
	reexec = func(string, []string, []string) error {
		calls++
		return nil
	}
	t.Cleanup(func() { reexec = prevReexec })

	prevNew := newServerFn
	newServerFn = func(cfg Config) (*server, error) {
		return newServerWithSecrets(cfg, secrets.Options{DataDir: cfg.DataDir})
	}
	t.Cleanup(func() { newServerFn = prevNew })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var stdout, stderr bytes.Buffer
	code := runContext(ctx,
		[]string{"--data-dir", filepath.Join(t.TempDir(), "data"), "--listen", "127.0.0.1:0"},
		&stdout, &stderr)
	if code != 0 {
		t.Fatalf("runContext = %d, want 0 (stderr: %q)", code, stderr.String())
	}
	if calls != 0 {
		t.Fatalf("ordinary shutdown called reexec %d times, want 0", calls)
	}
	if !strings.Contains(stdout.String(), "dubarr: shut down") {
		t.Errorf("stdout missing shutdown line: %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "dubarr: restarting") {
		t.Errorf("ordinary shutdown printed restarting: %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}

// TestRestartRequestDuringSignalShutdownDoesNotReexec covers a keep-alive
// restart POST reaching the server after SIGINT/SIGTERM has cancelled the
// parent context. The request can still record restartSignal.requested while
// handlers drain; that must not turn the signal-driven shutdown into a re-exec.
func TestRestartRequestDuringSignalShutdownDoesNotReexec(t *testing.T) {
	calls := 0
	prevReexec := reexec
	reexec = func(string, []string, []string) error {
		calls++
		return nil
	}
	t.Cleanup(func() { reexec = prevReexec })

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("reserve listen address: %v", err)
	}
	addr := ln.Addr().String()
	if err := ln.Close(); err != nil {
		t.Fatalf("release listen address: %v", err)
	}

	entered := make(chan struct{})
	release := make(chan struct{})
	var (
		enteredOnce sync.Once
		releaseOnce sync.Once
	)
	releaseHandler := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseHandler()
	srvCh := make(chan *server, 1)

	prevNew := newServerFn
	newServerFn = func(cfg Config) (*server, error) {
		s, err := newServerWithSecrets(cfg, secrets.Options{DataDir: cfg.DataDir})
		if err != nil {
			return nil, err
		}
		// Park one handler in flight so graceful shutdown cannot finish until
		// the test has injected the late restart request.
		s.http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			enteredOnce.Do(func() { close(entered) })
			<-release
			s.mux.ServeHTTP(w, r)
		})
		srvCh <- s
		return s, nil
	}
	t.Cleanup(func() { newServerFn = prevNew })

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stdout, stderr bytes.Buffer
	done := make(chan int, 1)
	dataDir := filepath.Join(t.TempDir(), "data")
	go func() {
		done <- runContext(ctx, []string{"--data-dir", dataDir, "--listen", addr}, &stdout, &stderr)
	}()

	var srv *server
	select {
	case srv = <-srvCh:
	case code := <-done:
		t.Fatalf("runContext exited %d before building the server (stderr: %q)", code, stderr.String())
	case <-time.After(testServeStartTimeout):
		t.Fatal("runContext did not build a server")
	}

	dialDeadline := time.Now().Add(testServeStartTimeout)
	for {
		conn, derr := net.DialTimeout("tcp", addr, 250*time.Millisecond)
		if derr == nil {
			_ = conn.Close()
			break
		}
		if time.Now().After(dialDeadline) {
			t.Fatalf("server did not listen on %s: %v", addr, derr)
		}
		time.Sleep(10 * time.Millisecond)
	}
	client := &http.Client{Timeout: testHTTPTimeout}
	reqDone := make(chan error, 1)
	go func() {
		resp, rerr := client.Get("http://" + addr + "/api/health")
		if rerr != nil {
			reqDone <- rerr
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, resp.Body)
		reqDone <- nil
	}()
	select {
	case <-entered:
	case <-time.After(testServeStartTimeout):
		t.Fatal("in-flight request did not reach the handler")
	}

	shutdownStarted := make(chan struct{})
	var shutdownOnce sync.Once
	srv.http.RegisterOnShutdown(func() {
		shutdownOnce.Do(func() { close(shutdownStarted) })
	})

	// Simulate SIGINT/SIGTERM cancelling the parent context, then a late
	// restart request arriving on a draining connection.
	cancel()
	select {
	case <-shutdownStarted:
	case <-time.After(testServeStartTimeout):
		t.Fatal("graceful shutdown did not start after parent cancellation")
	}
	srv.restart.request()
	releaseHandler()

	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("runContext = %d, want 0 (stderr: %q)", code, stderr.String())
		}
	case <-time.After(testServeStartTimeout):
		t.Fatal("runContext did not return after shutdown")
	}
	if err := <-reqDone; err != nil {
		t.Fatalf("in-flight request: %v", err)
	}
	if calls != 0 {
		t.Fatalf("signal shutdown called reexec %d times, want 0", calls)
	}
	if !strings.Contains(stdout.String(), "dubarr: shut down") {
		t.Errorf("stdout missing shutdown line: %q", stdout.String())
	}
	if strings.Contains(stdout.String(), "dubarr: restarting") {
		t.Errorf("signal shutdown printed restarting: %q", stdout.String())
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}
}
