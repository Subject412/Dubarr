package syncworker

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/analyze"
	"github.com/Subject412/dubarr/backend/internal/arrrescan"
	"github.com/Subject412/dubarr/backend/internal/mux"
	"github.com/Subject412/dubarr/backend/internal/progress"
	"github.com/Subject412/dubarr/backend/internal/store"
	"github.com/Subject412/dubarr/backend/internal/transcode"
)

// progressTranscoder wraps the worker test fake so a test can observe the
// progress label at the moment each seam is called and invoke the callback the
// worker handed it.
type progressTranscoder struct {
	fakeTranscoder
	onTranscode func(transcode.Request)
	onTrim      func(transcode.TrimRequest)
}

func (f *progressTranscoder) Transcode(ctx context.Context, req transcode.Request) (transcode.Result, error) {
	if f.onTranscode != nil {
		f.onTranscode(req)
	}
	return f.fakeTranscoder.Transcode(ctx, req)
}

func (f *progressTranscoder) TrimCopy(ctx context.Context, req transcode.TrimRequest) (transcode.TrimResult, error) {
	if f.onTrim != nil {
		f.onTrim(req)
	}
	return f.fakeTranscoder.TrimCopy(ctx, req)
}

// progressRescanner observes the progress state after the mux published, while
// the job is still in its Publishing phase.
type progressRescanner struct {
	fakeRescanner
	onRescan func()
}

func (r *progressRescanner) RescanAfterMux(ctx context.Context, row arrrescan.LibraryCacheRow) error {
	if r.onRescan != nil {
		r.onRescan()
	}
	return r.fakeRescanner.RescanAfterMux(ctx, row)
}

// panicMuxer invokes the worker's progress callback and then panics, covering
// panic recovery in processOnce.
type panicMuxer struct {
	fakeMuxer
	onMux func(mux.Job)
}

func (m *panicMuxer) Mux(_ context.Context, job mux.Job) (mux.Result, error) {
	if m.onMux != nil {
		m.onMux(job)
	}
	panic("mux boom")
}

// progressExecutor simulates syncjob.Execute owning the analyzing progress
// (U4): it begins the sync key, sets an analyzing phase and leaves the entry
// for the worker's per-unit defer to clear.
type progressExecutor struct {
	report      analyze.Report
	err         error
	sawSnapshot string
}

func (e *progressExecutor) Execute(_ context.Context, id int64) (analyze.Report, string, string, error) {
	h := progress.Default().Begin(progress.KindSync, id, 0)
	h.Phase("analyzing", "Checkpoint 1 of 6")
	if snap, ok := progress.Default().Snapshot(progress.KindSync, id, 0); ok {
		e.sawSnapshot = snap.Phase + "|" + snap.Label
	}
	return e.report, "windows", "", e.err
}

func requireSyncSnapshot(t *testing.T, jobID int64, want PhaseLabel) progress.Snapshot {
	t.Helper()
	snap, ok := progress.Default().Snapshot(progress.KindSync, jobID, 0)
	if !ok {
		t.Fatalf("job %d: no live sync progress snapshot", jobID)
	}
	if snap.Phase != want.phase || snap.Label != want.label {
		t.Fatalf("job %d: snapshot = {%q, %q}, want {%q, %q}", jobID, snap.Phase, snap.Label, want.phase, want.label)
	}
	return snap
}

type PhaseLabel struct {
	phase string
	label string
}

func requirePercent(t *testing.T, jobID int64, snap progress.Snapshot, want float64) {
	t.Helper()
	if snap.Percent == nil {
		t.Fatalf("job %d: percent is nil, want %v", jobID, want)
	}
	if math.Abs(*snap.Percent-want) > 1e-9 {
		t.Fatalf("job %d: percent = %v, want %v", jobID, *snap.Percent, want)
	}
}

