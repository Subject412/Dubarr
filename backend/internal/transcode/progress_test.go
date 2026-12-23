package transcode

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/progress"
)

type transcodeLine struct {
	stream string
	text   string
}

type fakeTranscodeTool struct {
	inputMS, outputMS             int64
	inputCodec, outputCodec       string
	inputChannels, outputChannels int
	outputPath                    string
	streamLines                   []transcodeLine
	streamErr                     error
	streamOut                     []byte
	streamWaitCtx                 bool
	streamArgs                    []string
	streamCalls                   int
	legacyErr                     error
	legacyOut                     []byte
	legacyArgs                    []string
	legacyEncodeCalls             int
}

func newFakeTranscode(inputMS, outputMS int64, outputPath string) *fakeTranscodeTool {
	return &fakeTranscodeTool{
		inputMS:        inputMS,
		outputMS:       outputMS,
		inputCodec:     "flac",
		outputCodec:    "flac",
		inputChannels:  2,
		outputChannels: 2,
		outputPath:     outputPath,
	}
}

func probeJSON(codec string, channels int, ms int64) []byte {
	sec := float64(ms) / 1000
	return []byte(fmt.Sprintf(
		`{"streams":[{"codec_name":%q,"codec_type":"audio","channels":%d,"duration":"%.6f"}],"format":{"duration":"%.6f"}}`,
		codec, channels, sec, sec))
}

func (f *fakeTranscodeTool) run(_ context.Context, _ string, args ...string) ([]byte, error) {
	if hasArg(args, "-show_entries") {
		if args[len(args)-1] == f.outputPath {
			return probeJSON(f.outputCodec, f.outputChannels, f.outputMS), nil
		}
		return probeJSON(f.inputCodec, f.inputChannels, f.inputMS), nil
	}
	f.legacyEncodeCalls++
	f.legacyArgs = append([]string(nil), args...)
	if f.legacyErr != nil {
		return f.legacyOut, f.legacyErr
	}
	if err := os.WriteFile(f.outputPath, []byte("encoded"), 0o644); err != nil {
		return nil, err
	}
	return f.legacyOut, nil
}

func (f *fakeTranscodeTool) runStreaming(ctx context.Context, _ string, args []string, opts progress.RunOptions) ([]byte, error) {
	f.streamCalls++
	f.streamArgs = append([]string(nil), args...)
	if f.streamWaitCtx {
		<-ctx.Done()
		return f.streamOut, ctx.Err()
	}
	if opts.OnLine != nil {
		for _, l := range f.streamLines {
			opts.OnLine(l.stream, l.text)
		}
	}
	if f.streamErr != nil {
		return f.streamOut, f.streamErr
	}
	if err := os.WriteFile(f.outputPath, []byte("encoded"), 0o644); err != nil {
		return nil, err
	}
	return f.streamOut, nil
}

func newProgressTranscoder(fake *fakeTranscodeTool) *Transcoder {
	return New(Dependencies{
		FFmpegPath:   "/fake/ffmpeg",
		FFprobePath:  "/fake/ffprobe",
		Run:          fake.run,
		RunStreaming: fake.runStreaming,
	})
}

func TestTranscodeNilOnProgressArgvUnchanged(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mka")
	out := filepath.Join(dir, "out.mka")
	fake := newFakeTranscode(10000, 10000, out)
	tr := newProgressTranscoder(fake)
	req := Request{Input: in, Output: out, Plan: Plan{Codec: CodecFLAC}}
	res, err := tr.Transcode(context.Background(), req)
	if err != nil {
		t.Fatalf("Transcode: %v", err)
	}
	if fake.streamCalls != 0 {
		t.Fatalf("streaming seam called %d times without OnProgress", fake.streamCalls)
	}
	if fake.legacyEncodeCalls != 1 {
		t.Fatalf("legacy encode called %d times, want 1", fake.legacyEncodeCalls)
	}
	wantArgs, err := BuildArgs(req)
	if err != nil {
		t.Fatalf("BuildArgs: %v", err)
	}
	if !reflect.DeepEqual(fake.legacyArgs, wantArgs) {
		t.Fatalf("encode argv = %v, want %v", fake.legacyArgs, wantArgs)
	}
	wantCommand := append([]string{"/fake/ffmpeg"}, wantArgs...)
	if !reflect.DeepEqual(res.Command, wantCommand) {
		t.Fatalf("Command = %v, want %v", res.Command, wantCommand)
	}
	for _, forbidden := range []string{"-progress", "-stats_period", "-nostats", "-loglevel"} {
		if hasArg(fake.legacyArgs, forbidden) {
			t.Fatalf("nil OnProgress argv carries %q: %v", forbidden, fake.legacyArgs)
		}
	}
}

