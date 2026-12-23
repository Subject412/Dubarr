package analyze

import (
	"context"
	stdsync "sync"
	"sync/atomic"
	"testing"

	syncpkg "github.com/Subject412/dubarr/backend/internal/sync"
)

type checkpointProgress struct {
	done  int
	total int
}

// progressRecorder captures OnCheckpoint calls. The atomic guard detects a
// callback invoked concurrently by parallel checkpoint workers, which the
// contract forbids (calls must be serialised and monotonic).
type progressRecorder struct {
	mu         stdsync.Mutex
	calls      []checkpointProgress
	inCallback atomic.Int32
	concurrent bool
}

func (r *progressRecorder) callback(done, total int) {
	if r.inCallback.Add(1) > 1 {
		r.mu.Lock()
		r.concurrent = true
		r.mu.Unlock()
	}
	r.mu.Lock()
	r.calls = append(r.calls, checkpointProgress{done: done, total: total})
	r.mu.Unlock()
	r.inCallback.Add(-1)
}

func (r *progressRecorder) snapshot() ([]checkpointProgress, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	calls := append([]checkpointProgress(nil), r.calls...)
	return calls, r.concurrent
}

// progressEchoEngine answers every checkpoint with a stable offset so the
// plan, not the answers, determines how many callbacks fire.
type progressEchoEngine struct{}

func (e *progressEchoEngine) Run(_ context.Context, job syncpkg.Job) (syncpkg.Result, error) {
	return echoResult(job, 1200, 0.9), nil
}

func TestAnalyzeOnCheckpointDefaultPlan(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ParallelCheckpoints = 1
	rec := &progressRecorder{}
	cfg.OnCheckpoint = rec.callback

	if _, err := Analyze(context.Background(), &progressEchoEngine{}, cfg, request(t.TempDir())); err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	calls, concurrent := rec.snapshot()
	if concurrent {
		t.Fatal("OnCheckpoint was invoked concurrently")
	}
	if len(calls) != len(DefaultCheckpointPositionsPct) {
		t.Fatalf("callback calls = %d, want %d", len(calls), len(DefaultCheckpointPositionsPct))
	}
	for i, call := range calls {
		if call.done != i+1 || call.total != len(DefaultCheckpointPositionsPct) {
			t.Fatalf("callback %d = done %d total %d, want %d/%d",
				i, call.done, call.total, i+1, len(DefaultCheckpointPositionsPct))
		}
	}
}

func TestAnalyzeOnCheckpointDensePlanTotal(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ParallelCheckpoints = 1
	cfg.Piecewise.Enabled = true
	cfg.Piecewise.StepSec = 45
	cfg.Piecewise.WindowSec = 45
	timing := Timing{
		Target: SourceTiming{DurationSec: 600, OriginKnown: true},
		Source: SourceTiming{DurationSec: 600, OriginKnown: true},
	}
	plan, err := PlanWindowsEvery(timing, cfg.Piecewise.StepSec, cfg.Piecewise.WindowSec)
	if err != nil {
		t.Fatalf("PlanWindowsEvery: %v", err)
	}
	if len(plan) <= len(DefaultCheckpointPositionsPct) {
		t.Fatalf("dense plan = %d checkpoints, want more than %d", len(plan), len(DefaultCheckpointPositionsPct))
	}
	rec := &progressRecorder{}
	cfg.OnCheckpoint = rec.callback

	if _, err := Analyze(context.Background(), &progressEchoEngine{}, cfg, request(t.TempDir())); err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	calls, concurrent := rec.snapshot()
	if concurrent {
		t.Fatal("OnCheckpoint was invoked concurrently")
	}
	if len(calls) != len(plan) {
		t.Fatalf("callback calls = %d, want dense plan's %d", len(calls), len(plan))
	}
	for i, call := range calls {
		if call.done != i+1 || call.total != len(plan) {
			t.Fatalf("callback %d = done %d total %d, want %d/%d",
				i, call.done, call.total, i+1, len(plan))
		}
	}
}

func TestAnalyzeOnCheckpointShortFallbackReportsSixPointPlan(t *testing.T) {
	cfg := DefaultConfig()
	cfg.ParallelCheckpoints = 1
	cfg.Piecewise.Enabled = true
	cfg.Piecewise.StepSec = 45
	cfg.Piecewise.WindowSec = 45
	rec := &progressRecorder{}
	cfg.OnCheckpoint = rec.callback

	req := request(t.TempDir())
	req.DurationSec = 30
	report, err := Analyze(context.Background(), &progressEchoEngine{}, cfg, req)
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if report.PiecewiseFallback != PiecewiseFallbackDensePlanShort {
		t.Fatalf("piecewise_fallback = %q, want %q", report.PiecewiseFallback, PiecewiseFallbackDensePlanShort)
	}
	calls, concurrent := rec.snapshot()
	if concurrent {
		t.Fatal("OnCheckpoint was invoked concurrently")
	}
	want := len(DefaultCheckpointPositionsPct)
	if len(calls) != want {
		t.Fatalf("callback calls = %d, want the six-point fallback plan's %d", len(calls), want)
	}
	for i, call := range calls {
		if call.done != i+1 || call.total != want {
			t.Fatalf("callback %d = done %d total %d, want %d/%d", i, call.done, call.total, i+1, want)
		}
	}
}

func TestAnalyzeOnCheckpointParallelOutOfOrderIsMonotonic(t *testing.T) {
	cfg := parallelConfig(t, 4)
	offsets := []float64{1200, 1203, 1201, 1204, 1202, 1205}
	eng := &reverseOrderEngine{starts: checkpointStarts(cfg), offsets: offsets}
	rec := &progressRecorder{}
	cfg.OnCheckpoint = rec.callback

	if _, err := Analyze(context.Background(), eng, cfg, request(t.TempDir())); err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	calls, concurrent := rec.snapshot()
	if concurrent {
		t.Fatal("OnCheckpoint was invoked concurrently by parallel workers")
	}
	want := len(offsets)
	if len(calls) != want {
		t.Fatalf("callback calls = %d, want %d", len(calls), want)
	}
	for i, call := range calls {
		if call.done != i+1 || call.total != want {
			t.Fatalf("callback %d = done %d total %d, want %d/%d", i, call.done, call.total, i+1, want)
		}
	}
}