func requireNoSyncProgress(t *testing.T, jobID int64) {
	t.Helper()
	if h := progress.Default().Find(progress.KindSync, jobID, 0); h != nil {
		t.Fatalf("job %d: progress entry was left behind", jobID)
	}
	if snap, ok := progress.Default().Snapshot(progress.KindSync, jobID, 0); ok {
		t.Fatalf("job %d: stale snapshot survived: %+v", jobID, snap)
	}
}

func clearSyncProgressOnCleanup(t *testing.T, jobID int64) {
	t.Helper()
	t.Cleanup(func() { progress.Default().Clear(progress.KindSync, jobID, 0) })
}

// TestMuxJobWiresProgressCallbacksAndClearsOnSuccess covers the encode path:
// Begin replaces an old analyzing entry, the transcode and mux callbacks both
// reach the handle, labels advance through Transcoding audio -> Muxing ->
// Publishing, and the per-unit defer clears the key on success.
func TestMuxJobWiresProgressCallbacksAndClearsOnSuccess(t *testing.T) {
	r := newRig(t)
	setAudioRules(t, r, `{"rules":[
		{"enabled":true,"when":{"source_codecs":["pcm_s16le"],"lang_iso2":"pl"},"then":{"codec":"opus","bitrate_bps":96000,"channels":2}}
	]}`)
	jobID := r.newJob(t)
	clearSyncProgressOnCleanup(t, jobID)
	parkForMux(t, r, jobID, stableReport())

	// A pre-existing analysis entry must be replaced by the mux unit's Begin.
	stale := progress.Default().Begin(progress.KindSync, jobID, 0)
	stale.Phase("analyzing", "Checkpoint 1 of 6")

	tr := &progressTranscoder{}
	tr.onTranscode = func(req transcode.Request) {
		if req.OnProgress == nil {
			t.Errorf("transcode request carried nil OnProgress")
			return
		}
		snap := requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Transcoding audio"})
		if snap.Percent != nil {
			t.Errorf("transcode phase already had percent %v", *snap.Percent)
		}
		req.OnProgress(37.5)
	}

	mx := &fakeMuxer{}
	mx.check = func(job mux.Job) {
		if job.OnProgress == nil {
			t.Errorf("mux job carried nil OnProgress")
			return
		}
		snap := requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Muxing"})
		requirePercent(t, jobID, snap, 37.5)
		job.OnProgress(62.5)
	}

	rs := &progressRescanner{}
	rs.onRescan = func() {
		snap := requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Publishing"})
		requirePercent(t, jobID, snap, 62.5)
	}

	w := newWorker(t, r, &fakeExecutor{report: stableReport()}, mx, rs)
	w.transcoder = tr
	processPass(t, w)

	if len(tr.requests) != 1 {
		t.Fatalf("transcode calls = %d, want 1", len(tr.requests))
	}
	if rec := jobRec(t, r, jobID); rec.Status != store.SyncJobCompleted {
		t.Fatalf("status = %q (%s), want completed", rec.Status, rec.ErrorMessage)
	}
	requireNoSyncProgress(t, jobID)
}

