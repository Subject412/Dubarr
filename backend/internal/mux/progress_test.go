package mux

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/analyze"
	"github.com/Subject412/dubarr/backend/internal/progress"
)

type muxProgressLine struct {
	stream string
	text   string
}

type fakeMuxTool struct {
	tempPath      string
	lines         []muxProgressLine
	streamErr     error
	streamOut     []byte
	streamWaitCtx bool
	streamArgs    []string
	streamCalls   int
	acceptExitOne bool
	legacyErr     error
	legacyOut     []byte
	legacyArgs    []string
	legacyCalls   int
}

func muxHasArg(args []string, want string) bool {
	for _, arg := range args {
		if arg == want {
			return true
		}
	}
	return false
}

func muxFlagValue(args []string, flag string) (string, bool) {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == flag {
			return args[i+1], true
		}
	}
	return "", false
}

func (f *fakeMuxTool) probeJSON(path string) []byte {
	tracks := 1
	if path == f.tempPath {
		tracks = 2
	}
	parts := make([]string, tracks)
	for i := range parts {
		parts[i] = `{"codec_name":"pcm_s16le","codec_type":"audio","channels":2,"tags":{"language":"eng"}}`
	}
	return []byte(fmt.Sprintf(`{"streams":[%s],"format":{"duration":"6.000000"}}`, strings.Join(parts, ",")))
}

func (f *fakeMuxTool) run(_ context.Context, _ string, args ...string) ([]byte, error) {
	if muxHasArg(args, "-show_entries") {
		return f.probeJSON(args[len(args)-1]), nil
	}
	f.legacyCalls++
	f.legacyArgs = append([]string(nil), args...)
	if f.legacyErr != nil {
		return f.legacyOut, f.legacyErr
	}
	if path, ok := muxFlagValue(args, "-o"); ok {
		f.tempPath = path
		if err := os.WriteFile(path, []byte("muxed"), 0o644); err != nil {
			return nil, err
		}
	}
	return f.legacyOut, nil
}

func (f *fakeMuxTool) runStreaming(ctx context.Context, _ string, args []string, opts progress.RunOptions) ([]byte, error) {
	f.streamCalls++
	f.streamArgs = append([]string(nil), args...)
	f.acceptExitOne = opts.AcceptExitCode1
	if f.streamWaitCtx {
		<-ctx.Done()
		return f.streamOut, ctx.Err()
	}
	if opts.OnLine != nil {
		for _, l := range f.lines {
			opts.OnLine(l.stream, l.text)
		}
	}
	if f.streamErr != nil {
		return f.streamOut, f.streamErr
	}
	if path, ok := muxFlagValue(args, "-o"); ok {
		f.tempPath = path
		if err := os.WriteFile(path, []byte("muxed"), 0o644); err != nil {
			return nil, err
		}
	}
	return f.streamOut, nil
}

func newMuxProgressHarness(t *testing.T, fake *fakeMuxTool) (Job, *Muxer, string, string) {
	t.Helper()
	dir := t.TempDir()
	workDir := filepath.Join(dir, "work")
	const jobID = int64(7)
	jobDir := filepath.Join(workDir, "jobs", strconv.FormatInt(jobID, 10))
	if err := os.MkdirAll(jobDir, 0o755); err != nil {
		t.Fatalf("mkdir job dir: %v", err)
	}
	target := filepath.Join(dir, "film.mkv")
	if err := os.WriteFile(target, []byte("target bytes"), 0o644); err != nil {
		t.Fatalf("write target: %v", err)
	}
	audio := filepath.Join(jobDir, "audio.mka")
	if err := os.WriteFile(audio, []byte("audio bytes"), 0o644); err != nil {
		t.Fatalf("write audio: %v", err)
	}
	job := Job{
		ID:             jobID,
		WorkDir:        workDir,
		TargetPath:     target,
		TargetLangISO2: "pl",
		AudioPath:      audio,
		SyncOffsetMS:   -750,
		Force:          true,
		Report:         analyze.Report{Verdict: analyze.VerdictOK},
	}
	muxer := New(Dependencies{
		MKVMergePath: "mkvmerge",
		FfprobePath:  "ffprobe",
		Run:          fake.run,
		RunStreaming: fake.runStreaming,
	})
	return job, muxer, target, workDir
}

