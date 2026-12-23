package progress

import (
	"encoding/json"
	"math"
	"sync"
	"testing"
	"time"
)

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func newTestClock() *testClock {
	return &testClock{t: time.Date(2026, 12, 23, 17, 0, 0, 0, time.UTC)}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func newTestRegistry() (*Registry, *testClock) {
	clk := newTestClock()
	return New(WithClock(clk.Now)), clk
}

func approx(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func requirePercent(t *testing.T, snap Snapshot, want float64) {
	t.Helper()
	if snap.Percent == nil {
		t.Fatalf("percent is nil, want %v", want)
	}
	if !approx(*snap.Percent, want) {
		t.Fatalf("percent = %v, want %v", *snap.Percent, want)
	}
}

func TestSnapshotJSONShape(t *testing.T) {
	percent := 42.5
	done, total := 2, 6
	bytesDone, bytesTotal := int64(1048576), int64(41943040)
	snap := Snapshot{
		Phase:      "extracting",
		Label:      "Wrapping track 2 of 3",
		Percent:    &percent,
		Done:       &done,
		Total:      &total,
		BytesDone:  &bytesDone,
		BytesTotal: &bytesTotal,
		UpdatedAt:  "2026-12-23T17:00:00Z",
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"phase", "label", "percent", "done", "total", "bytes_done", "bytes_total", "updated_at"} {
		if _, ok := got[key]; !ok {
			t.Fatalf("missing JSON key %q in %s", key, raw)
		}
	}
	if len(got) != 8 {
		t.Fatalf("unexpected JSON keys in %s", raw)
	}
	if got["phase"] != "extracting" || got["label"] != "Wrapping track 2 of 3" || got["updated_at"] != "2026-12-23T17:00:00Z" {
		t.Fatalf("unexpected JSON values: %s", raw)
	}
	if got["percent"] != 42.5 {
		t.Fatalf("percent JSON = %v", got["percent"])
	}
}

func TestSnapshotJSONOmitsMissingOptionalFields(t *testing.T) {
	raw, err := json.Marshal(Snapshot{Phase: "extracting", Label: "Extracting"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	for _, key := range []string{"percent", "done", "total", "bytes_done", "bytes_total"} {
		if _, ok := got[key]; ok {
			t.Fatalf("optional key %q should be omitted, got %s", key, raw)
		}
	}
	if got["phase"] != "extracting" || got["label"] != "Extracting" {
		t.Fatalf("unexpected JSON: %s", raw)
	}
	if got["updated_at"] != "" {
		t.Fatalf("updated_at should be present as an empty string: %s", raw)
	}
}

func TestBeginFindSnapshotClear(t *testing.T) {
	r, _ := newTestRegistry()

	if h := r.Find(KindExtract, 7, 0); h != nil {
		t.Fatal("Find on empty registry should return nil")
	}
	if _, ok := r.Snapshot(KindExtract, 7, 0); ok {
		t.Fatal("Snapshot on empty registry should be false")
	}

	h := r.Begin(KindExtract, 7, 0)
	if h == nil {
		t.Fatal("Begin returned nil handle")
	}
	if r.Find(KindExtract, 7, 0) == nil {
		t.Fatal("Find should return the begun handle")
	}
	if _, ok := r.Snapshot(KindExtract, 7, 0); ok {
		t.Fatal("a begun entry without phase/label must not be snapshot-visible")
	}
	h.Phase("extracting", "Extracting")

	snap, ok := r.Snapshot(KindExtract, 7, 0)
	if !ok {
		t.Fatal("Snapshot should find the entry")
	}
	if snap.Phase != "extracting" || snap.Label != "Extracting" {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}
	if snap.UpdatedAt != "2026-12-23T17:00:00Z" {
		t.Fatalf("UpdatedAt = %q", snap.UpdatedAt)
	}

	// Different keys are isolated.
	if _, ok := r.Snapshot(KindSync, 7, 0); ok {
		t.Fatal("different kind must not share an entry")
	}
	if _, ok := r.Snapshot(KindExtract, 8, 0); ok {
		t.Fatal("different job must not share an entry")
	}
	if _, ok := r.Snapshot(KindExtract, 7, 1); ok {
		t.Fatal("different scene must not share an entry")
	}

	r.Clear(KindExtract, 7, 0)
	if r.Find(KindExtract, 7, 0) != nil {
		t.Fatal("Find after Clear should be nil")
	}
	if _, ok := r.Snapshot(KindExtract, 7, 0); ok {
		t.Fatal("Snapshot after Clear should be false")
	}
}

func TestHandleClearAndStaleHandleCannotClearReplacement(t *testing.T) {
	r, _ := newTestRegistry()

	h1 := r.Begin(KindSync, 1, 0)
	h1.Phase("analyzing", "Analysing")
	h2 := r.Begin(KindSync, 1, 0) // replaces entry
	h2.Phase("analyzing", "Analysing")
	h1.Clear()
	if _, ok := r.Snapshot(KindSync, 1, 0); !ok {
		t.Fatal("stale handle Clear must not remove a replacement entry")
	}

	h2 = r.Find(KindSync, 1, 0)
	h2.Phase("muxing", "Muxing")
	h2.Clear()
	if _, ok := r.Snapshot(KindSync, 1, 0); ok {
		t.Fatal("handle Clear should remove its own entry")
	}
}

func TestFindReturnsUsableHandle(t *testing.T) {
	r, clk := newTestRegistry()
	r.Begin(KindPreview, 3, 2)
	clk.Advance(2 * time.Second)

	h := r.Find(KindPreview, 3, 2)
	if h == nil {
		t.Fatal("Find should return handle")
	}
	h.Phase("preview", "Preparing sample")
	snap, ok := r.Snapshot(KindPreview, 3, 2)
	if !ok || snap.Phase != "preview" {
		t.Fatalf("snapshot after Find-based update: %+v ok=%v", snap, ok)
	}
}

func TestSnapshotReturnsCopy(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("extracting", "Extracting")
	clk.Advance(time.Second)
	h.Percent(42)

	snap, ok := r.Snapshot(KindExtract, 1, 0)
	if !ok {
		t.Fatal("Snapshot failed")
	}
	*snap.Percent = 99
	snap.Phase = "changed"

	again, ok := r.Snapshot(KindExtract, 1, 0)
	if !ok {
		t.Fatal("Snapshot failed")
	}
	if again.Phase == "changed" || !approx(*again.Percent, 42) {
		t.Fatalf("snapshot mutation leaked: %+v", again)
	}
}

func TestPercentClampAndMonotonicWithinPhase(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("extracting", "Extracting")
	clk.Advance(time.Second)

	h.Percent(120)
	snap, _ := r.Snapshot(KindExtract, 1, 0)
	requirePercent(t, snap, 99)

	clk.Advance(time.Second)
	h.Percent(30) // lower sample ignored
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	requirePercent(t, snap, 99)

	// Negative percentage clamps to 0 on a fresh phase.
	h.Phase("verifying", "Verifying")
	clk.Advance(time.Second)
	h.Percent(-5)
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	requirePercent(t, snap, 0)

	clk.Advance(time.Second)
	h.Percent(70)
	clk.Advance(time.Second)
	h.Percent(70.5)
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	requirePercent(t, snap, 70.5)
}

func TestThrottleRetainsLatestAndPublishesAfterInterval(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("extracting", "Extracting")
	clk.Advance(time.Second)

	h.Percent(10)
	snap, _ := r.Snapshot(KindExtract, 1, 0)
	requirePercent(t, snap, 10)

	clk.Advance(400 * time.Millisecond)
	h.Percent(20)
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	if !approx(*snap.Percent, 10) {
		t.Fatalf("suppressed sample published too early: %v", *snap.Percent)
	}

	clk.Advance(400 * time.Millisecond)
	h.Percent(25)
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	if !approx(*snap.Percent, 10) {
		t.Fatalf("still throttled, got %v", *snap.Percent)
	}

	// Latest accumulated value, not an intermediate one.
	clk.Advance(300 * time.Millisecond)
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	requirePercent(t, snap, 25)
}

func TestThrottledFlushUsesAcceptedTimeForUpdatedAt(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("extracting", "Extracting")
	clk.Advance(time.Second) // 17:00:01
	h.Percent(10)

	clk.Advance(400 * time.Millisecond) // 17:00:01.4
	h.Percent(20)                       // accepted but throttled
	clk.Advance(700 * time.Millisecond) // 17:00:02.1, interval elapsed
	snap, ok := r.Snapshot(KindExtract, 1, 0)
	if !ok {
		t.Fatal("Snapshot failed")
	}
	requirePercent(t, snap, 20)
	if snap.UpdatedAt != "2026-12-23T17:00:01Z" {
		t.Fatalf("UpdatedAt = %q, want the accepted sample time 17:00:01Z", snap.UpdatedAt)
	}
}

func TestRepeatedLabelAndSamePhaseAreThrottled(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindSync, 2, 0)
	h.Phase("analyzing", "Analysing")

	clk.Advance(600 * time.Millisecond)
	h.Label("Analysing")              // unchanged: must not force-publish
	h.Phase("analyzing", "Analysing") // unchanged: must not force-publish

	clk.Advance(500 * time.Millisecond) // 1.1s since the last publish
	h.Percent(10)
	snap, _ := r.Snapshot(KindSync, 2, 0)
	requirePercent(t, snap, 10)
}

func TestLabelPublishesImmediatelyWithPendingValue(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindSync, 2, 0)
	h.Phase("analyzing", "Analysing")
	clk.Advance(time.Second)
	h.Percent(10)

	clk.Advance(100 * time.Millisecond)
	h.Percent(30) // throttled
	clk.Advance(100 * time.Millisecond)
	h.Label("Checkpoint 1 of 6")

	snap, _ := r.Snapshot(KindSync, 2, 0)
	if snap.Label != "Checkpoint 1 of 6" {
		t.Fatalf("label = %q", snap.Label)
	}
	requirePercent(t, snap, 30)
}

func TestPhaseChangeResetsPerPhaseState(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("extracting", "Extracting")
	clk.Advance(time.Second)
	h.Count(2, 6)
	h.Bytes(10, 100)

	clk.Advance(100 * time.Millisecond)
	h.Phase("verifying", "Verifying")

	snap, ok := r.Snapshot(KindExtract, 1, 0)
	if !ok {
		t.Fatal("snapshot missing")
	}
	if snap.Phase != "verifying" || snap.Label != "Verifying" {
		t.Fatalf("phase/label = %q/%q", snap.Phase, snap.Label)
	}
	if snap.Percent != nil || snap.Done != nil || snap.Total != nil || snap.BytesDone != nil || snap.BytesTotal != nil {
		t.Fatalf("phase change must reset values: %+v", snap)
	}

	clk.Advance(time.Second)
	h.Percent(5) // lower than previous phase, allowed after reset
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	requirePercent(t, snap, 5)

	// Same phase name updates label without resetting.
	clk.Advance(time.Second)
	h.Count(1, 2)
	clk.Advance(100 * time.Millisecond)
	h.Phase("verifying", "Verifying track 1")
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	if snap.Label != "Verifying track 1" {
		t.Fatalf("label = %q", snap.Label)
	}
	if snap.Done == nil || *snap.Done != 1 {
		t.Fatalf("same-phase Phase must not reset counts: %+v", snap)
	}
	if snap.Percent == nil || !approx(*snap.Percent, 50) {
		t.Fatalf("same-phase Phase must not reset percent: %+v", snap)
	}
}

func TestCountDerivesPercentAndMonotonic(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindSync, 4, 0)
	h.Phase("analyzing", "Analysing")
	clk.Advance(time.Second)

	h.Count(2, 6)
	snap, _ := r.Snapshot(KindSync, 4, 0)
	requirePercent(t, snap, 100.0*2/6)
	if snap.Done == nil || *snap.Done != 2 || snap.Total == nil || *snap.Total != 6 {
		t.Fatalf("done/total = %+v", snap)
	}

	clk.Advance(time.Second)
	h.Count(1, 6) // lower done ignored
	snap, _ = r.Snapshot(KindSync, 4, 0)
	if *snap.Done != 2 || !approx(*snap.Percent, 100.0*2/6) {
		t.Fatalf("lower Count must be ignored: %+v", snap)
	}

	clk.Advance(time.Second)
	h.Count(6, 6)
	snap, _ = r.Snapshot(KindSync, 4, 0)
	if *snap.Done != 6 || !approx(*snap.Percent, 99) {
		t.Fatalf("full Count should cap at 99: %+v", snap)
	}
}

func TestBytesAndAddBytesAccumulateWhileThrottled(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("writing_vault", "Writing to vault")
	clk.Advance(time.Second)

	h.SetBytesTotal(1000)
	snap, _ := r.Snapshot(KindExtract, 1, 0)
	if snap.BytesTotal == nil || *snap.BytesTotal != 1000 {
		t.Fatalf("bytes_total = %+v", snap)
	}
	if snap.BytesDone != nil {
		t.Fatalf("bytes_done should be nil before any AddBytes: %+v", snap)
	}

	h.AddBytes(200)
	h.AddBytes(300) // throttled, accumulated
	clk.Advance(500 * time.Millisecond)
	h.AddBytes(100) // still throttled
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	if snap.BytesDone != nil {
		t.Fatalf("bytes sample published too early: %+v", snap)
	}

	clk.Advance(600 * time.Millisecond)
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	if snap.BytesDone == nil || *snap.BytesDone != 600 {
		t.Fatalf("accumulated bytes_done = %+v", snap.BytesDone)
	}
	requirePercent(t, snap, 60)
}

func TestSetBytesTotalKeepsAccumulatedDone(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("writing_vault", "Writing to vault")
	clk.Advance(time.Second)

	h.AddBytes(50)
	clk.Advance(time.Second)
	h.SetBytesTotal(100)

	snap, _ := r.Snapshot(KindExtract, 1, 0)
	if snap.BytesDone == nil || *snap.BytesDone != 50 {
		t.Fatalf("bytes_done = %+v", snap.BytesDone)
	}
	if snap.BytesTotal == nil || *snap.BytesTotal != 100 {
		t.Fatalf("bytes_total = %+v", snap.BytesTotal)
	}
	requirePercent(t, snap, 50)
}

func TestBytesMonotonicWithPercentCap(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("writing_vault", "Writing to vault")
	clk.Advance(time.Second)

	h.Bytes(50, 100)
	snap, _ := r.Snapshot(KindExtract, 1, 0)
	requirePercent(t, snap, 50)

	clk.Advance(time.Second)
	h.Bytes(30, 100) // lower sample ignored
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	if *snap.BytesDone != 50 || !approx(*snap.Percent, 50) {
		t.Fatalf("lower Bytes ignored: %+v", snap)
	}

	clk.Advance(time.Second)
	h.Bytes(120, 100)
	snap, _ = r.Snapshot(KindExtract, 1, 0)
	if *snap.BytesDone != 120 {
		t.Fatalf("bytes_done = %d", *snap.BytesDone)
	}
	requirePercent(t, snap, 99)
}

func TestStaleEntriesAreHidden(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindExtract, 1, 0)
	h.Phase("extracting", "Extracting")
	clk.Advance(time.Second)
	h.Percent(10)

	// 11 s since the last mutation: past the old 10 s TTL, still fresh now.
	clk.Advance(11 * time.Second)
	if _, ok := r.Snapshot(KindExtract, 1, 0); !ok {
		t.Fatal("entry should still be fresh at 11s since last update")
	}
	if r.Find(KindExtract, 1, 0) == nil {
		t.Fatal("Find should see fresh entry at 11s since last update")
	}

	// 299 s since the last mutation: still inside the 5 min default TTL.
	clk.Advance(288 * time.Second)
	if _, ok := r.Snapshot(KindExtract, 1, 0); !ok {
		t.Fatal("entry should still be fresh just under the 5 min default TTL")
	}

	// 301 s since the last mutation: stale under the default TTL.
	clk.Advance(2 * time.Second)
	if _, ok := r.Snapshot(KindExtract, 1, 0); ok {
		t.Fatal("stale entry must not be returned by Snapshot")
	}
	if r.Find(KindExtract, 1, 0) != nil {
		t.Fatal("stale entry must not be returned by Find")
	}
}