// TestMuxJobWiresTrimProgressAndClearsOnSuccess covers the no-rule trim path:
// TrimCopy gets the callback under "Trimming audio", and its percent is visible
// once the label advances to Muxing.
func TestMuxJobWiresTrimProgressAndClearsOnSuccess(t *testing.T) {
	r := newRig(t)
	jobID := r.newJob(t)
	clearSyncProgressOnCleanup(t, jobID)
	parkForMux(t, r, jobID, stableReport())

	tr := &progressTranscoder{}
	tr.onTrim = func(req transcode.TrimRequest) {
		if req.OnProgress == nil {
			t.Errorf("trim request carried nil OnProgress")
			return
		}
		snap := requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Trimming audio"})
		if snap.Percent != nil {
			t.Errorf("trim phase already had percent %v", *snap.Percent)
		}
		req.OnProgress(25)
	}

	mx := &fakeMuxer{filmMS: 600000}
	mx.check = func(job mux.Job) {
		if job.OnProgress == nil {
			t.Errorf("mux job carried nil OnProgress")
			return
		}
		snap := requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Muxing"})
		requirePercent(t, jobID, snap, 25)
		job.OnProgress(70)
	}

	rs := &progressRescanner{}
	rs.onRescan = func() {
		snap := requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Publishing"})
		requirePercent(t, jobID, snap, 70)
	}

	w := newWorker(t, r, &fakeExecutor{report: stableReport()}, mx, rs)
	w.transcoder = tr
	processPass(t, w)

	if len(tr.trimRequests) != 1 {
		t.Fatalf("TrimCopy calls = %d, want 1", len(tr.trimRequests))
	}
	if rec := jobRec(t, r, jobID); rec.Status != store.SyncJobCompleted {
		t.Fatalf("status = %q (%s), want completed", rec.Status, rec.ErrorMessage)
	}
	requireNoSyncProgress(t, jobID)
}

// TestMuxJobProgressClearsOnMuxFailure covers a mux error after mkvmerge was
// invoked: the callback was wired, the entry existed during Mux, and the unit
// defer clears it when the job fails.
func TestMuxJobProgressClearsOnMuxFailure(t *testing.T) {
	r := newRig(t)
	jobID := r.newJob(t)
	clearSyncProgressOnCleanup(t, jobID)
	parkForMux(t, r, jobID, stableReport())

	observed := false
	mx := &fakeMuxer{err: mux.ErrUnsupportedContainer}
	mx.check = func(job mux.Job) {
		if job.OnProgress == nil {
			t.Errorf("mux job carried nil OnProgress")
			return
		}
		requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Muxing"})
		job.OnProgress(20)
		observed = true
	}
	w := newWorker(t, r, &fakeExecutor{report: stableReport()}, mx, &fakeRescanner{})
	processPass(t, w)

	if !observed {
		t.Fatal("Mux was not called with the progress callback")
	}
	if rec := jobRec(t, r, jobID); rec.Status != store.SyncJobFailed {
		t.Fatalf("status = %q, want failed", rec.Status)
	}
	requireNoSyncProgress(t, jobID)
}

// TestMuxJobProgressClearsOnErrorBeforeMkvmerge covers a failure in staging:
// the mux unit began its entry, never reached mkvmerge, and still leaves no
// progress behind.
func TestMuxJobProgressClearsOnErrorBeforeMkvmerge(t *testing.T) {
	r := newRig(t)
	jobID := r.newJob(t)
	clearSyncProgressOnCleanup(t, jobID)
	parkForMux(t, r, jobID, stableReport())

	// Remove the vault track so stageForMux fails before any encoder or mux.
	if err := os.Remove(filepath.Join(filepath.Dir(r.target), "track.pl.mka")); err != nil {
		t.Fatalf("remove vault track: %v", err)
	}
	mx := &fakeMuxer{}
	w := newWorker(t, r, &fakeExecutor{report: stableReport()}, mx, &fakeRescanner{})
	processPass(t, w)

	if len(mx.jobs) != 0 {
		t.Fatalf("Mux calls = %d, want 0 when staging fails", len(mx.jobs))
	}
	if rec := jobRec(t, r, jobID); rec.Status != store.SyncJobFailed {
		t.Fatalf("status = %q, want failed", rec.Status)
	}
	requireNoSyncProgress(t, jobID)
}

