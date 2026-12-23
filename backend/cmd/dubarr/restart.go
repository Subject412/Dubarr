package main

import (
	"context"
	"fmt"
	"os"
	"sync"
	"syscall"
)

// reexec replaces the current process image with the same executable, argv and
// environment. It is a package variable so tests can observe the hand-off
// without replacing the test binary itself.
var reexec = func(exe string, argv, env []string) error {
	return syscall.Exec(exe, argv, env)
}

// reexecSelf re-executes the running executable with the current arguments and
// environment, preserving flags such as --data-dir, --listen and --desktop.
func reexecSelf() error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("locate executable: %w", err)
	}
	return reexec(exe, os.Args, os.Environ())
}

// restartSignal carries a restart request from the HTTP endpoint to the serving
// lifecycle. The endpoint only requests; Serve's context cancellation does the
// shutdown and the main lifecycle goroutine performs the re-exec.
type restartSignal struct {
	mu        sync.Mutex
	requested bool
	cancel    context.CancelFunc
}

// request records that a restart was asked for and cancels the serving context
// when Serve has already bound it. A request that arrives before Serve binds is
// honoured by bind.
func (r *restartSignal) request() {
	r.mu.Lock()
	r.requested = true
	cancel := r.cancel
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// bind gives the signal the serving context's cancel function. If a restart
// was requested before Serve started, bind cancels immediately.
func (r *restartSignal) bind(cancel context.CancelFunc) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.cancel = cancel
	requested := r.requested
	r.mu.Unlock()
	if requested && cancel != nil {
		cancel()
	}
}

// Requested reports whether a restart has been requested.
func (r *restartSignal) Requested() bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.requested
}
