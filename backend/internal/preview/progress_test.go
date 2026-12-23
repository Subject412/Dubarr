package preview

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/probe"
	"github.com/Subject412/dubarr/backend/internal/progress"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// steppingClock advances by more than the registry's 1 s throttle on every
// `progress.Default()` caps staleness at 5 min; unit tests inject a short stale window.
type steppingClock struct {
	mu   sync.Mutex
	t    time.Time
	step time.Duration
}

func (c *steppingClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(c.step)
	return c.t
}

func newPreviewRegistry() *progress.Registry {
	clk := &steppingClock{
		t:    time.Date(2026, 12, 23, 17, 0, 0, 0, time.UTC),
		step: 2 * time.Second,
	}
	return progress.New(progress.WithClock(clk.Now), progress.WithStaleAfter(time.Hour))
}

type progressSeams struct {
	stream      func(ctx context.Context, name string, args ...string) (io.ReadCloser, io.ReadCloser, error)
	runProgress func(ctx context.Context, name string, args []string, onLine func(stream, line string)) ([]byte, error)
}

// withProgress rebuilds h's Manager against an injected registry and optional
// streaming seams, reusing the fixture files, store and tool already set up.
func withProgress(t *testing.T, h *harness, seams progressSeams, reg *progress.Registry) *progress.Registry {
	t.Helper()
	raw, err := json.Marshal(settings.StoragePaths{VaultDir: h.vault})
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}
	if reg == nil {
		reg = newPreviewRegistry()
	}
	tracks := []probe.AudioTrack{
		{Index: 1, Language: "pol", LanguageISO1: "pl", LanguageISO2B: "pol"},
		{Index: 3, Language: "eng", LanguageISO1: "en", LanguageISO2B: "eng"},
	}
	m, err := New(Dependencies{
		CacheDir:   h.cache,
		Store:      h.st,
		Settings:   fakeSettings{raw: raw},
		FFmpegPath: "/fake/ffmpeg",
		Probe: func(context.Context, string) (probe.MediaInfo, error) {
			return probe.MediaInfo{
				Duration: time.Duration(h.seconds) * time.Second,
				Tracks:   tracks,
			}, nil
		},
		Run:            h.tool.run,
		Stream:         h.tool.stream,
		StreamProgress: seams.stream,
		RunProgress:    seams.runProgress,
		Progress:       reg,
	})
	if err != nil {
		t.Fatalf("preview.New: %v", err)
	}
	h.manager = m
	return reg
}

func snapshotPercent(s progress.Snapshot) (float64, bool) {
	if s.Percent == nil {
		return 0, false
	}
	return *s.Percent, true
}