func TestTranscodeProgressParsesBlocksFromStdoutAndCapsAt99(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mka")
	out := filepath.Join(dir, "out.mka")
	fake := newFakeTranscode(10000, 10000, out)
	fake.streamLines = []transcodeLine{
		{"stdout", "out_time=N/A"},
		{"stdout", "out_time_us=N/A"},
		{"stdout", "speed=N/A"},
		{"stdout", "total_size=N/A"},
		{"stdout", "progress=continue"},
		{"stdout", "out_time_us=2500000"},
		{"stdout", "speed=N/A"},
		{"stdout", "progress=continue"},
		{"stderr", "out_time_us=9900000"},
		{"stderr", "progress=continue"},
		{"stdout", "out_time_ms=5000000"},
		{"stdout", "progress=continue"},
		{"stdout", "out_time_us=10000000"},
		{"stdout", "progress=end"},
	}
	var got []float64
	req := Request{
		Input: in, Output: out, Plan: Plan{Codec: CodecFLAC},
		OnProgress: func(p float64) { got = append(got, p) },
	}
	res, err := newProgressTranscoder(fake).Transcode(context.Background(), req)
	if err != nil {
		t.Fatalf("Transcode: %v", err)
	}
	want := []float64{25, 50, 99}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("progress = %v, want %v", got, want)
	}
	if fake.streamCalls != 1 {
		t.Fatalf("streaming encode calls = %d, want 1", fake.streamCalls)
	}
	if fake.legacyEncodeCalls != 0 {
		t.Fatalf("legacy encode calls = %d, want 0", fake.legacyEncodeCalls)
	}
	base, err := BuildArgs(req)
	if err != nil {
		t.Fatalf("BuildArgs: %v", err)
	}
	wantArgs := append(append([]string(nil), base...),
		"-progress", "pipe:1", "-stats_period", "1", "-nostats", "-loglevel", "error")
	if !reflect.DeepEqual(fake.streamArgs, wantArgs) {
		t.Fatalf("streaming argv = %v, want %v", fake.streamArgs, wantArgs)
	}
	if !reflect.DeepEqual(res.Command, append([]string{"/fake/ffmpeg"}, wantArgs...)) {
		t.Fatalf("Command = %v", res.Command)
	}
}

func TestTranscodeProgressUnknownDurationEmitsNoPercent(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mka")
	out := filepath.Join(dir, "out.mka")
	fake := newFakeTranscode(0, 0, out)
	fake.streamLines = []transcodeLine{
		{"stdout", "out_time_us=1000000"},
		{"stdout", "progress=continue"},
	}
	calls := 0
	_, err := newProgressTranscoder(fake).Transcode(context.Background(), Request{
		Input: in, Output: out, Plan: Plan{Codec: CodecFLAC},
		OnProgress: func(float64) { calls++ },
	})
	if err != nil {
		t.Fatalf("Transcode: %v", err)
	}
	if calls != 0 {
		t.Fatalf("unknown duration emitted %d progress callbacks, want 0", calls)
	}
}

func TestTranscodeProgressNoToolOutputStillSucceeds(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mka")
	out := filepath.Join(dir, "out.mka")
	fake := newFakeTranscode(4000, 4000, out)
	calls := 0
	_, err := newProgressTranscoder(fake).Transcode(context.Background(), Request{
		Input: in, Output: out, Plan: Plan{Codec: CodecFLAC},
		OnProgress: func(float64) { calls++ },
	})
	if err != nil {
		t.Fatalf("Transcode without progress output: %v", err)
	}
	if calls != 0 {
		t.Fatalf("progress callbacks = %d, want 0", calls)
	}
}

