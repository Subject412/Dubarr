package syncjob

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	stdsync "sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/analyze"
	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/progress"
	"github.com/Subject412/dubarr/backend/internal/store"
	syncpkg "github.com/Subject412/dubarr/backend/internal/sync"
)

// freshProgressRegistry returns a registry whose clock advances on every read
// and whose throttle is negligible, so tests observe every accepted sample.
func freshProgressRegistry() *progress.Registry {
	base := time.Now()
	var n atomic.Int64
	clock := func() time.Time {
		return base.Add(time.Duration(n.Add(1)) * time.Millisecond)
	}
	return progress.New(progress.WithClock(clock), progress.WithMinInterval(time.Nanosecond))
}

type observedProgress struct {
	ok   bool
	snap progress.Snapshot
}

// snapshotEngine delegates to the harness stub and records the live sync
// progress at the start of every engine call (one per checkpoint).
type snapshotEngine struct {
	inner analyze.Engine
	reg   *progress.Registry
	jobID int64
	mu    stdsync.Mutex
	seen  []observedProgress
}

func (e *snapshotEngine) Run(ctx context.Context, job syncpkg.Job) (syncpkg.Result, error) {
	snap, ok := e.reg.Snapshot(progress.KindSync, e.jobID, 0)
	e.mu.Lock()
	e.seen = append(e.seen, observedProgress{ok: ok, snap: snap})
	e.mu.Unlock()
	return e.inner.Run(ctx, job)
}

func (e *snapshotEngine) observed() []observedProgress {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]observedProgress(nil), e.seen...)
}

func TestExecuteReportsAnalyzingProgressAndClears(t *testing.T) {
	h := newHarness(t)
	reg := freshProgressRegistry()
	h.f.svc.progressReg = reg
	h.engine = h.newStub(flatScript(-340))

	jobID := h.newJob(t, analyze.AnalysisSourceWindows)
	engine := &snapshotEngine{inner: h.engine, reg: reg, jobID: jobID}
	h.f.svc.engine = engine
	if _, _, _, err := h.execute(t, jobID); err != nil {
		t.Fatalf("Execute: %v", err)
	}

	seen := engine.observed()
	if len(seen) != len(analyze.DefaultCheckpointPositionsPct) {
		t.Fatalf("engine calls = %d, want one per checkpoint (%d)", len(seen), len(analyze.DefaultCheckpointPositionsPct))
	}
	for i, obs := range seen {
		if !obs.ok {
			t.Fatalf("engine call %d saw no live sync progress", i)
		}
		if obs.snap.Phase != "analyzing" {
			t.Errorf("engine call %d phase = %q, want analyzing", i, obs.snap.Phase)
		}
		if i == 0 {
			if obs.snap.Label != "Analysing" {
				t.Errorf("engine call 0 label = %q, want Analysing", obs.snap.Label)
			}
			continue
		}
		wantLabel := fmt.Sprintf("Checkpoint %d of %d", i, len(analyze.DefaultCheckpointPositionsPct))
		if obs.snap.Label != wantLabel {
			t.Errorf("engine call %d label = %q, want %q", i, obs.snap.Label, wantLabel)
		}
		if obs.snap.Done == nil || *obs.snap.Done != i {
			t.Errorf("engine call %d done = %v, want %d", i, obs.snap.Done, i)
		}
		if obs.snap.Total == nil || *obs.snap.Total != len(analyze.DefaultCheckpointPositionsPct) {
			t.Errorf("engine call %d total = %v, want %d", i, obs.snap.Total, len(analyze.DefaultCheckpointPositionsPct))
		}
	}

	if _, ok := reg.Snapshot(progress.KindSync, jobID, 0); ok {
		t.Fatal("Execute left sync progress behind after runAnalysis returned")
	}
}