func TestMuxProgressUsesGUIModeAndParsesBothStreams(t *testing.T) {
	fake := &fakeMuxTool{lines: []muxProgressLine{
		{"stdout", "#GUI#progress 10%"},
		{"stderr", "#GUI#progress 25.5%"},
		{"stdout", "#GUI#warning something"},
		{"stdout", "#GUI#progress 20%"},
		{"stderr", "#GUI#progress 100%"},
		{"stdout", "#GUI#progress 50%"},
		{"stdout", "#GUI#progress 150%"},
		{"stderr", "#GUI#progress N/A"},
		{"stdout", "unrelated line"},
	}}
	job, muxer, target, workDir := newMuxProgressHarness(t, fake)
	var got []float64
	job.OnProgress = func(p float64) { got = append(got, p) }

	res, err := muxer.Mux(context.Background(), job)
	if err != nil {
		t.Fatalf("Mux: %v", err)
	}
	want := []float64{10, 25.5, 99}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("progress = %v, want %v", got, want)
	}
	if fake.streamCalls != 1 || fake.legacyCalls != 0 {
		t.Fatalf("stream/legacy mux calls = %d/%d, want 1/0", fake.streamCalls, fake.legacyCalls)
	}
	if !fake.acceptExitOne {
		t.Fatal("streaming mux must accept exit code 1 with warning output")
	}
	args := fake.streamArgs
	if len(args) != 13 || args[0] != "-o" || args[2] != "--gui-mode" {
		t.Fatalf("mkvmerge argv = %v, want -o <temp> --gui-mode ...", args)
	}
	if muxHasArg(args, "--quiet") {
		t.Fatalf("argv still carries --quiet: %v", args)
	}
	workCopy := filepath.Join(workDir, "jobs", "7", "target.mkv")
	wantArgs := []string{
		"-o", args[1],
		"--gui-mode",
		workCopy,
		"--language", "0:pl",
		"--track-name", "0:Polish",
		"--sync", "0:-750",
		"--default-track-flag", "0:no",
		args[len(args)-1],
	}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Fatalf("mkvmerge argv = %v, want %v", args, wantArgs)
	}
	if res.OutputPath != target {
		t.Fatalf("OutputPath = %q, want %q", res.OutputPath, target)
	}
	if !reflect.DeepEqual(res.Command, append([]string{"mkvmerge"}, args...)) {
		t.Fatalf("Command = %v", res.Command)
	}
}

func TestMuxNilProgressKeepsQuietArgv(t *testing.T) {
	fake := &fakeMuxTool{}
	job, muxer, target, workDir := newMuxProgressHarness(t, fake)
	res, err := muxer.Mux(context.Background(), job)
	if err != nil {
		t.Fatalf("Mux: %v", err)
	}
	if fake.streamCalls != 0 {
		t.Fatalf("streaming seam called %d times without OnProgress", fake.streamCalls)
	}
	if fake.legacyCalls != 1 {
		t.Fatalf("legacy mkvmerge calls = %d, want 1", fake.legacyCalls)
	}
	if len(fake.legacyArgs) != 13 || fake.legacyArgs[0] != "-o" || fake.legacyArgs[2] != "--quiet" {
		t.Fatalf("mkvmerge argv = %v, want -o <temp> --quiet ...", fake.legacyArgs)
	}
	if muxHasArg(fake.legacyArgs, "--gui-mode") {
		t.Fatalf("argv unexpectedly carries --gui-mode: %v", fake.legacyArgs)
	}
	workCopy := filepath.Join(workDir, "jobs", "7", "target.mkv")
	wantArgs := []string{
		"-o", fake.tempPath,
		"--quiet",
		workCopy,
		"--language", "0:pl",
		"--track-name", "0:Polish",
		"--sync", "0:-750",
		"--default-track-flag", "0:no",
		fake.legacyArgs[len(fake.legacyArgs)-1],
	}
	if !reflect.DeepEqual(fake.legacyArgs, wantArgs) {
		t.Fatalf("mkvmerge argv = %v, want %v", fake.legacyArgs, wantArgs)
	}
	if res.OutputPath != target {
		t.Fatalf("OutputPath = %q, want %q", res.OutputPath, target)
	}
	if !reflect.DeepEqual(res.Command, append([]string{"mkvmerge"}, fake.legacyArgs...)) {
		t.Fatalf("Command = %v", res.Command)
	}
}

