package progress

import (
	"math"
	"testing"
	"time"
)

func approxP(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func TestParseMKVExtractPercent(t *testing.T) {
	cases := []struct {
		line string
		want float64
		ok   bool
	}{
		{"Progress: 42%", 42, true},
		{"Progress: 42.5%", 42.5, true},
		{"  Progress: 0%  ", 0, true},
		{"Progress: 100%", 100, true},
		{"[info] Progress: 10% done", 10, true},
		{"Progress:12%", 12, true},
		{"Progress: 99.9 %", 99.9, true},
		{"Progress: abc%", 0, false},
		{"Progress: -3%", 0, false},
		{"Progress: 101%", 0, false},
		{"Progress: 12.3.4%", 0, false},
		{"Progress: %", 0, false},
		{"Progress 50%", 0, false},
		{"#GUI#progress 50%", 0, false},
		{"", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseMKVExtractPercent(tc.line)
		if ok != tc.ok {
			t.Errorf("ParseMKVExtractPercent(%q) ok = %v, want %v", tc.line, ok, tc.ok)
			continue
		}
		if ok && !approxP(got, tc.want) {
			t.Errorf("ParseMKVExtractPercent(%q) = %v, want %v", tc.line, got, tc.want)
		}
	}
}

func TestParseMKVMergePercent(t *testing.T) {
	cases := []struct {
		line string
		want float64
		ok   bool
	}{
		{"#GUI#progress 42%", 42, true},
		{"#GUI#progress 12.5%", 12.5, true},
		{"  #GUI#progress 7%  ", 7, true},
		{"#GUI#progress 100%", 100, true},
		{"#GUI#progress 0%", 0, true},
		{"#GUI#progress abc%", 0, false},
		{"#GUI#progress -1%", 0, false},
		{"#GUI#progress 101%", 0, false},
		{"#GUI#progress 10", 0, false},
		{"Progress: 42%", 0, false},
		{"#GUI#warning something", 0, false},
		{"", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseMKVMergePercent(tc.line)
		if ok != tc.ok {
			t.Errorf("ParseMKVMergePercent(%q) ok = %v, want %v", tc.line, ok, tc.ok)
			continue
		}
		if ok && !approxP(got, tc.want) {
			t.Errorf("ParseMKVMergePercent(%q) = %v, want %v", tc.line, got, tc.want)
		}
	}
}

func TestParseFFmpegProgressLine(t *testing.T) {
	cases := []struct {
		line     string
		key, val string
	}{
		{"out_time_us=123456", "out_time_us", "123456"},
		{"out_time_ms=123456", "out_time_ms", "123456"},
		{"total_size=N/A", "total_size", "N/A"},
		{"speed=1.5x", "speed", "1.5x"},
		{"progress=end", "progress", "end"},
		{"out_time=00:00:01.500000", "out_time", "00:00:01.500000"},
		{"  bitrate = N/A  ", "bitrate", "N/A"},
		{"no_equals", "", ""},
		{"", "", ""},
	}
	for _, tc := range cases {
		k, v := ParseFFmpegProgressLine(tc.line)
		if k != tc.key || v != tc.val {
			t.Errorf("ParseFFmpegProgressLine(%q) = (%q, %q), want (%q, %q)", tc.line, k, v, tc.key, tc.val)
		}
	}
}

func TestFFmpegAccumulatorFullBlock(t *testing.T) {
	var acc FFmpegAccumulator
	lines := []string{
		"frame=1",
		"fps=0.00",
		"bitrate=N/A",
		"total_size=2048",
		"out_time_us=500000",
		"out_time_ms=500000",
		"out_time=00:00:00.500000",
		"dup_frames=0",
		"drop_frames=0",
		"speed=1.5x",
		"progress=continue",
	}
	var block FFmpegProgress
	var complete bool
	for _, line := range lines {
		block, complete = acc.AddLine(line)
		if complete && line != "progress=continue" {
			t.Fatalf("block completed early at %q", line)
		}
	}
	if !complete {
		t.Fatal("block did not complete at progress=")
	}
	if !block.HasTime || block.OutTimeUS != 500000 {
		t.Fatalf("time = %+v", block)
	}
	if !block.HasSize || block.TotalSize != 2048 {
		t.Fatalf("size = %+v", block)
	}
	if block.Speed != "1.5x" || block.Progress != "continue" {
		t.Fatalf("speed/progress = %q/%q", block.Speed, block.Progress)
	}
	pct, ok := block.Percent(2 * time.Second)
	if !ok || !approxP(pct, 25) {
		t.Fatalf("Percent = %v ok=%v, want 25", pct, ok)
	}
}

func TestFFmpegOutTimeMsIsMicroseconds(t *testing.T) {
	var acc FFmpegAccumulator
	block, complete := resetAndFeed(t, &acc, "out_time_ms=1000000", "progress=end")
	if !complete {
		t.Fatal("block did not complete")
	}
	if block.Progress != "end" {
		t.Fatalf("progress = %q", block.Progress)
	}
	if !block.HasTime || block.OutTimeUS != 1000000 {
		t.Fatalf("out_time_ms should be microseconds: %+v", block)
	}
	pct, ok := block.Percent(2 * time.Second)
	if !ok || !approxP(pct, 50) {
		t.Fatalf("Percent = %v ok=%v, want 50", pct, ok)
	}
}

func resetAndFeed(t *testing.T, acc *FFmpegAccumulator, lines ...string) (FFmpegProgress, bool) {
	t.Helper()
	var block FFmpegProgress
	var complete bool
	for _, line := range lines {
		block, complete = acc.AddLine(line)
	}
	return block, complete
}

func TestFFmpegAccumulatorOutTimeFallbackAndReset(t *testing.T) {
	var acc FFmpegAccumulator
	block, complete := resetAndFeed(t, &acc,
		"out_time=00:00:01.250000",
		"progress=end",
	)
	if !complete {
		t.Fatal("block did not complete")
	}
	if !block.HasTime || block.OutTimeUS != 1250000 {
		t.Fatalf("out_time fallback = %+v", block)
	}
	pct, ok := block.Percent(2500 * time.Millisecond)
	if !ok || !approxP(pct, 50) {
		t.Fatalf("Percent = %v ok=%v, want 50", pct, ok)
	}

	// A new block after progress=end starts clean.
	block, complete = resetAndFeed(t, &acc, "speed=2x", "progress=continue")
	if !complete {
		t.Fatal("second block did not complete")
	}
	if block.HasTime || block.OutTimeUS != 0 || block.TotalSize != 0 {
		t.Fatalf("accumulator did not reset: %+v", block)
	}
	if block.Speed != "2x" {
		t.Fatalf("speed = %q", block.Speed)
	}
	if _, ok := block.Percent(time.Second); ok {
		t.Fatal("Percent without time sample must be false")
	}
}

func TestFFmpegAccumulatorNASafeAndMalformedIgnored(t *testing.T) {
	var acc FFmpegAccumulator
	block, complete := resetAndFeed(t, &acc,
		"out_time_us=N/A",
		"out_time_ms=N/A",
		"out_time=N/A",
		"total_size=N/A",
		"speed=N/A",
		"out_time_us=not-a-number",
		"total_size=12x",
		"progress=continue",
	)
	if !complete {
		t.Fatal("non-progress lines must not complete the block")
	}
	if block.HasTime {
		t.Fatalf("N/A must not produce a time sample: %+v", block)
	}
	if block.HasSize {
		t.Fatalf("malformed size must be ignored: %+v", block)
	}
	if block.Speed != "N/A" {
		t.Fatalf("speed = %q", block.Speed)
	}
	if _, ok := block.Percent(time.Minute); ok {
		t.Fatal("Percent must be false without a time sample")
	}

	// Unknown progress value is ignored (no block flush).
	if _, complete := acc.AddLine("progress=bogus"); complete {
		t.Fatal("unknown progress value must not complete a block")
	}
}

func TestFFmpegPercentClampAndEdgeCases(t *testing.T) {
	block := FFmpegProgress{HasTime: true, OutTimeUS: 5_000_000}
	pct, ok := block.Percent(2 * time.Second)
	if !ok || !approxP(pct, 99) {
		t.Fatalf("Percent over duration = %v ok=%v, want 99", pct, ok)
	}

	zero := FFmpegProgress{HasTime: true, OutTimeUS: 0}
	pct, ok = zero.Percent(2 * time.Second)
	if !ok || pct != 0 {
		t.Fatalf("zero time = %v ok=%v, want 0 true", pct, ok)
	}

	if _, ok := block.Percent(0); ok {
		t.Fatal("Percent without expected duration must be false")
	}
	if _, ok := block.Percent(-time.Second); ok {
		t.Fatal("Percent with negative expected duration must be false")
	}
	if _, ok := (&FFmpegProgress{}).Percent(time.Second); ok {
		t.Fatal("Percent without time must be false")
	}
}