func TestCheckpointPublishesLabelAndCountsAtomically(t *testing.T) {
	const jobID int64 = 31
	now := time.Unix(0, 0).UTC()
	reg := progress.New(
		progress.WithClock(func() time.Time { return now }),
		progress.WithMinInterval(time.Second),
	)
	ap := &analysisProgress{reg: reg, jobID: jobID}
	ap.begin()

	// Move past the throttle window so the next update would normally publish
	// on its own; the label change and counts must still land together.
	now = now.Add(2 * time.Second)
	ap.checkpoint(2, 6)

	snap, ok := reg.Snapshot(progress.KindSync, jobID, 0)
	if !ok {
		t.Fatal("no snapshot after checkpoint")
	}
	if snap.Phase != "analyzing" || snap.Label != "Checkpoint 2 of 6" {
		t.Fatalf("snapshot = %q/%q, want analyzing/Checkpoint 2 of 6", snap.Phase, snap.Label)
	}
	if snap.Done == nil || *snap.Done != 2 || snap.Total == nil || *snap.Total != 6 {
		t.Fatalf("snapshot counts = done %v total %v, want 2/6", snap.Done, snap.Total)
	}
	if snap.Percent == nil || *snap.Percent <= 0 {
		t.Fatalf("snapshot percent = %v, want derived", snap.Percent)
	}
	firstPercent := *snap.Percent

	// A second checkpoint inside the 1 s throttle window must publish its new
	// label with the new counts, not the previous checkpoint's counts.
	now = now.Add(100 * time.Millisecond)
	ap.checkpoint(3, 6)
	snap, ok = reg.Snapshot(progress.KindSync, jobID, 0)
	if !ok {
		t.Fatal("no snapshot after throttled checkpoint")
	}
	if snap.Label != "Checkpoint 3 of 6" {
		t.Fatalf("label = %q, want Checkpoint 3 of 6", snap.Label)
	}
	if snap.Done == nil || *snap.Done != 3 || snap.Total == nil || *snap.Total != 6 {
		t.Fatalf("counts = done %v total %v, want 3/6", snap.Done, snap.Total)
	}
	if snap.Percent == nil || *snap.Percent <= firstPercent {
		t.Fatalf("percent = %v, want > %v", snap.Percent, firstPercent)
	}
}

func TestRunAnalysisStartsWithPreparingAnalysisLabel(t *testing.T) {
	h := newHarness(t)
	reg := freshProgressRegistry()
	h.f.svc.progressReg = reg
	h.engine.script = flatScript(-340)
	jobID := h.newJob(t, analyze.AnalysisSourceWindows)

	original := h.f.svc.probeTarget
	var (
		seen   progress.Snapshot
		seenOK bool
		probes int
	)
	h.f.svc.probeTarget = func(ctx context.Context, path string) (probe.MediaInfo, error) {
		probes++
		if probes == 1 {
			seen, seenOK = reg.Snapshot(progress.KindSync, jobID, 0)
		}
		return original(ctx, path)
	}
	if _, _, _, err := h.execute(t, jobID); err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if !seenOK {
		t.Fatal("analysis probe saw no live sync progress")
	}
	if seen.Phase != "analyzing" || seen.Label != "Preparing analysis" {
		t.Fatalf("initial progress = %q/%q, want analyzing/Preparing analysis", seen.Phase, seen.Label)
	}
}

func TestFallbackRestartsAnalysisProgress(t *testing.T) {
	h := newHarness(t)
	reg := freshProgressRegistry()
	h.f.svc.progressReg = reg

	// Two checkpoints pinned to the engine's search edge cannot be repaired one
	// at a time, so the windowed attempt finishes its six points and then falls
	// back to a whole-track plan.
	script := flatScript(-340)
	script["25"] = []answer{{offsetMS: 190000, quality: 0.9}}
	script["70"] = []answer{{offsetMS: -190000, quality: 0.9}}
	h.engine.script = script

	jobID := h.newJob(t, analyze.AnalysisSourceWindows)
	engine := &snapshotEngine{inner: h.engine, reg: reg, jobID: jobID}
	h.f.svc.engine = engine
	if _, source, fallback, err := h.execute(t, jobID); err != nil {
		t.Fatalf("Execute: %v", err)
	} else if source != analyze.AnalysisSourceFull || fallback != "2-suspect-windows" {
		t.Fatalf("analysis = %q/%q, want full/2-suspect-windows", source, fallback)
	}

	seen := engine.observed()
	perPlan := len(analyze.DefaultCheckpointPositionsPct)
	if len(seen) != 2*perPlan {
		t.Fatalf("engine calls = %d, want %d (windowed + whole-track plans)", len(seen), 2*perPlan)
	}
	// Windowed pass: checkpoint 1..5 visible at later engine starts.
	for pass := range 2 {
		base := pass * perPlan
		// The first call of each pass sees the fresh state before any
		// checkpoint has completed.
		first := seen[base]
		if !first.ok {
			t.Fatalf("pass %d first call saw no live progress", pass)
		}
		wantFirst := "Analysing"
		if pass == 1 {
			wantFirst = "Preparing analysis"
		}
		if first.snap.Phase != "analyzing" || first.snap.Label != wantFirst {
			t.Errorf("pass %d first call = %q/%q, want analyzing/%s",
				pass, first.snap.Phase, first.snap.Label, wantFirst)
		}
		if first.snap.Done != nil || first.snap.Total != nil || first.snap.Percent != nil {
			t.Errorf("pass %d first call counts = done %v total %v percent %v, want fresh/reset",
				pass, first.snap.Done, first.snap.Total, first.snap.Percent)
		}
		var lastPercent float64
		for i := 1; i < perPlan; i++ {
			obs := seen[base+i]
			if !obs.ok {
				t.Fatalf("pass %d call %d saw no live progress", pass, i)
			}
			wantLabel := fmt.Sprintf("Checkpoint %d of %d", i, perPlan)
			if obs.snap.Phase != "analyzing" || obs.snap.Label != wantLabel {
				t.Errorf("pass %d call %d = %q/%q, want analyzing/%q",
					pass, i, obs.snap.Phase, obs.snap.Label, wantLabel)
			}
			if obs.snap.Done == nil || *obs.snap.Done != i {
				t.Errorf("pass %d call %d done = %v, want %d", pass, i, obs.snap.Done, i)
			}
			if obs.snap.Total == nil || *obs.snap.Total != perPlan {
				t.Errorf("pass %d call %d total = %v, want %d", pass, i, obs.snap.Total, perPlan)
			}
			if obs.snap.Percent == nil {
				t.Errorf("pass %d call %d percent = nil, want derived", pass, i)
			} else {
				if *obs.snap.Percent <= lastPercent {
					t.Errorf("pass %d call %d percent = %v, want > %v", pass, i, *obs.snap.Percent, lastPercent)
				}
				if *obs.snap.Percent >= 100 {
					t.Errorf("pass %d call %d percent = %v, want < 100 while active", pass, i, *obs.snap.Percent)
				}
				lastPercent = *obs.snap.Percent
			}
		}
	}
	if _, ok := reg.Snapshot(progress.KindSync, jobID, 0); ok {
		t.Fatal("Execute left sync progress behind after the fallback finished")
	}
}

