package extract

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/progress"
	"github.com/Subject412/dubarr/backend/internal/store"
	"github.com/Subject412/dubarr/backend/internal/transcode"
)

// stepProgressRegistry returns a registry whose clock advances one second per
// registry call, so every accepted update publishes immediately and snapshots
// are deterministic without sleeping. Staleness is far in the future.
func stepProgressRegistry() *progress.Registry {
	var mu sync.Mutex
	now := time.Date(2026, 12, 23, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(time.Second)
		return now
	}
	return progress.New(
		progress.WithClock(clock),
		progress.WithMinInterval(time.Second),
		progress.WithStaleAfter(24*time.Hour),
	)
}

type progressCapture struct {
	phase      string
	label      string
	percent    float64
	hasPercent bool
	done       int
	hasDone    bool
	total      int
	hasTotal   bool
	bytesDone  int64
	hasBytes   bool
	bytesTotal int64
	hasBTotal  bool
}

func captureFromSnapshot(snap progress.Snapshot) progressCapture {
	c := progressCapture{
		phase: snap.Phase,
		label: snap.Label,
	}
	if snap.Percent != nil {
		c.percent = *snap.Percent
		c.hasPercent = true
	}
	if snap.Done != nil {
		c.done = *snap.Done
		c.hasDone = true
	}
	if snap.Total != nil {
		c.total = *snap.Total
		c.hasTotal = true
	}
	if snap.BytesDone != nil {
		c.bytesDone = *snap.BytesDone
		c.hasBytes = true
	}
	if snap.BytesTotal != nil {
		c.bytesTotal = *snap.BytesTotal
		c.hasBTotal = true
	}
	return c
}

func snapshotProgress(t *testing.T, reg *progress.Registry, id int64) progressCapture {
	t.Helper()
	snap, ok := reg.Snapshot(progress.KindExtract, id, 0)
	if !ok {
		t.Fatalf("progress entry for job %d missing", id)
	}
	return captureFromSnapshot(snap)
}