func TestOptionsInjectIntervalAndStaleAfter(t *testing.T) {
	clk := newTestClock()
	r := New(WithClock(clk.Now), WithMinInterval(100*time.Millisecond), WithStaleAfter(500*time.Millisecond))
	h := r.Begin(KindPreview, 9, 3)
	h.Phase("preview", "Preparing")

	clk.Advance(150 * time.Millisecond)
	h.Percent(5)
	clk.Advance(50 * time.Millisecond)
	h.Percent(10) // throttled until 100ms after previous publish
	snap, ok := r.Snapshot(KindPreview, 9, 3)
	if !ok || !approx(*snap.Percent, 5) {
		t.Fatalf("custom interval not applied: %+v ok=%v", snap, ok)
	}
	clk.Advance(100 * time.Millisecond)
	snap, ok = r.Snapshot(KindPreview, 9, 3)
	if !ok || !approx(*snap.Percent, 10) {
		t.Fatalf("pending sample not flushed: %+v ok=%v", snap, ok)
	}

	clk.Advance(600 * time.Millisecond)
	if _, ok := r.Snapshot(KindPreview, 9, 3); ok {
		t.Fatal("custom staleAfter not applied")
	}
}

func TestConcurrentCountIsMonotonicAndSafe(t *testing.T) {
	r, clk := newTestRegistry()
	h := r.Begin(KindSync, 5, 0)
	h.Phase("analyzing", "Analysing")
	clk.Advance(time.Second)

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(base int) {
			defer wg.Done()
			for i := 1; i <= 100; i++ {
				h.Count(i, 100)
			}
		}(g)
	}
	wg.Wait()

	clk.Advance(2 * time.Second)
	snap, ok := r.Snapshot(KindSync, 5, 0)
	if !ok {
		t.Fatal("snapshot missing after concurrent Count")
	}
	if snap.Done == nil || *snap.Done != 100 {
		t.Fatalf("done = %v, want 100", snap.Done)
	}
	if snap.Total == nil || *snap.Total != 100 {
		t.Fatalf("total = %v, want 100", snap.Total)
	}
	requirePercent(t, snap, 99)
}

func TestDefaultSingleton(t *testing.T) {
	a := Default()
	b := Default()
	if a == nil || a != b {
		t.Fatal("Default must return one process-wide singleton")
	}
	h := a.Begin(KindPreview, 999, 0)
	h.Phase("preview", "Preparing")
	defer a.Clear(KindPreview, 999, 0)
	if _, ok := a.Snapshot(KindPreview, 999, 0); !ok {
		t.Fatal("default registry snapshot missing")
	}
}