func TestMuxProgressNoToolOutputStillSucceeds(t *testing.T) {
	fake := &fakeMuxTool{}
	job, muxer, target, _ := newMuxProgressHarness(t, fake)
	calls := 0
	job.OnProgress = func(float64) { calls++ }
	res, err := muxer.Mux(context.Background(), job)
	if err != nil {
		t.Fatalf("Mux without progress output: %v", err)
	}
	if calls != 0 {
		t.Fatalf("progress callbacks = %d, want 0", calls)
	}
	if res.OutputPath != target {
		t.Fatalf("OutputPath = %q, want %q", res.OutputPath, target)
	}
}

func TestMuxInvokeProgressWarningExitAccepted(t *testing.T) {
	m := New(Dependencies{MKVMergePath: "mkvmerge", FfprobePath: "ffprobe"})
	var got []float64
	script := `echo '#GUI#progress 50%'; echo '#GUI#warning minor issue'; exit 1`
	err := m.invokeProgress(context.Background(), "sh", []string{"-c", script}, func(p float64) {
		got = append(got, p)
	})
	if err != nil {
		t.Fatalf("exit 1 with warning output should succeed: %v", err)
	}
	if !reflect.DeepEqual(got, []float64{50}) {
		t.Fatalf("progress = %v, want [50]", got)
	}
	// Exit 1 with blank output is not a warning success.
	err = m.invokeProgress(context.Background(), "sh", []string{"-c", `printf '  \n'; exit 1`}, func(float64) {})
	if err == nil {
		t.Fatal("exit 1 with blank output must fail")
	}
	if !errors.Is(err, ErrTool) {
		t.Fatalf("error = %v, want ErrTool", err)
	}
}

func TestMuxInvokeProgressErrorKeepsToolTail(t *testing.T) {
	out := strings.Join([]string{
		"mkvmerge v104.0 ('A better way') 64-bit",
		"'in.mkv': Using the demultiplexer for the format 'Matroska'.",
		"mkvmerge: Error: 'audio.flac' cannot be read: No such file or directory",
	}, "\n")
	m := New(Dependencies{
		MKVMergePath: "mkvmerge",
		RunStreaming: func(context.Context, string, []string, progress.RunOptions) ([]byte, error) {
			return []byte(out), errors.New("exit status 2")
		},
	})
	err := m.invokeProgress(context.Background(), "mkvmerge", []string{"-o", "out.mkv"}, func(float64) {})
	if !errors.Is(err, ErrTool) {
		t.Fatalf("invokeProgress error = %v, want ErrTool", err)
	}
	if !strings.Contains(err.Error(), "cannot be read") {
		t.Errorf("error %q should carry the mkvmerge cause", err)
	}
	if strings.Contains(err.Error(), "mkvmerge v104.0") {
		t.Errorf("error %q should not lead with the banner", err)
	}
}

func TestMuxInvokeProgressTimeout(t *testing.T) {
	fake := &fakeMuxTool{streamWaitCtx: true}
	muxer := New(Dependencies{
		MKVMergePath: "mkvmerge",
		FfprobePath:  "ffprobe",
		Run:          fake.run,
		RunStreaming: fake.runStreaming,
		Timeout:      50 * time.Millisecond,
	})
	err := muxer.invokeProgress(context.Background(), "mkvmerge", []string{"-o", "out.mkv"}, func(float64) {})
	if !errors.Is(err, ErrTool) {
		t.Fatalf("invokeProgress error = %v, want ErrTool", err)
	}
	if !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("error %q should mention the timeout", err)
	}
}