// TestGenerateReportsPreviewProgressAcrossSteps drives a full generation
// through the streaming run seam and pins the phase/label sequence, the
// step done/total progression, monotonic percent within each step (a lower
// FFmpeg sample is ignored), the -progress pipe:1 argv and clearing on exit.
func TestGenerateReportsPreviewProgressAcrossSteps(t *testing.T) {
	h := newHarness(t)
	reg := newPreviewRegistry()

	type observed struct {
		label     string
		phase     string
		done      int
		total     int
		hasDone   bool
		hasTotal  bool
		beforePct float64
		hasBefore bool
		afterPct  float64
		hasAfter  bool
	}
	var seen []observed
	var argLines []string
	run := func(_ context.Context, _ string, args []string, onLine func(stream, line string)) ([]byte, error) {
		if len(args) == 0 {
			return nil, errors.New("ffmpeg called without an output path")
		}
		argLines = append(argLines, strings.Join(args, " "))
		before, ok := reg.Snapshot(progress.KindPreview, testJobID, 0)
		if !ok {
			return nil, fmt.Errorf("no live progress before step %s", args[len(args)-1])
		}
		beforePct, hasBefore := snapshotPercent(before)
		onLine("stdout", "out_time_us=180000000")
		onLine("stdout", "progress=continue")
		high, ok := reg.Snapshot(progress.KindPreview, testJobID, 0)
		if !ok {
			return nil, errors.New("no live progress after first block")
		}
		highPct, hasHigh := snapshotPercent(high)
		// A lower block must not move the bar backwards.
		onLine("stdout", "out_time_us=60000000")
		onLine("stdout", "progress=continue")
		low, ok := reg.Snapshot(progress.KindPreview, testJobID, 0)
		if !ok {
			return nil, errors.New("no live progress after second block")
		}
		lowPct, hasLow := snapshotPercent(low)
		if hasBefore && hasHigh && highPct < beforePct {
			t.Errorf("percent went backwards inside %s: %v -> %v", before.Label, beforePct, highPct)
		}
		if hasHigh && hasLow && lowPct < highPct {
			t.Errorf("lower sample moved percent backwards: %v -> %v", highPct, lowPct)
		}
		rec := observed{
			label: before.Label, phase: before.Phase,
			beforePct: beforePct, hasBefore: hasBefore,
			afterPct: highPct, hasAfter: hasHigh,
		}
		if before.Done != nil {
			rec.done, rec.hasDone = *before.Done, true
		}
		if before.Total != nil {
			rec.total, rec.hasTotal = *before.Total, true
		}
		seen = append(seen, rec)
		return nil, os.WriteFile(args[len(args)-1], []byte("dummy"), 0o600)
	}
	withProgress(t, h, progressSeams{runProgress: run}, reg)

	h.generate()

	wantLabels := []string{
		"Encoding preview video",
		"Encoding preview audio",
		"Encoding preview audio",
		"Encoding preview source 1 of 2",
		"Encoding preview source 2 of 2",
	}
	if len(seen) != len(wantLabels) {
		t.Fatalf("encode steps = %d, want %d: %+v", len(seen), len(wantLabels), seen)
	}
	lastPct := -1.0
	for i, got := range seen {
		if got.label != wantLabels[i] {
			t.Errorf("step %d label = %q, want %q", i, got.label, wantLabels[i])
		}
		if got.phase != "preview" {
			t.Errorf("step %d phase = %q, want preview", i, got.phase)
		}
		if !got.hasDone || !got.hasTotal || got.total != 6 {
			t.Errorf("step %d done/total = %v/%v (has %v/%v), want done with total 6", i, got.done, got.total, got.hasDone, got.hasTotal)
		}
		if i == 0 {
			if got.done != 1 {
				t.Errorf("first render step done = %d, want 1 after the activity scan", got.done)
			}
		} else if got.done != seen[i-1].done+1 {
			t.Errorf("step %d done = %d, want %d", i, got.done, seen[i-1].done+1)
		}
		if !got.hasBefore || !got.hasAfter {
			t.Errorf("step %d missing percent before/after: %+v", i, got)
		}
		if i > 0 && got.beforePct < seen[i-1].afterPct {
			t.Errorf("step %d starting percent regressed from prior step: %v < %v", i, got.beforePct, seen[i-1].afterPct)
		}
		if got.afterPct < lastPct {
			t.Errorf("step %d percent regressed across steps: %v < %v", i, got.afterPct, lastPct)
		}
		if got.afterPct > 99 {
			t.Errorf("step %d percent = %v, want capped at 99", i, got.afterPct)
		}
		lastPct = got.afterPct
	}
	for _, line := range argLines {
		for _, want := range []string{"-progress pipe:1", "-stats_period 1", "-nostats", "-loglevel error"} {
			if !strings.Contains(line, want) {
				t.Errorf("render argv missing %q:\n%s", want, line)
			}
		}
	}
	if _, ok := reg.Snapshot(progress.KindPreview, testJobID, 0); ok {
		t.Error("progress survived a successful generation")
	}
}

