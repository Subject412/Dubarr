package progress

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestRunSplitsCRLFAndFlushesPartialFinalLine(t *testing.T) {
	type line struct {
		stream string
		text   string
	}
	var mu sync.Mutex
	var got []line
	cb := func(stream, text string) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, line{stream, text})
	}

	script := `printf 'out1\rout2\r\nout3\npartial'; printf 'err1\nerr2\rpartialerr' >&2`
	out, err := Run(context.Background(), "sh", []string{"-c", script}, RunOptions{OnLine: cb})
	if err != nil {
		t.Fatalf("Run: %v (out=%q)", err, out)
	}
	for _, token := range []string{"out1", "out2", "out3", "partial", "err1", "err2", "partialerr"} {
		if !bytes.Contains(out, []byte(token)) {
			t.Errorf("combined output missing %q: %q", token, out)
		}
	}

	var stdout, stderr []string
	for _, l := range got {
		switch l.stream {
		case "stdout":
			stdout = append(stdout, l.text)
		case "stderr":
			stderr = append(stderr, l.text)
		default:
			t.Errorf("unexpected stream %q", l.stream)
		}
	}
	if strings.Join(stdout, "|") != "out1|out2|out3|partial" {
		t.Errorf("stdout lines = %q", stdout)
	}
	if strings.Join(stderr, "|") != "err1|err2|partialerr" {
		t.Errorf("stderr lines = %q", stderr)
	}
}