func TestTranscodeProgressDenominators(t *testing.T) {
	segments := []Segment{{StartSec: 0, EndSec: 2, OffsetMS: 0}, {StartSec: 2, EndSec: 4, OffsetMS: 0}}
	cases := []struct {
		name              string
		inputMS, outputMS int64
		plan              Plan
		trimMS            int64
		sourceDurationMS  int64
		segments          []Segment
		outTimeUS         int64
		wantPct           float64
	}{
		{
			name:    "probed duration",
			inputMS: 8000, outputMS: 8000,
			plan:      Plan{Codec: CodecFLAC},
			outTimeUS: 4000000,
			wantPct:   50,
		},
		{
			name:    "trim cut",
			inputMS: 10000, outputMS: 4000,
			plan:      Plan{Codec: CodecFLAC},
			trimMS:    4000,
			outTimeUS: 1000000,
			wantPct:   25,
		},
		{
			name:    "tempo adjusted duration",
			inputMS: 10000, outputMS: 5000,
			plan:      Plan{Codec: CodecFLAC, TempoFactor: 2.0},
			outTimeUS: 2500000,
			wantPct:   50,
		},
		{
			name:    "segments total",
			inputMS: 10000, outputMS: 4000,
			plan:             Plan{Codec: CodecFLAC, ChannelLayout: "stereo", SampleRate: 48000},
			sourceDurationMS: 10000,
			segments:         segments,
			outTimeUS:        2000000,
			wantPct:          50,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			in := filepath.Join(dir, "in.mka")
			out := filepath.Join(dir, "out.mka")
			fake := newFakeTranscode(tc.inputMS, tc.outputMS, out)
			fake.streamLines = []transcodeLine{
				{"stdout", fmt.Sprintf("out_time_us=%d", tc.outTimeUS)},
				{"stdout", "progress=continue"},
			}
			var got []float64
			_, err := newProgressTranscoder(fake).Transcode(context.Background(), Request{
				Input:            in,
				Output:           out,
				Plan:             tc.plan,
				TrimMS:           tc.trimMS,
				SourceDurationMS: tc.sourceDurationMS,
				Segments:         tc.segments,
				OnProgress:       func(p float64) { got = append(got, p) },
			})
			if err != nil {
				t.Fatalf("Transcode: %v", err)
			}
			want := []float64{tc.wantPct}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("progress = %v, want %v", got, want)
			}
		})
	}
}

func TestTrimCopyProgressUsesCutMSDenominator(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mka")
	out := filepath.Join(dir, "out.mka")
	fake := newFakeTranscode(8000, 4000, out)
	fake.streamLines = []transcodeLine{
		{"stdout", "out_time=N/A"},
		{"stdout", "speed=N/A"},
		{"stdout", "total_size=N/A"},
		{"stdout", "progress=continue"},
		{"stdout", "out_time_us=1000000"},
		{"stdout", "progress=continue"},
		{"stdout", "out_time_us=2000000"},
		{"stdout", "progress=end"},
	}
	var got []float64
	res, err := newProgressTranscoder(fake).TrimCopy(context.Background(), TrimRequest{
		Input: in, Output: out, CutMS: 4000, LangISO2: "pl", Title: "Polish",
		OnProgress: func(p float64) { got = append(got, p) },
	})
	if err != nil {
		t.Fatalf("TrimCopy: %v", err)
	}
	if !res.Trimmed {
		t.Fatalf("result = %+v, want Trimmed", res)
	}
	want := []float64{25, 50}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("progress = %v, want %v", got, want)
	}
	if fake.streamCalls != 1 || fake.legacyEncodeCalls != 0 {
		t.Fatalf("stream/legacy encode calls = %d/%d, want 1/0", fake.streamCalls, fake.legacyEncodeCalls)
	}
	suffix := []string{"-progress", "pipe:1", "-stats_period", "1", "-nostats", "-loglevel", "error"}
	if len(fake.streamArgs) < len(suffix) || !reflect.DeepEqual(fake.streamArgs[len(fake.streamArgs)-len(suffix):], suffix) {
		t.Fatalf("streaming argv missing progress suffix: %v", fake.streamArgs)
	}
}