// TestScanActivityRequestsProgressOnPipe3 proves the activity scan sends
// -progress to fd 3 and keeps its PCM reader separate, folding the scan's
// percent into the phase bar.
func TestScanActivityRequestsProgressOnPipe3(t *testing.T) {
	h := newHarness(t)
	reg := newPreviewRegistry()
	var gotArgs []string
	sp := func(_ context.Context, _ string, args ...string) (io.ReadCloser, io.ReadCloser, error) {
		gotArgs = append([]string(nil), args...)
		pcm := pcmStream(1, ActivitySampleRate, func(int) float64 { return 0.5 })
		prog := "out_time_us=4000000\nprogress=continue\n"
		return io.NopCloser(bytes.NewReader(pcm)),
			io.NopCloser(strings.NewReader(prog)), nil
	}
	withProgress(t, h, progressSeams{stream: sp}, reg)

	handle := reg.Begin(progress.KindPreview, testJobID, 0)
	defer reg.Clear(progress.KindPreview, testJobID, 0)
	handle.Phase("preview", "Preparing sample")
	steps := newPreviewProgress(handle, 1)
	steps.begin("Preparing sample")

	rms, err := h.manager.scanActivity(context.Background(), "film.mkv", probe.AudioTrack{Index: 1}, 10*time.Second, steps)
	if err != nil {
		t.Fatalf("scanActivity: %v", err)
	}
	if len(rms) != 1 || math.Abs(rms[0]-0.5) > 0.01 {
		t.Errorf("rms = %v, want one second near 0.5 from unpolluted PCM", rms)
	}
	joined := strings.Join(gotArgs, " ")
	if !strings.Contains(joined, "-progress pipe:3") {
		t.Errorf("activity decode argv missing -progress pipe:3:\n%s", joined)
	}
	if strings.Contains(joined, "pipe:1") {
		t.Errorf("activity decode used stdout for progress:\n%s", joined)
	}
	snap, ok := reg.Snapshot(progress.KindPreview, testJobID, 0)
	if !ok {
		t.Fatal("no progress snapshot after scan")
	}
	if snap.Phase != "preview" || snap.Label != "Preparing sample" {
		t.Errorf("snapshot phase/label = %q/%q, want preview/Preparing sample", snap.Phase, snap.Label)
	}
	pct, has := snapshotPercent(snap)
	if !has || math.Abs(pct-40) > 0.01 {
		t.Errorf("scan percent = %v (has %v), want 40", pct, has)
	}
}

// TestExecStreamProgressSeparatesFD3FromStdout exercises the production
// ExtraFiles wiring with a real child: progress lines arrive on fd 3 and PCM
// on stdout without mixing.
func TestExecStreamProgressSeparatesFD3FromStdout(t *testing.T) {
	h := newHarness(t)
	reg := newPreviewRegistry()
	withProgress(t, h, progressSeams{}, reg)

	dir := t.TempDir()
	pcmPath := filepath.Join(dir, "scan.raw")
	pcm := pcmStream(1, ActivitySampleRate, func(int) float64 { return 0.5 })
	if err := os.WriteFile(pcmPath, pcm, 0o600); err != nil {
		t.Fatalf("write pcm: %v", err)
	}
	script := filepath.Join(dir, "fake-ffmpeg.sh")
	body := fmt.Sprintf("#!/bin/sh\nprintf 'out_time_us=5000000\\nprogress=continue\\nout_time_us=8000000\\nprogress=continue\\n' >&3\ncat %q\n", pcmPath)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatalf("write script: %v", err)
	}
	h.manager.ffmpeg = script
	h.manager.streamProgress = execStreamProgress

	handle := reg.Begin(progress.KindPreview, testJobID, 0)
	defer reg.Clear(progress.KindPreview, testJobID, 0)
	handle.Phase("preview", "Preparing sample")
	steps := newPreviewProgress(handle, 2)
	steps.begin("Preparing sample")

	rms, err := h.manager.scanActivity(context.Background(), "film.mkv", probe.AudioTrack{Index: 1}, 10*time.Second, steps)
	if err != nil {
		t.Fatalf("scanActivity: %v", err)
	}
	if len(rms) != 1 || math.Abs(rms[0]-0.5) > 0.01 {
		t.Errorf("rms = %v, want one second near 0.5 from stdout PCM", rms)
	}
	snap, ok := reg.Snapshot(progress.KindPreview, testJobID, 0)
	if !ok {
		t.Fatal("no progress snapshot after real fd 3 scan")
	}
	pct, has := snapshotPercent(snap)
	// 8 s of 10 s = 80% of the scan step, and 1 of 2 total steps.
	if !has || pct < 39.9 || pct > 40.1 {
		t.Errorf("scan percent = %v (has %v), want 40", pct, has)
	}
}