func TestExtractionProgressPercentMapping(t *testing.T) {
	reg := stepProgressRegistry()
	handle := reg.Begin(progress.KindExtract, 1, 0)
	p := &extractionProgress{handle: handle}

	p.phase(progressPhaseExtracting, progressLabelExtracting)
	p.onMKVExtractPercent(60)
	if got := snapshotProgress(t, reg, 1); !got.hasPercent || math.Abs(got.percent-30) > 1e-9 {
		t.Fatalf("mkvextract 60%% -> %+v, want percent 30", got)
	}
	p.onMKVExtractPercent(100)
	if got := snapshotProgress(t, reg, 1); math.Abs(got.percent-50) > 1e-9 {
		t.Fatalf("mkvextract 100%% -> %.2f, want 50 (first half)", got.percent)
	}

	p.setWrap(0, 2, time.Second)
	p.phase(progressPhaseExtracting, progressWrapLabel(0, 2))
	p.onWrapPercent(50)
	got := snapshotProgress(t, reg, 1)
	if got.label != "Wrapping track 1 of 2" {
		t.Errorf("wrap label = %q, want Wrapping track 1 of 2", got.label)
	}
	if math.Abs(got.percent-62.5) > 1e-9 {
		t.Errorf("wrap 1 at 50%% -> %.2f, want 62.5", got.percent)
	}

	p.setWrap(1, 2, time.Second)
	p.phase(progressPhaseExtracting, progressWrapLabel(1, 2))
	p.onWrapPercent(50)
	got = snapshotProgress(t, reg, 1)
	if got.label != "Wrapping track 2 of 2" {
		t.Errorf("wrap label = %q, want Wrapping track 2 of 2", got.label)
	}
	if math.Abs(got.percent-87.5) > 1e-9 {
		t.Errorf("wrap 2 at 50%% -> %.2f, want 87.5", got.percent)
	}

	// Non-MKV: each per-track FFmpeg call stores (index + fraction) / total.
	// Start a fresh entry because an MKV job never switches to this branch.
	reg.Clear(progress.KindExtract, 1, 0)
	handle = reg.Begin(progress.KindExtract, 1, 0)
	p.handle = handle
	p.phase(progressPhaseExtracting, progressLabelExtracting)
	p.onFFmpegTrackPercent(0, 2, 50)
	if got := snapshotProgress(t, reg, 1); math.Abs(got.percent-25) > 1e-9 {
		t.Fatalf("ffmpeg track 1 at 50%% -> %.2f, want 25", got.percent)
	}
	p.onFFmpegTrackPercent(1, 2, 50)
	if got := snapshotProgress(t, reg, 1); math.Abs(got.percent-75) > 1e-9 {
		t.Fatalf("ffmpeg track 2 at 50%% -> %.2f, want 75", got.percent)
	}
	p.onFFmpegTrackPercent(1, 2, 100)
	if got := snapshotProgress(t, reg, 1); got.percent != 99 {
		t.Fatalf("ffmpeg final 100%% -> %.2f, want capped 99", got.percent)
	}

	// Verifying folds a reference encode into the track's slice.
	p.phase(progressPhaseVerifying, progressLabelVerifying)
	p.handle.Count(0, 2)
	p.beginReferenceEncode(0, 2)
	p.onReferenceEncodePercent(50)
	got = snapshotProgress(t, reg, 1)
	if math.Abs(got.percent-25) > 1e-9 {
		t.Fatalf("reference encode track 1 at 50%% -> %.2f, want 25", got.percent)
	}
	p.handle.Count(1, 2)
	p.beginReferenceEncode(1, 2)
	p.onReferenceEncodePercent(50)
	got = snapshotProgress(t, reg, 1)
	if math.Abs(got.percent-75) > 1e-9 {
		t.Fatalf("reference encode track 2 at 50%% -> %.2f, want 75", got.percent)
	}
	p.handle.Count(2, 2)
	if got := snapshotProgress(t, reg, 1); got.percent != 99 {
		t.Fatalf("final Count(2,2) -> %.2f, want capped 99", got.percent)
	}
	handle.Clear()
	if _, ok := reg.Snapshot(progress.KindExtract, 1, 0); ok {
		t.Fatal("handle.Clear left the progress entry behind")
	}
}

func TestStagedBytesReportsStatFailure(t *testing.T) {
	dir := t.TempDir()
	okPath := filepath.Join(dir, "one.mka")
	if err := os.WriteFile(okPath, []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}
	total, ok := stagedBytes([]StagedTrack{{Path: okPath}})
	if !ok || total != 5 {
		t.Fatalf("stagedBytes = (%d, %v), want (5, true)", total, ok)
	}
	if _, ok := stagedBytes([]StagedTrack{{Path: filepath.Join(dir, "missing.mka")}}); ok {
		t.Fatal("stagedBytes reported ok for a missing staged file")
	}
}

// buildTwoAudioMP4 renders an MP4 with two AAC audio tracks and language tags.
func buildTwoAudioMP4(t *testing.T, dir, name string, seconds float64) string {
	t.Helper()
	ffmpeg := tool(t, "ffmpeg")
	out := filepath.Join(dir, name)
	args := []string{
		"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=440:sample_rate=48000:duration=%g", seconds),
		"-f", "lavfi", "-i", fmt.Sprintf("sine=frequency=660:sample_rate=48000:duration=%g", seconds),
		"-map", "0:a", "-map", "1:a",
		"-c:a", "aac", "-b:a", "128k",
		"-metadata:s:a:0", "language=pol",
		"-metadata:s:a:1", "language=eng",
		out,
	}
	if outp, err := exec.Command(ffmpeg, args...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg two-audio mp4: %v: %s", err, outp)
	}
	return out
}

func containsFFmpegProgressArgs(args []string) bool {
	joined := " " + strings.Join(args, " ") + " "
	for _, want := range []string{
		" -progress pipe:1 ",
		" -stats_period 1 ",
		" -nostats ",
		" -loglevel error ",
	} {
		if !strings.Contains(joined, want) {
			return false
		}
	}
	return true
}

