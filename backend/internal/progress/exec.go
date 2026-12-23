package progress

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
)

const (
	streamStdout = "stdout"
	streamStderr = "stderr"

	// maxLineBytes bounds one line retained for OnLine callbacks; longer lines
	// are dropped up to their delimiter.
	maxLineBytes = 64 * 1024
)

// RunOptions controls Run.
type RunOptions struct {
	// OnLine receives every non-empty complete line from "stdout" or "stderr".
	// It is called with the two streams serialised.
	OnLine func(stream, line string)
	// AcceptExitCode1 treats exit code 1 with non-empty trimmed combined output
	// as success (mkvmerge's non-fatal warning exit).
	AcceptExitCode1 bool
}

// Run executes name with args, capturing stdout and stderr separately for line
// callbacks and also into one combined buffer returned to the caller. Each
// stream is split on \r and \n (CRLF is not doubled, CR-only progress works,
// trailing partial lines are flushed at EOF) with a bounded line length.
func Run(ctx context.Context, name string, args []string, opts RunOptions) ([]byte, error) {
	capture := &runCapture{onLine: opts.OnLine}
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdout = &streamWriter{capture: capture, stream: streamStdout}
	cmd.Stderr = &streamWriter{capture: capture, stream: streamStderr}

	err := cmd.Run()
	capture.flush()
	out := capture.bytes()

	if err == nil {
		return out, nil
	}
	if opts.AcceptExitCode1 {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && len(bytes.TrimSpace(out)) > 0 {
			return out, nil
		}
	}
	if ctxErr := ctx.Err(); ctxErr != nil && !errors.Is(err, ctxErr) {
		err = fmt.Errorf("%w: %v", ctxErr, err)
	}
	return out, err
}

type lineBuffer struct {
	buf      []byte
	overflow bool
	sawCR    bool
}

type runCapture struct {
	mu       sync.Mutex
	combined bytes.Buffer
	stdout   lineBuffer
	stderr   lineBuffer
	onLine   func(stream, line string)
}

type streamWriter struct {
	capture *runCapture
	stream  string
}

func (w *streamWriter) Write(p []byte) (int, error) {
	c := w.capture
	c.mu.Lock()
	defer c.mu.Unlock()
	c.combined.Write(p)
	lb := c.bufferFor(w.stream)
	for _, b := range p {
		switch b {
		case '\r':
			c.emit(w.stream, lb)
			lb.sawCR = true
		case '\n':
			if lb.sawCR {
				lb.sawCR = false
				continue
			}
			c.emit(w.stream, lb)
		default:
			lb.sawCR = false
			if lb.overflow {
				continue
			}
			if len(lb.buf) >= maxLineBytes {
				lb.overflow = true
				lb.buf = nil
				continue
			}
			lb.buf = append(lb.buf, b)
		}
	}
	return len(p), nil
}

func (c *runCapture) bufferFor(stream string) *lineBuffer {
	if stream == streamStderr {
		return &c.stderr
	}
	return &c.stdout
}

func (c *runCapture) emit(stream string, lb *lineBuffer) {
	overflow := lb.overflow
	line := string(lb.buf)
	lb.buf = lb.buf[:0]
	lb.overflow = false
	lb.sawCR = false
	if overflow || line == "" {
		return
	}
	if c.onLine != nil {
		c.onLine(stream, line)
	}
}

func (c *runCapture) flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.emit(streamStdout, &c.stdout)
	c.emit(streamStderr, &c.stderr)
}

func (c *runCapture) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]byte, c.combined.Len())
	copy(out, c.combined.Bytes())
	return out
}
