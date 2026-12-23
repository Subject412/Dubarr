package libraryimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/source"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// boundedProbeRunner tracks how many fake ffprobe calls run at once so the
// listing worker pool can be checked without observing internal scheduling.
// The first two probes rendezvous on concurrent so the test proves overlapping
// probes without racing a timer.
type boundedProbeRunner struct {
	calls       atomic.Int64
	inFlight    atomic.Int64
	maxInFlight atomic.Int64
	entered     atomic.Int64
	concurrent  chan struct{}
}

func (r *boundedProbeRunner) run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	r.calls.Add(1)
	cur := r.inFlight.Add(1)
	for {
		max := r.maxInFlight.Load()
		if cur <= max || r.maxInFlight.CompareAndSwap(max, cur) {
			break
		}
	}
	defer r.inFlight.Add(-1)
	if r.concurrent != nil {
		switch n := r.entered.Add(1); n {
		case 1:
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			select {
			case <-r.concurrent:
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-timer.C:
				return nil, errors.New("bounded runner: concurrent probe never started")
			}
		case 2:
			close(r.concurrent)
		}
	}
	return []byte(harnessProbeJSON), nil
}

// TestWatchFilesLargeQueueProbesConcurrentlyWithinWorkers pins the bounded
// worker pool: a large queue probes with more than one ffprobe in flight, never
// above watchProbeWorkers, and a warm second listing performs no new probes and
// returns identical candidates.
func TestWatchFilesLargeQueueProbesConcurrentlyWithinWorkers(t *testing.T) {
	const rows = 300
	runner := &boundedProbeRunner{concurrent: make(chan struct{})}
	prober := probe.New(probe.Dependencies{
		FFprobePath: "ffprobe",
		LookPath:    func(string) (string, error) { return "ffprobe", nil },
		Run:         runner.run,
	})
	h := newHarnessWithDeps(t, func(d *Dependencies) { d.Prober = prober })
	if h.svc.watchProbeWorkers != watchProbeWorkers {
		t.Fatalf("watchProbeWorkers = %d, want default %d", h.svc.watchProbeWorkers, watchProbeWorkers)
	}
	if h.svc.watchListingProbeBudget != watchListingProbeBudget {
		t.Fatalf("watchListingProbeBudget = %v, want default %v", h.svc.watchListingProbeBudget, watchListingProbeBudget)
	}
	watchDir := t.TempDir()
	h.setWatchDir(t, watchDir)
	seedLargeWatchQueue(t, h, watchDir, rows)

	body1 := decodeWatchFiles(t, h.request(http.MethodGet, "/api/watch/files"))
	firstCalls := runner.calls.Load()
	maxSeen := runner.maxInFlight.Load()
	if firstCalls != rows {
		t.Fatalf("first listing probes = %d, want %d", firstCalls, rows)
	}
	if maxSeen <= 1 {
		t.Errorf("max in-flight probes = %d, want > 1 (probes must run concurrently)", maxSeen)
	}
	if maxSeen > watchProbeWorkers {
		t.Errorf("max in-flight probes = %d, want <= %d", maxSeen, watchProbeWorkers)
	}
	if len(body1.Items) != rows {
		t.Fatalf("first listing items = %d, want %d", len(body1.Items), rows)
	}

	body2 := decodeWatchFiles(t, h.request(http.MethodGet, "/api/watch/files"))
	if got := runner.calls.Load(); got != firstCalls {
		t.Errorf("warm listing probes = %d, want 0 additional (total %d)", got-firstCalls, firstCalls)
	}
	if !reflect.DeepEqual(body1.Items, body2.Items) {
		t.Error("warm listing candidates differ from the first listing")
	}
}

// hangingProbeRunner blocks until the probe context ends while hang is set, so
// a listing with a shrunk budget must answer without waiting for ffprobe.
type hangingProbeRunner struct {
	calls    atomic.Int64
	hang     atomic.Bool
	returned chan struct{}
}