func TestRunCROnlyProgressLines(t *testing.T) {
	var lines []string
	script := `printf 'Progress: 2%%\rProgress: 50%%\rProgress: 99%%'`
	_, err := Run(context.Background(), "sh", []string{"-c", script}, RunOptions{
		OnLine: func(stream, line string) {
			if stream == "stdout" {
				lines = append(lines, line)
			}
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []string{"Progress: 2%", "Progress: 50%", "Progress: 99%"}
	if strings.Join(lines, "|") != strings.Join(want, "|") {
		t.Fatalf("lines = %q, want %q", lines, want)
	}
	var parsed []float64
	for _, l := range lines {
		if p, ok := ParseMKVExtractPercent(l); ok {
			parsed = append(parsed, p)
		}
	}
	if len(parsed) != 3 || parsed[0] != 2 || parsed[1] != 50 || parsed[2] != 99 {
		t.Fatalf("parsed = %v", parsed)
	}
}

func TestRunBothStreamsCarryProgressParsers(t *testing.T) {
	var stdoutLines, stderrLines []string
	script := `printf '#GUI#progress 10%%\nProgress: 20%%\n'; printf '#GUI#progress 30%%\nProgress: 40%%\n' >&2`
	_, err := Run(context.Background(), "sh", []string{"-c", script}, RunOptions{
		OnLine: func(stream, line string) {
			if stream == "stdout" {
				stdoutLines = append(stdoutLines, line)
			} else {
				stderrLines = append(stderrLines, line)
			}
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(stdoutLines) != 2 || len(stderrLines) != 2 {
		t.Fatalf("stdout=%q stderr=%q", stdoutLines, stderrLines)
	}
	if p, ok := ParseMKVMergePercent(stdoutLines[0]); !ok || p != 10 {
		t.Fatalf("stdout mkvmerge parse = %v %v", p, ok)
	}
	if p, ok := ParseMKVExtractPercent(stderrLines[1]); !ok || p != 40 {
		t.Fatalf("stderr extract parse = %v %v", p, ok)
	}
}

func TestRunBoundedLineAndNonUTF8(t *testing.T) {
	var lines []string
	long := strings.Repeat("a", 200000)
	script := `head -c 200000 /dev/zero | tr '\0' a; printf '\nafter\n'; printf '\377\376ok\n'`
	_, err := Run(context.Background(), "sh", []string{"-c", script}, RunOptions{
		OnLine: func(stream, line string) {
			if stream == "stdout" {
				lines = append(lines, line)
			}
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	foundAfter := false
	foundBinary := false
	for _, l := range lines {
		if len(l) > 64*1024 {
			t.Fatalf("unbounded line delivered with length %d", len(l))
		}
		if l == long {
			t.Fatal("oversized line should be bounded/ignored, not delivered whole")
		}
		if l == "after" {
			foundAfter = true
		}
		if strings.HasSuffix(l, "ok") && len(l) == 4 {
			foundBinary = true
		}
	}
	if !foundAfter {
		t.Fatalf("line after oversized line not delivered: %q", lines)
	}
	if !foundBinary {
		t.Fatalf("non-UTF8 line not delivered: %q", lines)
	}
}

func TestRunExitCode1Acceptance(t *testing.T) {
	args := []string{"-c", `echo warning: minor issue; exit 1`}

	out, err := Run(context.Background(), "sh", args, RunOptions{})
	if err == nil {
		t.Fatal("exit 1 without AcceptExitCode1 must fail")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("error = %v, want exit code 1", err)
	}
	if !bytes.Contains(out, []byte("warning: minor issue")) {
		t.Fatalf("captured output = %q", out)
	}

	accepted, err := Run(context.Background(), "sh", args, RunOptions{AcceptExitCode1: true})
	if err != nil {
		t.Fatalf("AcceptExitCode1 should accept exit 1 with output: %v", err)
	}
	if !bytes.Contains(accepted, []byte("warning: minor issue")) {
		t.Fatalf("accepted output = %q", accepted)
	}

	// Exit 1 with empty/whitespace output is not accepted.
	_, err = Run(context.Background(), "sh", []string{"-c", `printf '  \n'; exit 1`}, RunOptions{AcceptExitCode1: true})
	if err == nil {
		t.Fatal("exit 1 with blank output should still fail")
	}
}

func TestRunRealNonZeroErrorCapture(t *testing.T) {
	var stderr []string
	out, err := Run(context.Background(), "sh", []string{"-c", `echo 'boom happened' >&2; exit 3`}, RunOptions{
		OnLine: func(stream, line string) {
			if stream == "stderr" {
				stderr = append(stderr, line)
			}
		},
	})
	if err == nil {
		t.Fatal("exit 3 must return an error")
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 3 {
		t.Fatalf("error = %v, want exit code 3", err)
	}
	if !bytes.Contains(out, []byte("boom happened")) {
		t.Fatalf("combined output = %q", out)
	}
	if len(stderr) != 1 || stderr[0] != "boom happened" {
		t.Fatalf("stderr lines = %q", stderr)
	}

	// AcceptExitCode1 does not accept other non-zero codes.
	if _, err := Run(context.Background(), "sh", []string{"-c", `echo nope; exit 3`}, RunOptions{AcceptExitCode1: true}); err == nil {
		t.Fatal("exit 3 must still fail with AcceptExitCode1")
	}
}

func TestRunInFlightTimeoutKeepsPartialOutputAndDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	var lines []string
	out, err := Run(ctx, "sh", []string{"-c", `printf 'Progress: 5%%\r'; exec sleep 5`}, RunOptions{
		OnLine: func(stream, line string) {
			if stream == "stdout" {
				lines = append(lines, line)
			}
		},
	})
	if err == nil {
		t.Fatal("in-flight timeout must return an error")
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("error = %v, want context.DeadlineExceeded preserved", err)
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("ctx.Err() = %v, want DeadlineExceeded", ctx.Err())
	}
	if !bytes.Contains(out, []byte("Progress: 5%")) {
		t.Fatalf("partial output lost: %q", out)
	}
	if len(lines) != 1 || lines[0] != "Progress: 5%" {
		t.Fatalf("stdout lines = %q", lines)
	}
}

func TestRunNilCallbackAndCanceledContext(t *testing.T) {
	out, err := Run(context.Background(), "sh", []string{"-c", `echo hello`}, RunOptions{})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if string(out) != "hello\n" {
		t.Fatalf("out = %q", out)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Run(ctx, "sh", []string{"-c", `echo hi`}, RunOptions{}); err == nil {
		t.Fatal("canceled context must return an error")
	}
}
