package extract

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/Subject412/dubarr/backend/internal/progress"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// Live progress phases are the three persisted import stages; the strings are
// derived from the store constants so progress can never drift from them.
const (
	progressPhaseExtracting   = string(store.ImportStageExtracting)
	progressPhaseVerifying    = string(store.ImportStageVerifying)
	progressPhaseWritingVault = string(store.ImportStageWritingVault)

	progressLabelExtracting  = "Extracting audio"
	progressLabelVerifying   = "Verifying"
	progressLabelWriting     = "Writing to vault"
	progressLabelEncodeRef   = "Encoding reference track"
	progressMKVExtractHalf   = 50.0
	progressMKVWrapHalf      = 50.0
	progressTrackPercentFull = 100.0
)

func progressWrapLabel(index, total int) string {
	return fmt.Sprintf("Wrapping track %d of %d", index+1, total)
}

// extractProgressKey carries the active job's progress tracker through the
// extraction call chain without changing the helpers' method signatures.
type extractProgressKey struct{}

func withExtractProgress(ctx context.Context, p *extractionProgress) context.Context {
	return context.WithValue(ctx, extractProgressKey{}, p)
}

func extractProgressFrom(ctx context.Context) *extractionProgress {
	if ctx == nil {
		return nil
	}
	p, _ := ctx.Value(extractProgressKey{}).(*extractionProgress)
	if p == nil || p.handle == nil {
		return nil
	}
	return p
}

// extractionProgress maps extraction phases and per-tool fractions onto the
// job's progress handle. Percent is phase-relative and the registry enforces
// monotonicity within a phase; the combination formulas below keep MKV's
// two-step extraction from ever moving backwards.
type extractionProgress struct {
	handle *progress.Handle

	mu           sync.Mutex
	wrapDone     int
	wrapTotal    int
	wrapDuration time.Duration
	verifyDone   int
	verifyTotal  int
}

func (p *extractionProgress) phase(phase, label string) {
	p.handle.Phase(phase, label)
}

func (p *extractionProgress) percent(percent float64) {
	p.handle.Percent(percent)
}

// onMKVExtractPercent maps mkvextract's whole-file percent into the first half
// of the extracting bar.
func (p *extractionProgress) onMKVExtractPercent(percent float64) {
	p.percent(percent * (progressMKVExtractHalf / 100.0))
}

// setWrap configures the current wrap call: index is 0-based, done counts
// wraps already completed, and duration is the track's expected length.
func (p *extractionProgress) setWrap(index, total int, duration time.Duration) {
	p.mu.Lock()
	p.wrapDone = index
	p.wrapTotal = total
	p.wrapDuration = duration
	p.mu.Unlock()
}

func (p *extractionProgress) currentWrapDuration() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.wrapDuration
}

// onWrapPercent maps the current wrap's fraction into the second half of the
// extracting bar, combined across tracks as (done + fraction) / total.
func (p *extractionProgress) onWrapPercent(percent float64) {
	p.mu.Lock()
	done, total := p.wrapDone, p.wrapTotal
	p.mu.Unlock()
	if total <= 0 {
		return
	}
	fraction := percent / 100.0
	overall := progressMKVExtractHalf +
		progressMKVWrapHalf*(float64(done)+fraction)/float64(total)
	p.percent(overall)
}

// onFFmpegTrackPercent maps one per-track FFmpeg extraction onto the overall
// bar as (trackIndex + fraction) / total.
func (p *extractionProgress) onFFmpegTrackPercent(index, total int, percent float64) {
	if total <= 0 {
		return
	}
	fraction := percent / 100.0
	overall := (float64(index) + fraction) / float64(total) * progressTrackPercentFull
	p.percent(overall)
}

func (p *extractionProgress) beginReferenceEncode(done, total int) {
	p.mu.Lock()
	p.verifyDone = done
	p.verifyTotal = total
	p.mu.Unlock()
}

// onReferenceEncodePercent folds the encode fraction into the verifying
// track's slice, (done + fraction) / total, so the overall extraction bar
// keeps moving during a reference compression without regressing.
func (p *extractionProgress) onReferenceEncodePercent(percent float64) {
	p.mu.Lock()
	done, total := p.verifyDone, p.verifyTotal
	p.mu.Unlock()
	if total <= 0 {
		return
	}
	fraction := percent / 100.0
	overall := (float64(done) + fraction) / float64(total) * progressTrackPercentFull
	p.percent(overall)
}