// TestMuxJobProgressClearsOnRequeue covers ADR-0018's target-changed path: the
// row goes back to queued and no progress entry survives the requeue.
func TestMuxJobProgressClearsOnRequeue(t *testing.T) {
	r := newRig(t)
	jobID := r.newJob(t)
	clearSyncProgressOnCleanup(t, jobID)
	parkForMux(t, r, jobID, stableReport())

	mx := &fakeMuxer{err: fmt.Errorf("%w: %s", mux.ErrTargetChanged, r.target)}
	mx.check = func(job mux.Job) {
		if job.OnProgress == nil {
			t.Errorf("mux job carried nil OnProgress")
			return
		}
		requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Muxing"})
		job.OnProgress(55)
	}
	w := newWorker(t, r, &fakeExecutor{report: stableReport()}, mx, &fakeRescanner{})
	processPass(t, w)

	if rec := jobRec(t, r, jobID); rec.Status != store.SyncJobQueued {
		t.Fatalf("status = %q, want queued", rec.Status)
	}
	requireNoSyncProgress(t, jobID)
}

// TestMuxJobProgressClearsOnPanic covers processOnce's recovered panic: a
// panic out of the mux seam still clears the progress entry.
func TestMuxJobProgressClearsOnPanic(t *testing.T) {
	r := newRig(t)
	jobID := r.newJob(t)
	clearSyncProgressOnCleanup(t, jobID)
	parkForMux(t, r, jobID, stableReport())

	mx := &panicMuxer{}
	mx.onMux = func(job mux.Job) {
		if job.OnProgress == nil {
			t.Errorf("mux job carried nil OnProgress")
			return
		}
		requireSyncSnapshot(t, jobID, PhaseLabel{"muxing", "Muxing"})
		job.OnProgress(10)
		panic("mux boom")
	}
	w := newWorker(t, r, &fakeExecutor{report: stableReport()}, mx, &fakeRescanner{})
	processPass(t, w)

	if rec := jobRec(t, r, jobID); rec.Status != store.SyncJobFailed {
		t.Fatalf("status = %q, want failed after panic", rec.Status)
	}
	requireNoSyncProgress(t, jobID)
}

// TestAnalysisUnitEndClearsProgress proves the per-unit defer also clears an
// analyzing entry the syncworker itself never owns: Execute writes it, the
// worker leaves it untouched during analysis, and the unit defers its removal.
func TestAnalysisUnitEndClearsProgress(t *testing.T) {
	r := newRig(t)
	jobID := r.newJob(t)
	clearSyncProgressOnCleanup(t, jobID)

	ex := &progressExecutor{report: analyze.Report{
		Verdict:        analyze.VerdictDrifting,
		Classification: analyze.ClassificationDrifting,
		SyncMethod:     "same_lang_reference",
		OffsetsMS:      []float64{1000},
	}}
	mx := &fakeMuxer{}
	w := newWorker(t, r, ex, mx, &fakeRescanner{})
	processPass(t, w)

	if ex.sawSnapshot != "analyzing|Checkpoint 1 of 6" {
		t.Fatalf("during Execute progress = %q, want the executor's analyzing entry untouched", ex.sawSnapshot)
	}
	if len(mx.jobs) != 0 {
		t.Fatalf("Mux calls = %d, want 0: a reviewable report parks instead of muxing", len(mx.jobs))
	}
	if rec := jobRec(t, r, jobID); rec.Status != store.SyncJobNeedsReview {
		t.Fatalf("status = %q, want needs_review", rec.Status)
	}
	requireNoSyncProgress(t, jobID)
}

// Ensure the executor's error path also clears: kept explicit so a failed
// Execute cannot leave its analyzing entry behind either.
func TestAnalysisUnitErrorClearsProgress(t *testing.T) {
	r := newRig(t)
	jobID := r.newJob(t)
	clearSyncProgressOnCleanup(t, jobID)

	ex := &progressExecutor{
		report: stableReport(),
		err:    errors.New("analysis failed"),
	}
	mx := &fakeMuxer{}
	w := newWorker(t, r, ex, mx, &fakeRescanner{})
	processPass(t, w)

	if rec := jobRec(t, r, jobID); rec.Status != store.SyncJobFailed {
		t.Fatalf("status = %q, want failed", rec.Status)
	}
	requireNoSyncProgress(t, jobID)
}