// TestExecStreamProgressClosesDescriptorsOnStartFailure pins that a failed
// cmd.Start closes both the stdout pipe read end and the fd 3 pipe write end
// instead of leaking them on every attempt.
func TestExecStreamProgressClosesDescriptorsOnStartFailure(t *testing.T) {
	openFDs := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Skipf("cannot count open descriptors: %v", err)
		}
		return len(entries)
	}
	// Warm up any lazily-opened runtime descriptors before counting.
	if _, _, err := execStreamProgress(context.Background(), "/nonexistent/dubarr-missing-tool"); err == nil {
		t.Fatal("execStreamProgress started a missing tool")
	}
	before := openFDs()
	const attempts = 32
	for i := 0; i < attempts; i++ {
		if _, _, err := execStreamProgress(context.Background(), "/nonexistent/dubarr-missing-tool"); err == nil {
			t.Fatal("execStreamProgress started a missing tool")
		}
	}
	after := openFDs()
	if after > before+2 {
		t.Fatalf("execStreamProgress leaked descriptors on Start failure: before=%d after=%d over %d attempts", before, after, attempts)
	}
}

// TestReadProgressLinesDiscardsOversizedLine pins that a line longer than the
// 64 KiB cap is dropped rather than emitted truncated, and later lines survive.
func TestReadProgressLinesDiscardsOversizedLine(t *testing.T) {
	var got []string
	input := strings.Repeat("x", 64*1024+10) + "\nout_time_us=1000\nprogress=continue\n"
	readProgressLines(strings.NewReader(input), func(line string) { got = append(got, line) })
	want := []string{"out_time_us=1000", "progress=continue"}
	if len(got) != len(want) {
		t.Fatalf("lines = %d (%q...), want %d", len(got), truncateLines(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func truncateLines(lines []string) string {
	short := make([]string, len(lines))
	for i, l := range lines {
		if len(l) > 32 {
			l = l[:32] + "..."
		}
		short[i] = l
	}
	return strings.Join(short, " | ")
}

// TestGenerateClearsPreviewProgressOnFailureAndRejection pins the defer that
// clears the entry on every exit path: tool failure, review rejection, and an
// OS error creating the cache directory.
func TestGenerateClearsPreviewProgressOnFailureAndRejection(t *testing.T) {
	t.Run("tool failure", func(t *testing.T) {
		h := newHarness(t)
		reg := newPreviewRegistry()
		run := func(context.Context, string, []string, func(string, string)) ([]byte, error) {
			return []byte("ffmpeg: boom"), errors.New("exit status 1")
		}
		withProgress(t, h, progressSeams{runProgress: run}, reg)
		err := h.manager.Generate(context.Background(), testJobID)
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("Generate error = %v, want ffmpeg failure", err)
		}
		if _, ok := reg.Snapshot(progress.KindPreview, testJobID, 0); ok {
			t.Error("progress survived a failed generation")
		}
	})

	t.Run("not reviewable", func(t *testing.T) {
		h := newHarness(t)
		reg := newPreviewRegistry()
		withProgress(t, h, progressSeams{}, reg)
		h.st.job.Status = store.SyncJobQueued
		err := h.manager.Generate(context.Background(), testJobID)
		if !errors.Is(err, ErrNotReviewable) {
			t.Fatalf("Generate error = %v, want ErrNotReviewable", err)
		}
		if _, ok := reg.Snapshot(progress.KindPreview, testJobID, 0); ok {
			t.Error("progress survived a review rejection")
		}
	})

	t.Run("cache directory error", func(t *testing.T) {
		h := newHarness(t)
		reg := newPreviewRegistry()
		withProgress(t, h, progressSeams{}, reg)
		blocker := filepath.Join(t.TempDir(), "not-a-directory")
		if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		h.manager.cacheDir = blocker
		if err := h.manager.Generate(context.Background(), testJobID); err == nil {
			t.Fatal("Generate succeeded with a file as cache dir")
		}
		if _, ok := reg.Snapshot(progress.KindPreview, testJobID, 0); ok {
			t.Error("progress survived a cache directory error")
		}
	})

	t.Run("left review during generation", func(t *testing.T) {
		h := newHarness(t)
		reg := newPreviewRegistry()
		run := func(_ context.Context, _ string, args []string, _ func(stream, line string)) ([]byte, error) {
			h.st.job.Status = store.SyncJobQueued
			if len(args) == 0 {
				return nil, errors.New("ffmpeg called without an output path")
			}
			return nil, os.WriteFile(args[len(args)-1], []byte("dummy"), 0o600)
		}
		withProgress(t, h, progressSeams{runProgress: run}, reg)
		err := h.manager.Generate(context.Background(), testJobID)
		if !errors.Is(err, ErrNotReviewable) || !strings.Contains(err.Error(), "left review") {
			t.Fatalf("Generate error = %v, want ErrNotReviewable left review", err)
		}
		if _, ok := reg.Snapshot(progress.KindPreview, testJobID, 0); ok {
			t.Error("progress survived a generation whose job left review")
		}
	})
}

// TestGenerateErrorDetailStripsProgressLines pins that a failed encode's
// error detail and recorded error.txt drop FFmpeg -progress blocks instead of
// mixing them into the operator's failure sentence.
func TestGenerateErrorDetailStripsProgressLines(t *testing.T) {
	h := newHarness(t)
	reg := newPreviewRegistry()
	combined := "frame=12\rfps=0.00\rstream_0_0_q=0.0\r" +
		"out_time_us=1000000\rout_time_ms=1000000\rout_time=00:00:01.000000\r" +
		"total_size=N/A\rspeed=1.0x\rprogress=continue\r" +
		"ffmpeg: real encode failure\n"
	run := func(context.Context, string, []string, func(string, string)) ([]byte, error) {
		return []byte(combined), errors.New("exit status 1")
	}
	withProgress(t, h, progressSeams{runProgress: run}, reg)

	err := h.manager.Generate(context.Background(), testJobID)
	if err == nil {
		t.Fatal("Generate succeeded on a failing encode")
	}
	msg := err.Error()
	if !strings.Contains(msg, "ffmpeg: real encode failure") {
		t.Errorf("error detail = %q, want the encoder failure", msg)
	}
	for _, leaked := range []string{"frame=12", "out_time_us", "out_time=", "speed=1.0x", "progress=continue"} {
		if strings.Contains(msg, leaked) {
			t.Errorf("error detail leaked progress line %q: %q", leaked, msg)
		}
	}
	raw, readErr := os.ReadFile(h.manager.errorPath(testJobID, 0))
	if readErr != nil {
		t.Fatalf("read error.txt: %v", readErr)
	}
	recorded := string(raw)
	if !strings.Contains(recorded, "ffmpeg: real encode failure") {
		t.Errorf("error.txt = %q, want the encoder failure", recorded)
	}
	for _, leaked := range []string{"frame=12", "out_time_us", "progress=continue"} {
		if strings.Contains(recorded, leaked) {
			t.Errorf("error.txt leaked progress line %q: %q", leaked, recorded)
		}
	}
}

// TestConcurrentGenerateDoesNotClobberActiveProgress pins that a second
// Generate for the same scene waits behind genMu before beginning progress, so
// the running encode keeps its live phase/label/percent.
func TestConcurrentGenerateDoesNotClobberActiveProgress(t *testing.T) {
	h := newHarness(t)
	reg := newPreviewRegistry()
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	run := func(_ context.Context, _ string, args []string, _ func(stream, line string)) ([]byte, error) {
		once.Do(func() {
			close(entered)
			<-release
		})
		if len(args) == 0 {
			return nil, errors.New("ffmpeg called without an output path")
		}
		return nil, os.WriteFile(args[len(args)-1], []byte("dummy"), 0o600)
	}
	withProgress(t, h, progressSeams{runProgress: run}, reg)

	firstDone := make(chan error, 1)
	go func() { firstDone <- h.manager.Generate(context.Background(), testJobID) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("first generation did not reach the encode step")
	}

	secondStarted := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		close(secondStarted)
		secondDone <- h.manager.Generate(context.Background(), testJobID)
	}()
	<-secondStarted

	deadline := time.Now().Add(100 * time.Millisecond)
	for {
		snap, ok := reg.Snapshot(progress.KindPreview, testJobID, 0)
		if !ok || snap.Phase != "preview" || snap.Label != "Encoding preview video" {
			close(release)
			t.Fatalf("active progress clobbered by concurrent Generate: ok=%v snapshot=%+v", ok, snap)
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	close(release)

	if err := <-firstDone; err != nil {
		t.Fatalf("first Generate: %v", err)
	}
	if err := <-secondDone; err != nil {
		t.Fatalf("second Generate: %v", err)
	}
	if _, ok := reg.Snapshot(progress.KindPreview, testJobID, 0); ok {
		t.Error("progress survived both generations")
	}
}

// TestEnsureDoesNotPublishProgressUntilGenerationStarts: a queued scene has no
// progress entry, so the bench keeps its spinner until Run begins the encode.
func TestEnsureDoesNotPublishProgressUntilGenerationStarts(t *testing.T) {
	h := newHarness(t)
	reg := newPreviewRegistry()
	withProgress(t, h, progressSeams{}, reg)
	h.manager.Ensure(context.Background(), testJobID)
	if _, ok := reg.Snapshot(progress.KindPreview, testJobID, 0); ok {
		t.Error("Ensure published progress before the generation started")
	}
}

// TestPreviewProgressIsScopedToScene: scene 0 and scene N use separate keys,
// and each generation clears only its own scene.
func TestPreviewProgressIsScopedToScene(t *testing.T) {
	h := newSceneHarness(t)
	reg := newPreviewRegistry()
	type keyState struct{ scene0, scene1 bool }
	var calls []keyState
	run := func(_ context.Context, _ string, args []string, _ func(stream, line string)) ([]byte, error) {
		_, ok0 := reg.Snapshot(progress.KindPreview, testJobID, 0)
		_, ok1 := reg.Snapshot(progress.KindPreview, testJobID, 1)
		calls = append(calls, keyState{scene0: ok0, scene1: ok1})
		if len(args) == 0 {
			return nil, errors.New("ffmpeg called without an output path")
		}
		return nil, os.WriteFile(args[len(args)-1], []byte("dummy"), 0o600)
	}
	withProgress(t, h, progressSeams{runProgress: run}, reg)

	h.generate()
	if len(calls) == 0 {
		t.Fatal("scene 0 generation ran no encode steps")
	}
	for i, got := range calls {
		if !got.scene0 || got.scene1 {
			t.Fatalf("scene 0 step %d saw keys scene0=%v scene1=%v, want only scene 0", i, got.scene0, got.scene1)
		}
	}
	if _, ok := reg.Snapshot(progress.KindPreview, testJobID, 0); ok {
		t.Error("scene 0 progress survived its generation")
	}

	calls = nil
	h.generateScene(1)
	if len(calls) == 0 {
		t.Fatal("scene 1 generation ran no encode steps")
	}
	for i, got := range calls {
		if got.scene0 || !got.scene1 {
			t.Fatalf("scene 1 step %d saw keys scene0=%v scene1=%v, want only scene 1", i, got.scene0, got.scene1)
		}
	}
	for _, scene := range []int{0, 1} {
		if _, ok := reg.Snapshot(progress.KindPreview, testJobID, scene); ok {
			t.Errorf("scene %d progress survived its generation", scene)
		}
	}
}