func (r *hangingProbeRunner) run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	r.calls.Add(1)
	if r.hang.Load() {
		<-ctx.Done()
		err := ctx.Err()
		if r.returned != nil {
			select {
			case r.returned <- struct{}{}:
			default:
			}
		}
		return nil, err
	}
	return []byte(harnessProbeJSON), nil
}

// TestWatchFilesListingProbeBudgetBoundsHangingFiles pins the overall listing
// probe budget: hanging ffprobe calls are cut off within the bounded window,
// unfinished rows get the existing probe-error projection, and the deadline
// error is transient so the next listing retries the probes.
func TestWatchFilesListingProbeBudgetBoundsHangingFiles(t *testing.T) {
	const (
		rows   = 3
		budget = 200 * time.Millisecond
	)
	runner := &hangingProbeRunner{returned: make(chan struct{}, rows)}
	runner.hang.Store(true)
	prober := probe.New(probe.Dependencies{
		FFprobePath: "ffprobe",
		LookPath:    func(string) (string, error) { return "ffprobe", nil },
		Run:         runner.run,
	})
	h := newHarnessWithDeps(t, func(d *Dependencies) { d.Prober = prober })
	h.svc.watchProbeWorkers = 1
	h.svc.watchListingProbeBudget = budget
	watchDir := t.TempDir()
	h.setWatchDir(t, watchDir)
	seedLargeWatchQueue(t, h, watchDir, rows)

	start := time.Now()
	body1 := decodeWatchFiles(t, h.request(http.MethodGet, "/api/watch/files"))
	elapsed := time.Since(start)
	if elapsed > budget+time.Second {
		t.Fatalf("hanging listing took %v, want bounded near budget %v", elapsed, budget)
	}
	if len(body1.Items) != rows {
		t.Fatalf("first listing items = %d, want %d", len(body1.Items), rows)
	}
	for _, item := range body1.Items {
		if item.Candidate == nil {
			t.Fatalf("%s: candidate = nil, want the probe-error projection", item.Path)
		}
		if item.Candidate.State != string(source.StateSourceUnreadable) {
			t.Errorf("%s: state = %q, want %q", item.Path, item.Candidate.State, source.StateSourceUnreadable)
		}
		if item.Candidate.StateReason != "ffprobe could not read this source file." {
			t.Errorf("%s: state_reason = %q, want the probe-error sentence", item.Path, item.Candidate.StateReason)
		}
		if len(item.Candidate.Tracks) != 0 {
			t.Errorf("%s: tracks = %+v, want none", item.Path, item.Candidate.Tracks)
		}
	}
	firstCalls := runner.calls.Load()
	if firstCalls == 0 {
		t.Fatal("first listing never invoked the hanging probe")
	}
	if firstCalls > rows {
		t.Fatalf("first listing probes = %d, want at most %d", firstCalls, rows)
	}

	// Wait for the hanging probe call to return, then make the files readable
	// again. The probe layer may still be retiring the shared call when the
	// runner returns, so retry the listing until the stale call is gone: every
	// eventual retry must invoke the probe again (a cached deadline error would
	// never become ready).
	select {
	case <-runner.returned:
	case <-time.After(time.Second):
		t.Fatal("hanging probe did not return after the listing budget expired")
	}
	runner.hang.Store(false)
	var body2 WatchFilesResponse
	deadline := time.Now().Add(2 * time.Second)
	for {
		start = time.Now()
		body2 = decodeWatchFiles(t, h.request(http.MethodGet, "/api/watch/files"))
		if secondElapsed := time.Since(start); secondElapsed > time.Second {
			t.Errorf("retry listing took %v, want a prompt retry", secondElapsed)
		}
		allReady := true
		for _, item := range body2.Items {
			if item.Candidate == nil || item.Candidate.State != string(source.StateReady) {
				allReady = false
				break
			}
		}
		if allReady {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("retry listing never became ready (calls=%d): %+v",
				runner.calls.Load()-firstCalls, body2.Items)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if got := runner.calls.Load() - firstCalls; got != rows {
		t.Errorf("retry listing probes = %d, want %d (deadline error must not be cached)", got, rows)
	}
}

// TestWatchFilesLargeQueueSequentialParity seeds the mixed-row shapes the
// sequential listing supported (pending matched, multi-episode, target-missing,
// assignment preview, terminal failure and probe failure) and proves the
// concurrent prefetch emits byte-for-byte the same candidates the synchronous
// projection produces.
func TestWatchFilesLargeQueueSequentialParity(t *testing.T) {
	watchDir := t.TempDir()

	readyPath := writeWatchFile(t, watchDir, "Ready.2026.PL.DUB.mkv", 1)
	multiPath := writeWatchFile(t, watchDir, "The.Show.S01E01E02.PL.DUB.mkv", 1)
	missingPath := writeWatchFile(t, watchDir, "Missing.2026.PL.DUB.mkv", 1)
	assignPath := writeWatchFile(t, watchDir, "Assigned.2026.PL.DUB.mkv", 1)
	failedPath := writeWatchFile(t, watchDir, "Failed.2026.PL.DUB.mkv", 1)
	unreadablePath := writeWatchFile(t, watchDir, "Unreadable.2026.PL.DUB.mkv", 1)

	runner := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		path := ""
		if len(args) > 0 {
			path = args[len(args)-1]
		}
		switch path {
		case assignPath:
			return []byte(undProbeJSON), nil
		case unreadablePath:
			return nil, errors.New("ffprobe: exit status 1")
		default:
			return []byte(harnessProbeJSON), nil
		}
	}
	prober := probe.New(probe.Dependencies{
		FFprobePath: "ffprobe",
		LookPath:    func(string) (string, error) { return "ffprobe", nil },
		Run:         runner,
	})
	h := newHarnessWithDeps(t, func(d *Dependencies) { d.Prober = prober })
	h.setWatchDir(t, watchDir)

	readyID := h.insertCandidate(t, readyPath, "pending_approval", 1)
	readyCache, _ := h.seedLibraryRow(t, "Ready Movie", 2026)
	h.linkCandidate(t, readyID, readyCache)

	multiID := h.insertCandidate(t, multiPath, "pending_approval", 1)
	multiCache, _ := h.seedLibraryRow(t, "The Show", 2020)
	if _, err := h.db.Exec(
		`UPDATE arr_library_cache SET media_type = 'episode', season_number = 1, episode_number = 1
		 WHERE id = ?`, multiCache); err != nil {
		t.Fatalf("make multi-episode target: %v", err)
	}
	h.linkCandidate(t, multiID, multiCache)
	if _, err := h.db.Exec(
		`UPDATE import_queue SET parsed_raw_json = ? WHERE id = ?`,
		`{"identity":{"outcome":"exact","title":"The Show","year":2020,"media_type":"episode",`+
			`"season_numbers":[1],"episode_numbers":[1,2],"multi_episode":true}}`, multiID); err != nil {
		t.Fatalf("seed multi-episode identity: %v", err)
	}

	missingID := h.insertCandidate(t, missingPath, "pending_approval", 1)
	missingCache, _ := h.seedLibraryRow(t, "Missing Movie", 2026)
	if _, err := h.db.Exec(
		`UPDATE arr_library_cache SET target_file_path = '' WHERE id = ?`, missingCache); err != nil {
		t.Fatalf("clear target path: %v", err)
	}
	h.linkCandidate(t, missingID, missingCache)

	assignID := h.insertCandidate(t, assignPath, "pending_approval", 1)
	assignCache, _ := h.seedLibraryRow(t, "Assigned Movie", 2026)
	h.linkCandidate(t, assignID, assignCache)

	failedID := h.insertCandidate(t, failedPath, "failed", 1)
	failedCache, _ := h.seedLibraryRow(t, "Failed Movie", 2026)
	h.linkCandidate(t, failedID, failedCache)
	if _, err := h.db.Exec(
		`UPDATE import_queue SET error_message = 'ffmpeg exited 1' WHERE id = ?`, failedID); err != nil {
		t.Fatalf("set failed error: %v", err)
	}

	unreadableID := h.insertCandidate(t, unreadablePath, "pending_approval", 1)
	unreadableCache, _ := h.seedLibraryRow(t, "Unreadable Movie", 2026)
	h.linkCandidate(t, unreadableID, unreadableCache)

	assignValue := fmt.Sprintf("%d:1:pl", assignID)
	body := decodeWatchFiles(t, h.request(http.MethodGet, "/api/watch/files?assign="+assignValue))
	if len(body.Items) != 6 {
		t.Fatalf("items = %d, want 6", len(body.Items))
	}
	byPath := make(map[string]*WatchFileCandidate, len(body.Items))
	for i := range body.Items {
		item := &body.Items[i]
		if item.Candidate == nil {
			t.Fatalf("%s: candidate = nil", item.Path)
		}
		byPath[item.Path] = item.Candidate
	}
	wantStates := map[string]struct {
		state  source.State
		tracks int
	}{
		readyPath:      {source.StateReady, 2},
		multiPath:      {source.StateMultiEpisodeParked, 0},
		missingPath:    {source.StateTargetMissing, 0},
		assignPath:     {source.StateReady, 2},
		failedPath:     {source.StateFailed, 0},
		unreadablePath: {source.StateSourceUnreadable, 0},
	}
	for path, want := range wantStates {
		candidate := byPath[path]
		if candidate == nil {
			t.Fatalf("%s: missing from listing", path)
		}
		if candidate.State != string(want.state) {
			t.Errorf("%s: state = %q, want %q (%s)", path, candidate.State, want.state, candidate.StateReason)
		}
		if len(candidate.Tracks) != want.tracks {
			t.Errorf("%s: tracks = %d, want %d", path, len(candidate.Tracks), want.tracks)
		}
	}
	if byPath[assignPath].Tracks[0].Language != "pl" || !byPath[assignPath].Tracks[0].Wanted ||
		!byPath[assignPath].Tracks[0].Mux {
		t.Errorf("assigned track = %+v, want pl wanted and muxed", byPath[assignPath].Tracks[0])
	}
	if byPath[failedPath].StateReason != "ffmpeg exited 1" {
		t.Errorf("failed reason = %q, want the recorded error", byPath[failedPath].StateReason)
	}

	// Recompute each candidate through the synchronous projection path and
	// compare the JSON the response carries.
	ctx := context.Background()
	st := &store.Store{DB: h.db}
	rows, err := st.ListImportCandidates(ctx)
	if err != nil {
		t.Fatalf("ListImportCandidates: %v", err)
	}
	rowByPath := make(map[string]store.ImportCandidateSummary, len(rows))
	for _, row := range rows {
		rowByPath[row.SourceFilePath] = row
	}
	vault, err := st.VaultTracksForLibraryIDs(ctx, vaultCacheIDs(rows, time.Now()))
	if err != nil {
		t.Fatalf("VaultTracksForLibraryIDs: %v", err)
	}
	reuseMissing := h.svc.missingReuseVaultFiles(ctx, vault)
	seriesMeta, err := st.SeriesMetaByIDs(ctx, overrideSeriesIDs(rows))
	if err != nil {
		t.Fatalf("SeriesMetaByIDs: %v", err)
	}
	policy := h.svc.languagesPolicy(ctx)
	avail := h.svc.arrAvailability(ctx)
	assignments := watchAssignments([]string{assignValue})
	for _, item := range body.Items {
		row, ok := rowByPath[item.Path]
		if !ok {
			t.Fatalf("%s: no queue row found for parity projection", item.Path)
		}
		expected := h.svc.watchFileCandidate(ctx, row, policy, vault[row.MatchedLibraryCacheID],
			reuseMissing, assignments[row.ID], avail, seriesMeta)
		gotJSON, err := json.Marshal(item.Candidate)
		if err != nil {
			t.Fatalf("%s: marshal listed candidate: %v", item.Path, err)
		}
		wantJSON, err := json.Marshal(expected)
		if err != nil {
			t.Fatalf("%s: marshal sequential candidate: %v", item.Path, err)
		}
		if string(gotJSON) != string(wantJSON) {
			t.Errorf("%s: concurrent candidate differs from sequential projection\n got: %s\nwant: %s",
				item.Path, gotJSON, wantJSON)
		}
	}
}