func TestRunAnalysisFailureClearsProgress(t *testing.T) {
	h := newHarness(t)
	reg := freshProgressRegistry()
	h.f.svc.progressReg = reg

	const jobID = 4242
	if _, err := h.f.svc.runAnalysis(context.Background(), store.SyncJobRecord{ID: jobID, TargetTrackID: 999999}); err == nil {
		t.Fatal("runAnalysis succeeded for a missing target track")
	}
	if _, ok := reg.Snapshot(progress.KindSync, jobID, 0); ok {
		t.Fatal("failed runAnalysis left sync progress behind")
	}
}

func TestJobInfoAndQueueItemAttachProgressOnlyForActiveSyncStates(t *testing.T) {
	reg := freshProgressRegistry()
	const jobID int64 = 42
	handle := reg.Begin(progress.KindSync, jobID, 0)
	handle.Phase("analyzing", "Checkpoint 2 of 6")
	handle.Count(2, 6)

	svc := &Service{progressReg: reg}
	statuses := []struct {
		status store.SyncJobStatus
		active bool
	}{
		{store.SyncJobAnalyzing, true},
		{store.SyncJobMuxing, true},
		{store.SyncJobQueued, false},
		{store.SyncJobHeld, false},
		{store.SyncJobReadyForReview, false},
		{store.SyncJobNeedsReview, false},
		{store.SyncJobCompleted, false},
		{store.SyncJobFailed, false},
		{store.SyncJobCancelled, false},
	}
	for _, tc := range statuses {
		info := svc.jobInfo(store.SyncJobRecord{ID: jobID, Status: tc.status})
		if tc.active {
			if info.Progress == nil || info.Progress.Phase != "analyzing" ||
				info.Progress.Label != "Checkpoint 2 of 6" ||
				info.Progress.Done == nil || *info.Progress.Done != 2 ||
				info.Progress.Total == nil || *info.Progress.Total != 6 {
				t.Errorf("jobInfo(%s) progress = %+v, want the fresh analyzing snapshot", tc.status, info.Progress)
			}
		} else if info.Progress != nil {
			t.Errorf("jobInfo(%s) attached progress %+v, want omitted", tc.status, info.Progress)
		}

		item := svc.muxQueueItem(store.MuxQueueJob{ID: jobID, Status: tc.status}, true)
		if tc.active {
			if item.Progress == nil || item.Progress.Phase != "analyzing" ||
				item.Progress.Label != "Checkpoint 2 of 6" {
				t.Errorf("muxQueueItem(%s) progress = %+v, want the fresh snapshot", tc.status, item.Progress)
			}
		} else if item.Progress != nil {
			t.Errorf("muxQueueItem(%s) attached progress %+v, want omitted", tc.status, item.Progress)
		}
		if tc.status == store.SyncJobNeedsReview && item.PreviewState != "none" {
			t.Errorf("needs_review preview_state = %q, want none (unchanged)", item.PreviewState)
		}
	}

	// The JSON key is omitted entirely when absent.
	raw, err := json.Marshal(svc.jobInfo(store.SyncJobRecord{ID: jobID, Status: store.SyncJobQueued}))
	if err != nil {
		t.Fatalf("marshal job info: %v", err)
	}
	if strings.Contains(string(raw), `"progress"`) {
		t.Errorf("queued job JSON carries progress: %s", raw)
	}
	rawItem, err := json.Marshal(svc.muxQueueItem(store.MuxQueueJob{ID: jobID, Status: store.SyncJobReadyForReview}, true))
	if err != nil {
		t.Fatalf("marshal queue item: %v", err)
	}
	if strings.Contains(string(rawItem), `"progress"`) {
		t.Errorf("ready queue item JSON carries progress: %s", rawItem)
	}
}