// ffmpegProgressArgs are the machine-progress options appended to every
// extraction/wrap ffmpeg invocation: progress on stdout, errors on stderr.
func ffmpegProgressArgs() []string {
	return []string{"-progress", "pipe:1", "-stats_period", "1", "-nostats", "-loglevel", "error"}
}

// runFFmpegWithProgress streams one ffmpeg call, parsing stdout progress
// blocks and reporting percentages relative to expected. Unknown duration
// reports no percent; stderr still feeds the combined output for diagnostics.
// The returned diagnostics capture the first non-progress diagnostic line so a
// failed command reports the real error rather than a progress token.
func (w *Worker) runFFmpegWithProgress(ctx context.Context, bin string, args []string, expected time.Duration, onPercent func(float64)) ([]byte, *toolDiagnostics, error) {
	acc := &progress.FFmpegAccumulator{}
	diag := &toolDiagnostics{}
	opts := progress.RunOptions{
		OnLine: func(stream, line string) {
			diag.observe(stream, line)
			if stream != "stdout" {
				return
			}
			block, ok := acc.AddLine(line)
			if !ok {
				return
			}
			if percent, ok := block.Percent(expected); ok && onPercent != nil {
				onPercent(percent)
			}
		},
	}
	outp, err := w.runStreamingTool(ctx, bin, args, opts)
	return outp, diag, err
}

// toolDiagnostics keeps the first non-progress line a streaming tool writes,
// preferring stderr, so progress output on stdout can never replace the real
// failure diagnostic firstLine reports.
type toolDiagnostics struct {
	mu     sync.Mutex
	stderr string
	stdout string
}

// observe records line when it is a diagnostic rather than machine progress.
func (d *toolDiagnostics) observe(stream, line string) {
	if d == nil || isProgressLine(line) {
		return
	}
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if stream == "stderr" {
		if d.stderr == "" {
			d.stderr = line
		}
		return
	}
	if d.stdout == "" {
		d.stdout = line
	}
}

// firstLine returns the bounded failure diagnostic: the first non-progress
// stderr line, else the first non-progress stdout line, else the legacy
// combined output's first line. A nil receiver keeps the legacy shape.
func (d *toolDiagnostics) firstLine(outp []byte) string {
	if d != nil {
		d.mu.Lock()
		line := d.stderr
		if line == "" {
			line = d.stdout
		}
		d.mu.Unlock()
		if line != "" {
			return boundLine(line)
		}
	}
	return firstLine(outp)
}

// isProgressLine reports whether a tool line is machine progress rather than a
// diagnostic. Only known progress shapes are skipped so genuine output that
// merely contains an equals sign stays eligible as an error message.
func isProgressLine(line string) bool {
	if _, ok := progress.ParseMKVExtractPercent(line); ok {
		return true
	}
	if _, ok := progress.ParseMKVMergePercent(line); ok {
		return true
	}
	key, _ := progress.ParseFFmpegProgressLine(line)
	if key == "" {
		return false
	}
	switch key {
	case "frame", "fps", "bitrate", "total_size", "out_time_us", "out_time_ms", "out_time",
		"dup_frames", "drop_frames", "speed", "progress":
		return true
	}
	return strings.HasPrefix(key, "stream_") && strings.HasSuffix(key, "_q")
}

func (w *Worker) runStreamingTool(ctx context.Context, name string, args []string, opts progress.RunOptions) ([]byte, error) {
	if w.runStreaming != nil {
		return w.runStreaming(ctx, name, args, opts)
	}
	return progress.Run(ctx, name, args, opts)
}

// stagedBytes sums the staged tracks' on-disk sizes. Any stat failure reports
// false so the writing_vault phase stays label-only rather than guessing.
func stagedBytes(tracks []StagedTrack) (int64, bool) {
	var total int64
	for _, track := range tracks {
		info, err := os.Stat(track.Path)
		if err != nil {
			return 0, false
		}
		total += info.Size()
	}
	return total, true
}