func TestTrimCopyNilOnProgressArgvUnchanged(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.mka")
	out := filepath.Join(dir, "out.mka")
	fake := newFakeTranscode(8000, 4000, out)
	res, err := newProgressTranscoder(fake).TrimCopy(context.Background(), TrimRequest{
		Input: in, Output: out, CutMS: 4000, LangISO2: "pl", Title: "Polish",
	})
	if err != nil {
		t.Fatalf("TrimCopy: %v", err)
	}
	if fake.streamCalls != 0 {
		t.Fatalf("streaming seam called %d times without OnProgress", fake.streamCalls)
	}
	if fake.legacyEncodeCalls != 1 {
		t.Fatalf("legacy encode calls = %d, want 1", fake.legacyEncodeCalls)
	}
	want := []string{
		"-hide_banner", "-nostdin", "-y",
		"-i", in,
		"-map", "0:a:0", "-vn", "-sn", "-dn",
		"-map_metadata", "0",
		"-metadata:s:a:0", "language=pl",
		"-metadata:s:a:0", "title=Polish",
		"-c", "copy",
		"-t", "4.000000",
		"-f", "matroska", out,
	}
	if !reflect.DeepEqual(fake.legacyArgs, want) {
		t.Fatalf("TrimCopy argv = %v, want %v", fake.legacyArgs, want)
	}
	if !reflect.DeepEqual(res.Command, append([]string{"/fake/ffmpeg"}, want...)) {
		t.Fatalf("Command = %v", res.Command)
	}
}

func TestInvokeProgressKeepsTheToolTail(t *testing.T) {
	out := strings.Join([]string{
		"Input #0, matroska,webm, from 'dub.mka':",
		"  Duration: 01:00:00.00, start: 0.000000, bitrate: 1536 kb/s",
		"  Stream #0:0(pol): Audio: pcm_s24le, 48000 Hz, 5.1(side), s32 (24 bit)",
		"Stream mapping:",
		"[aost#0:0/libopus] Task finished with error code: -22 (Invalid argument)",
		"Conversion failed!",
	}, "\n")
	tr := New(Dependencies{
		FFmpegPath: "/fake/ffmpeg",
		RunStreaming: func(context.Context, string, []string, progress.RunOptions) ([]byte, error) {
			return []byte(out), errors.New("exit status 234")
		},
	})
	err := tr.invokeProgress(context.Background(), "/fake/ffmpeg", []string{"-i", "dub.mka"}, func(float64) {}, 1000)
	if !errors.Is(err, ErrTool) {
		t.Fatalf("invokeProgress error = %v, want ErrTool", err)
	}
	for _, want := range []string{"Conversion failed!", "Invalid argument"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should carry %q", err, want)
		}
	}
	if strings.Contains(err.Error(), "Input #0") {
		t.Errorf("error %q should not lead with the banner", err)
	}
}

func TestInvokeProgressTimeout(t *testing.T) {
	tr := New(Dependencies{
		FFmpegPath: "/fake/ffmpeg",
		Timeout:    50 * time.Millisecond,
		RunStreaming: func(ctx context.Context, _ string, _ []string, _ progress.RunOptions) ([]byte, error) {
			<-ctx.Done()
			return []byte("partial"), ctx.Err()
		},
	})
	err := tr.invokeProgress(context.Background(), "/fake/ffmpeg", []string{"-i", "dub.mka"}, func(float64) {}, 1000)
	if !errors.Is(err, ErrTool) {
		t.Fatalf("invokeProgress error = %v, want ErrTool", err)
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("error %q should mention the timeout", err)
	}
}

func TestInvokeProgressTimeoutKillsChild(t *testing.T) {
	tr := New(Dependencies{FFmpegPath: "/bin/sh", Timeout: 100 * time.Millisecond})
	start := time.Now()
	err := tr.invokeProgress(context.Background(), "/bin/sh", []string{"-c", "exec sleep 5"}, func(float64) {}, 1000)
	if !errors.Is(err, ErrTool) {
		t.Fatalf("invokeProgress error = %v, want ErrTool", err)
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("error %q should mention the timeout", err)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timed-out child survived %s", elapsed)
	}
}