func TestJobInfoDefaultRegistryReadsProgress(t *testing.T) {
	const jobID int64 = 777
	t.Cleanup(func() { progress.Default().Clear(progress.KindSync, jobID, 0) })
	handle := progress.Default().Begin(progress.KindSync, jobID, 0)
	handle.Phase("muxing", "Muxing")
	handle.Count(1, 3)

	info := jobInfo(store.SyncJobRecord{ID: jobID, Status: store.SyncJobMuxing})
	if info.Progress == nil || info.Progress.Phase != "muxing" || info.Progress.Label != "Muxing" {
		t.Fatalf("jobInfo() progress = %+v, want the default registry's muxing snapshot", info.Progress)
	}
	progress.Default().Clear(progress.KindSync, jobID, 0)
}

func TestResponsesCarryProgressOnlyWhileAnalyzing(t *testing.T) {
	h := newHarness(t)
	reg := freshProgressRegistry()
	h.f.svc.progressReg = reg

	jobID := h.newJob(t, analyze.AnalysisSourceWindows)
	ctx := context.Background()
	if err := h.f.db.RequestSyncJobMux(ctx, jobID); err != nil {
		t.Fatalf("RequestSyncJobMux: %v", err)
	}
	if ok, err := h.f.db.ClaimSyncJob(ctx, jobID, true); err != nil || !ok {
		t.Fatalf("ClaimSyncJob = %v/%v", ok, err)
	}
	handle := reg.Begin(progress.KindSync, jobID, 0)
	handle.Phase("analyzing", "Checkpoint 3 of 6")
	handle.Count(3, 6)

	getJSON := func(t *testing.T, path string, out any) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		h.f.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("decode %s: %v (%s)", path, err, rec.Body)
		}
		return rec.Body.Bytes()
	}

	var detail JobInfo
	detailRaw := getJSON(t, fmt.Sprintf("/api/sync/jobs/%d", jobID), &detail)
	if detail.Progress == nil || detail.Progress.Phase != "analyzing" ||
		detail.Progress.Label != "Checkpoint 3 of 6" {
		t.Fatalf("detail progress = %+v, want fresh analyzing snapshot", detail.Progress)
	}
	if !strings.Contains(string(detailRaw), `"progress"`) {
		t.Fatalf("detail JSON missing progress: %s", detailRaw)
	}

	for _, path := range []string{"/api/sync/jobs", "/api/sync/jobs?active=1"} {
		var list struct {
			Items []JobInfo `json:"items"`
		}
		getJSON(t, path, &list)
		found := false
		for _, item := range list.Items {
			if item.ID != jobID {
				continue
			}
			found = true
			if item.Progress == nil || item.Progress.Label != "Checkpoint 3 of 6" {
				t.Errorf("%s item %d progress = %+v, want fresh snapshot", path, jobID, item.Progress)
			}
		}
		if !found {
			t.Errorf("%s did not include job %d", path, jobID)
		}
	}

	var queue struct {
		Items []MuxQueueItem `json:"items"`
	}
	getJSON(t, "/api/sync/queue", &queue)
	found := false
	for _, item := range queue.Items {
		if item.ID != jobID {
			continue
		}
		found = true
		if item.State != string(store.SyncJobAnalyzing) {
			t.Errorf("queue row %d state = %q, want analyzing", jobID, item.State)
		}
		if item.Progress == nil || item.Progress.Label != "Checkpoint 3 of 6" {
			t.Errorf("queue row %d progress = %+v, want fresh snapshot", jobID, item.Progress)
		}
	}
	if !found {
		t.Errorf("/api/sync/queue did not include job %d", jobID)
	}

	// Once cleared, the still-analyzing row omits progress from every surface.
	reg.Clear(progress.KindSync, jobID, 0)
	detail = JobInfo{}
	detailRaw = getJSON(t, fmt.Sprintf("/api/sync/jobs/%d", jobID), &detail)
	if detail.Progress != nil || strings.Contains(string(detailRaw), `"progress"`) {
		t.Fatalf("cleared detail still carries progress: %s", detailRaw)
	}
	queue = struct {
		Items []MuxQueueItem `json:"items"`
	}{}
	queueRaw := getJSON(t, "/api/sync/queue", &queue)
	for _, item := range queue.Items {
		if item.ID == jobID && item.Progress != nil {
			t.Fatalf("cleared queue row carries progress: %s", queueRaw)
		}
	}
}