func TestMKVExtractionProgressIsMonotonicAcrossExtractAndWrap(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	source := buildAudioSource(t, t.TempDir(), "Two Track PL.mkv",
		testSourceTrack{lang: "pol", seconds: 1, channels: 1},
		testSourceTrack{lang: "eng", seconds: 1, channels: 1})
	id := h.seedExtracting(source)

	// A stale entry on the same key must be overwritten by the fresh job.
	stale := reg.Begin(progress.KindExtract, id, 0)
	stale.Phase("extracting", "stale label")

	var samples []progressCapture
	var ffmpegArgvs [][]string
	record := func() {
		if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
			samples = append(samples, captureFromSnapshot(snap))
		}
	}
	runStreaming := func(ctx context.Context, name string, args []string, opts progress.RunOptions) ([]byte, error) {
		switch filepath.Base(name) {
		case "mkvextract":
			if len(args) > 0 && args[0] == "tracks" {
				record() // initial phase/label before any progress output
				opts.OnLine("stdout", "Progress: 60%")
				record()
				opts.OnLine("stderr", "Progress: 100%")
				record()
			}
		case "ffmpeg":
			ffmpegArgvs = append(ffmpegArgvs, append([]string(nil), args...))
			opts.OnLine("stdout", "out_time_us=500000")
			opts.OnLine("stdout", "progress=continue")
			record()
		}
		return progress.Run(ctx, name, args, progress.RunOptions{})
	}
	w, err := New(Dependencies{
		Store:        h.db,
		Settings:     h.worker.settings,
		DataDir:      h.data,
		Prober:       h.worker.prober,
		Progress:     reg,
		RunStreaming: runStreaming,
		Logf:         func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	if status, msg := h.status(id); status != "completed" || msg != "" {
		t.Fatalf("status = %q err %q, want completed", status, msg)
	}

	if len(samples) != 5 {
		t.Fatalf("captured %d progress snapshots, want 5: %+v", len(samples), samples)
	}
	initial := samples[0]
	if initial.phase != progressPhaseExtracting || initial.label != progressLabelExtracting {
		t.Errorf("initial phase/label = (%q, %q), want (%q, %q)",
			initial.phase, initial.label, progressPhaseExtracting, progressLabelExtracting)
	}
	if initial.hasPercent {
		t.Errorf("initial percent = %v, want absent before tool output", initial.percent)
	}
	if math.Abs(samples[1].percent-30) > 1e-9 {
		t.Errorf("mkvextract 60%% -> %.2f, want 30", samples[1].percent)
	}
	if math.Abs(samples[2].percent-50) > 1e-9 {
		t.Errorf("mkvextract 100%% -> %.2f, want 50", samples[2].percent)
	}
	if samples[3].label != "Wrapping track 1 of 2" {
		t.Errorf("wrap 1 label = %q", samples[3].label)
	}
	if !(samples[3].percent > 50 && samples[3].percent < 75) {
		t.Errorf("wrap 1 percent = %.2f, want within (50, 75)", samples[3].percent)
	}
	if samples[4].label != "Wrapping track 2 of 2" {
		t.Errorf("wrap 2 label = %q", samples[4].label)
	}
	if !(samples[4].percent > samples[3].percent && samples[4].percent <= 99) {
		t.Errorf("wrap 2 percent = %.2f after wrap 1 %.2f, want monotonic <= 99",
			samples[4].percent, samples[3].percent)
	}
	for i := 1; i < len(samples); i++ {
		if !samples[i].hasPercent || !samples[i-1].hasPercent {
			continue
		}
		if samples[i].percent < samples[i-1].percent {
			t.Errorf("percent regressed %d -> %d: %.2f -> %.2f",
				i-1, i, samples[i-1].percent, samples[i].percent)
		}
		if samples[i].percent >= 100 {
			t.Errorf("active percent = %.2f, want below 100", samples[i].percent)
		}
	}
	if len(ffmpegArgvs) != 2 {
		t.Fatalf("wrap ffmpeg calls = %d, want 2", len(ffmpegArgvs))
	}
	for i, args := range ffmpegArgvs {
		if !containsFFmpegProgressArgs(args) {
			t.Errorf("wrap %d args missing machine-progress options: %v", i+1, args)
		}
		if last := args[len(args)-1]; !strings.HasSuffix(last, ".partial") {
			t.Errorf("wrap %d last arg = %q, want the output path", i+1, last)
		}
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("extraction progress was not cleared after the job completed")
	}
}

func TestFFmpegExtractionProgressCombinesTracks(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	source := buildTwoAudioMP4(t, t.TempDir(), "Two Audio Source.mp4", 1)
	media, err := h.worker.prober.Probe(h.ctx, source)
	if err != nil || len(media.Tracks) != 2 || isMatroskaFormat(media.Format) {
		t.Fatalf("source probe = (%+v, %v), want two tracks in a non-Matroska container", media, err)
	}
	selections := []store.ImportTrackSelection{
		{StreamIndex: media.Tracks[0].Index, LangISO2: "pl", Mux: true},
		{StreamIndex: media.Tracks[1].Index, LangISO2: "en"},
	}
	id := h.seedApproved(source, selections)

	var samples []progressCapture
	var argvs [][]string
	call := 0
	record := func() {
		if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
			samples = append(samples, captureFromSnapshot(snap))
		}
	}
	runStreaming := func(ctx context.Context, name string, args []string, opts progress.RunOptions) ([]byte, error) {
		call++
		argvs = append(argvs, append([]string(nil), args...))
		if call == 1 {
			record() // initial phase/label before any tool output
		}
		opts.OnLine("stdout", "out_time_us=500000")
		opts.OnLine("stdout", "progress=continue")
		record()
		return progress.Run(ctx, name, args, progress.RunOptions{})
	}
	w, err := New(Dependencies{
		Store:        h.db,
		Settings:     h.worker.settings,
		DataDir:      h.data,
		Prober:       h.worker.prober,
		Progress:     reg,
		RunStreaming: runStreaming,
		Logf:         func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	if status, msg := h.status(id); status != "completed" || msg != "" {
		t.Fatalf("status = %q err %q, want completed", status, msg)
	}

	if len(samples) != 3 {
		t.Fatalf("captured %d progress snapshots, want 3: %+v", len(samples), samples)
	}
	if samples[0].phase != progressPhaseExtracting || samples[0].label != progressLabelExtracting || samples[0].hasPercent {
		t.Errorf("initial snapshot = %+v, want extracting/Extracting audio without percent", samples[0])
	}
	if !(samples[1].percent > 0 && samples[1].percent < 50) {
		t.Errorf("track 1 percent = %.2f, want within (0, 50)", samples[1].percent)
	}
	if !(samples[2].percent > 50 && samples[2].percent < 100) {
		t.Errorf("track 2 percent = %.2f, want within (50, 100)", samples[2].percent)
	}
	for _, s := range samples[1:] {
		if s.phase != progressPhaseExtracting || s.label != progressLabelExtracting {
			t.Errorf("per-track snapshot phase/label = (%q, %q)", s.phase, s.label)
		}
	}
	if len(argvs) != 2 {
		t.Fatalf("ffmpeg extraction calls = %d, want 2", len(argvs))
	}
	for i, args := range argvs {
		if !containsFFmpegProgressArgs(args) {
			t.Errorf("extract %d args missing machine-progress options: %v", i+1, args)
		}
		if strings.Contains(strings.Join(args, " "), "mkvextract") {
			t.Errorf("non-Matroska extract used mkvextract: %v", args)
		}
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("extraction progress was not cleared after the job completed")
	}
}

func TestExtractionWithoutProgressOutputStaysLabelOnly(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	source := buildAudioSource(t, t.TempDir(), "No Output.mkv",
		testSourceTrack{lang: "pol", seconds: 0.5, channels: 1})
	id := h.seedExtracting(source)

	var samples []progressCapture
	record := func() {
		if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
			samples = append(samples, captureFromSnapshot(snap))
		}
	}
	runStreaming := func(ctx context.Context, name string, args []string, opts progress.RunOptions) ([]byte, error) {
		record()
		// Execute for real but never feed OnLine, modelling a tool that prints
		// nothing parseable.
		return progress.Run(ctx, name, args, progress.RunOptions{})
	}
	w, err := New(Dependencies{
		Store:        h.db,
		Settings:     h.worker.settings,
		DataDir:      h.data,
		Prober:       h.worker.prober,
		Progress:     reg,
		RunStreaming: runStreaming,
		Logf:         func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	if status, msg := h.status(id); status != "completed" || msg != "" {
		t.Fatalf("status = %q err %q, want completed despite no progress output", status, msg)
	}
	if len(samples) < 2 {
		t.Fatalf("captured %d label-only snapshots, want extraction and wrap", len(samples))
	}
	for i, s := range samples {
		if s.phase != progressPhaseExtracting || !strings.Contains(s.label, "Extracting audio") && !strings.HasPrefix(s.label, "Wrapping track ") {
			t.Errorf("snapshot %d = %+v, want extracting phase label", i, s)
		}
		if s.hasPercent {
			t.Errorf("snapshot %d percent = %.2f, want absent without parseable output", i, s.percent)
		}
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("extraction progress was not cleared after the job completed")
	}
}

func TestExtractionMKVExtractErrorKeepsDiagnosticsAndClearsProgress(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	source := buildAudioSource(t, t.TempDir(), "Corrupt Source.mkv",
		testSourceTrack{lang: "pol", seconds: 0.1, channels: 1})
	id := h.seedExtracting(source)

	runStreaming := func(ctx context.Context, name string, args []string, opts progress.RunOptions) ([]byte, error) {
		if filepath.Base(name) == "mkvextract" {
			opts.OnLine("stdout", "Progress: 50%")
			opts.OnLine("stderr", "Error: corrupted track")
			opts.OnLine("stderr", "second diagnostic line")
			return []byte("Progress: 50%\nError: corrupted track\nsecond diagnostic line"), errors.New("exit status 1")
		}
		return progress.Run(ctx, name, args, progress.RunOptions{})
	}
	w, err := New(Dependencies{
		Store:        h.db,
		Settings:     h.worker.settings,
		DataDir:      h.data,
		Prober:       h.worker.prober,
		Progress:     reg,
		RunStreaming: runStreaming,
		Logf:         func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	status, msg := h.status(id)
	if status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
	for _, want := range []string{"mkvextract", "corrupted track"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error = %q, want it to carry %q", msg, want)
		}
	}
	if strings.Contains(msg, "Progress:") {
		t.Errorf("error = %q, want the progress token stripped from diagnostics", msg)
	}
	if strings.Contains(msg, "second diagnostic line") {
		t.Errorf("error = %q, want firstLine to bound the diagnostics", msg)
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("failure left extraction progress behind")
	}
}

func TestReferenceEncodeProgressFoldsIntoVerifyingTrackCount(t *testing.T) {
	tool(t, "ffmpeg")
	tool(t, "ffprobe")
	tool(t, "mkvmerge")
	h := newHarness(t)
	h.setCompressReferences(t)
	reg := stepProgressRegistry()

	type encodeSample struct {
		done   int
		hasD   bool
		total  int
		hasT   bool
		before progressCapture
		after  progressCapture
	}
	var id int64
	var encodes []encodeSample
	fake := &fakeTranscoder{
		available: true,
		result:    &transcode.Result{},
	}
	fake.onTranscode = func(req transcode.Request) {
		s := encodeSample{}
		if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
			s.before = captureFromSnapshot(snap)
			s.done, s.hasD = s.before.done, s.before.hasDone
			s.total, s.hasT = s.before.total, s.before.hasTotal
		}
		if req.OnProgress != nil {
			req.OnProgress(50)
		}
		if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
			s.after = captureFromSnapshot(snap)
		}
		encodes = append(encodes, s)
		// Write a same-size copy so the size guard declines the encode after
		// the progress callback was exercised.
		data, err := os.ReadFile(req.Input)
		if err != nil {
			return
		}
		_ = os.WriteFile(req.Output, data, 0o600)
	}

	source := buildAudioSource(t, t.TempDir(), "Two References.mkv",
		testSourceTrack{lang: "pol", seconds: 16, channels: 2},
		testSourceTrack{lang: "eng", seconds: 16, channels: 2})
	selections := []store.ImportTrackSelection{
		{StreamIndex: 0, LangISO2: "pl", Mux: true, TrackRole: store.TrackRoleReference},
		{StreamIndex: 1, LangISO2: "en", TrackRole: store.TrackRoleReference},
	}
	id = h.seedApproved(source, selections)

	var hookSnap progressCapture
	hookOK := false
	w, err := New(Dependencies{
		Store:      h.db,
		Settings:   h.worker.settings,
		DataDir:    h.data,
		Prober:     h.worker.prober,
		Transcoder: fake,
		Progress:   reg,
		VaultHook: func(context.Context, store.ImportExtractionJob, []StagedTrack) error {
			if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
				hookSnap = captureFromSnapshot(snap)
				hookOK = true
			}
			return nil
		},
		Logf: func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	if status, msg := h.status(id); status != "completed" || msg != "" {
		t.Fatalf("status = %q err %q, want completed", status, msg)
	}
	if len(encodes) != 2 {
		t.Fatalf("reference encodes = %d, want 2", len(encodes))
	}
	for i, enc := range encodes {
		if enc.before.phase != progressPhaseVerifying || enc.before.label != progressLabelEncodeRef {
			t.Errorf("encode %d before phase/label = (%q, %q), want (%q, %q)",
				i, enc.before.phase, enc.before.label, progressPhaseVerifying, progressLabelEncodeRef)
		}
		if !enc.hasD || enc.done != i || !enc.hasT || enc.total != 2 {
			t.Errorf("encode %d count = done %d/%v total %d/%v, want %d/2", i, enc.done, enc.hasD, enc.total, enc.hasT, i)
		}
		if !enc.after.hasPercent {
			t.Errorf("encode %d callback did not publish a percent", i)
		}
		want := (float64(i) + 0.5) / 2 * 100
		if math.Abs(enc.after.percent-want) > 1e-9 {
			t.Errorf("encode %d callback percent = %.2f, want %.2f", i, enc.after.percent, want)
		}
	}
	if !hookOK {
		t.Fatal("vault hook saw no writing_vault progress snapshot")
	}
	if hookSnap.phase != progressPhaseWritingVault || hookSnap.label != progressLabelWriting {
		t.Errorf("hook phase/label = (%q, %q), want (%q, %q)",
			hookSnap.phase, hookSnap.label, progressPhaseWritingVault, progressLabelWriting)
	}
	if !hookSnap.hasBTotal || hookSnap.bytesTotal <= 0 || hookSnap.bytesDone != 0 {
		t.Errorf("hook bytes = done %d total %d, want 0 of positive total", hookSnap.bytesDone, hookSnap.bytesTotal)
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("verifying/writing progress was not cleared after the job completed")
	}
}

func TestExtractionWritingVaultErrorClearsProgress(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	source := buildAudioSource(t, t.TempDir(), "Vault Fails.mkv",
		testSourceTrack{lang: "pol", seconds: 0.1, channels: 1})
	id := h.seedExtracting(source)

	var hookSnap progressCapture
	hookOK := false
	w, err := New(Dependencies{
		Store:    h.db,
		Settings: h.worker.settings,
		DataDir:  h.data,
		Prober:   h.worker.prober,
		Progress: reg,
		VaultHook: func(context.Context, store.ImportExtractionJob, []StagedTrack) error {
			if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
				hookSnap = captureFromSnapshot(snap)
				hookOK = true
			}
			return errors.New("vault write exploded")
		},
		Logf: func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	status, msg := h.status(id)
	if status != "failed" || !strings.Contains(msg, "vault write exploded") {
		t.Fatalf("status = %q err = %q, want failed naming the vault error", status, msg)
	}
	if !hookOK {
		t.Fatal("vault hook saw no writing_vault progress")
	}
	if hookSnap.phase != progressPhaseWritingVault || hookSnap.label != progressLabelWriting {
		t.Errorf("hook phase/label = (%q, %q)", hookSnap.phase, hookSnap.label)
	}
	if !hookSnap.hasBTotal || hookSnap.bytesTotal <= 0 {
		t.Errorf("hook bytes_total = %d/%v, want positive staged total", hookSnap.bytesTotal, hookSnap.hasBTotal)
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("writing_vault failure left progress behind")
	}
}

type panicStageStore struct {
	*store.Store
	panicSetStage bool
}

func (s *panicStageStore) SetImportStage(ctx context.Context, id int64, stage store.ImportStage) error {
	if s.panicSetStage {
		panic("stage boom")
	}
	return s.Store.SetImportStage(ctx, id, stage)
}

func TestMKVWrapErrorPrefersStderrDiagnosticOverProgress(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	source := buildAudioSource(t, t.TempDir(), "Wrap Fails.mkv",
		testSourceTrack{lang: "pol", seconds: 0.5, channels: 1})
	id := h.seedExtracting(source)

	var wrapSnap progressCapture
	wrapOK := false
	runStreaming := func(ctx context.Context, name string, args []string, opts progress.RunOptions) ([]byte, error) {
		switch filepath.Base(name) {
		case "ffmpeg":
			opts.OnLine("stdout", "out_time_us=250000")
			opts.OnLine("stdout", "progress=continue")
			opts.OnLine("stderr", "Error: muxer failed")
			opts.OnLine("stderr", "second line")
			if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
				wrapSnap = captureFromSnapshot(snap)
				wrapOK = true
			}
			return []byte("out_time_us=250000\nprogress=continue\nbitrate=N/A\nError: muxer failed\nsecond line"),
				errors.New("exit status 1")
		default:
			return progress.Run(ctx, name, args, opts)
		}
	}
	w, err := New(Dependencies{
		Store:        h.db,
		Settings:     h.worker.settings,
		DataDir:      h.data,
		Prober:       h.worker.prober,
		Progress:     reg,
		RunStreaming: runStreaming,
		Logf:         func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	status, msg := h.status(id)
	if status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
	if !strings.Contains(msg, "muxer failed") {
		t.Errorf("error = %q, want it to carry the stderr diagnostic", msg)
	}
	for _, token := range []string{"out_time_us=", "progress=continue", "bitrate=", "second line"} {
		if strings.Contains(msg, token) {
			t.Errorf("error = %q, want it not to carry %q", msg, token)
		}
	}
	if !wrapOK || wrapSnap.label != "Wrapping track 1 of 1" || !wrapSnap.hasPercent {
		t.Errorf("wrap progress = %+v (ok=%v), want wrapping label and percent before failure", wrapSnap, wrapOK)
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("wrap failure left extraction progress behind")
	}
}

func TestFFmpegExtractionErrorPrefersStderrDiagnosticOverProgress(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	tool(t, "ffmpeg")
	source := buildTwoAudioMP4(t, t.TempDir(), "FFmpeg Fails.mp4", 1)
	media, err := h.worker.prober.Probe(h.ctx, source)
	if err != nil || len(media.Tracks) != 2 {
		t.Fatalf("source probe = (%+v, %v), want two tracks", media, err)
	}
	id := h.seedApproved(source, []store.ImportTrackSelection{
		{StreamIndex: media.Tracks[0].Index, LangISO2: "pl", Mux: true},
		{StreamIndex: media.Tracks[1].Index, LangISO2: "en"},
	})

	runStreaming := func(ctx context.Context, name string, args []string, opts progress.RunOptions) ([]byte, error) {
		if filepath.Base(name) != "ffmpeg" {
			return progress.Run(ctx, name, args, opts)
		}
		opts.OnLine("stdout", "out_time_us=500000")
		opts.OnLine("stdout", "progress=continue")
		opts.OnLine("stderr", "Error: decoder exploded")
		opts.OnLine("stderr", "second line")
		return []byte("out_time_us=500000\nprogress=continue\nbitrate=N/A\nError: decoder exploded\nsecond line"),
			errors.New("exit status 1")
	}
	w, err := New(Dependencies{
		Store:        h.db,
		Settings:     h.worker.settings,
		DataDir:      h.data,
		Prober:       h.worker.prober,
		Progress:     reg,
		RunStreaming: runStreaming,
		Logf:         func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	status, msg := h.status(id)
	if status != "failed" {
		t.Fatalf("status = %q, want failed", status)
	}
	if !strings.Contains(msg, "decoder exploded") {
		t.Errorf("error = %q, want it to carry the stderr diagnostic", msg)
	}
	for _, token := range []string{"out_time_us=", "progress=continue", "bitrate=", "second line"} {
		if strings.Contains(msg, token) {
			t.Errorf("error = %q, want it not to carry %q", msg, token)
		}
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("ffmpeg extraction failure left progress behind")
	}
}

func TestReuseOnlyExtractionPublishesNoExtractProgress(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	source := filepath.Join(t.TempDir(), "Reuse Only.mkv")
	if err := os.WriteFile(source, []byte("not parsed"), 0o600); err != nil {
		t.Fatal(err)
	}
	id := h.seedApproved(source, []store.ImportTrackSelection{{
		StreamIndex:       0,
		LangISO2:          "pl",
		Mux:               true,
		ReuseVaultTrackID: 7,
	}})

	hookCalled := false
	var hookSnap progressCapture
	hookOK := false
	w, err := New(Dependencies{
		Store:    h.db,
		Settings: h.worker.settings,
		DataDir:  h.data,
		Prober:   h.worker.prober,
		Progress: reg,
		VaultHook: func(_ context.Context, _ store.ImportExtractionJob, staged []StagedTrack) error {
			hookCalled = true
			if len(staged) != 0 {
				t.Errorf("reuse-only hook staged %d tracks, want 0", len(staged))
			}
			if snap, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
				hookSnap = captureFromSnapshot(snap)
				hookOK = true
			}
			return nil
		},
		Logf: func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	if status, msg := h.status(id); status != "completed" || msg != "" {
		t.Fatalf("status = %q err %q, want completed", status, msg)
	}
	if !hookCalled {
		t.Fatal("reuse-only job did not invoke the vault hook")
	}
	if hookOK {
		t.Errorf("reuse-only job published extraction progress %+v, want none", hookSnap)
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("reuse-only job left extraction progress behind")
	}
}

func TestExtractionProgressClearsOnPanic(t *testing.T) {
	h := newHarness(t)
	reg := stepProgressRegistry()
	source := buildAudioSource(t, t.TempDir(), "Panic Source.mkv",
		testSourceTrack{lang: "pol", seconds: 0.1, channels: 1})
	id := h.seedExtracting(source)
	stale := reg.Begin(progress.KindExtract, id, 0)
	stale.Phase("extracting", "stale panic label")

	w, err := New(Dependencies{
		Store:    &panicStageStore{Store: h.db, panicSetStage: true},
		Settings: h.worker.settings,
		DataDir:  h.data,
		Prober:   h.worker.prober,
		Progress: reg,
		Logf:     func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("extract.New: %v", err)
	}
	if processed, err := w.ProcessOnce(h.ctx); err != nil || !processed {
		t.Fatalf("ProcessOnce = (%v, %v), want (true, nil)", processed, err)
	}
	status, msg := h.status(id)
	if status != "failed" || !strings.Contains(msg, "panic: stage boom") {
		t.Fatalf("status = %q err = %q, want failed naming the panic", status, msg)
	}
	if _, ok := reg.Snapshot(progress.KindExtract, id, 0); ok {
		t.Fatal("panicking job left progress behind")
	}
}
