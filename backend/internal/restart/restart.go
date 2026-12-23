// Package restart exposes the admin-only endpoint that asks Dubarr to restart
// itself in place.
//
// Handlers are registered with RegisterRoutes(mux, deps) per AGENTS.md; the
// package never touches cmd/dubarr/main.go. Admin authorization is injected as a
// middleware so this package has no import dependency on internal/auth, and the
// active-sync-job count is injected as a callback so it has no import dependency
// on internal/store.
package restart

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
)

// Dependencies are the collaborators the restart endpoint needs.
type Dependencies struct {
	// RequireAdmin wraps the restart handler. When nil the route answers 503
	// rather than silently running unauthenticated.
	RequireAdmin func(http.Handler) http.Handler
	// ActiveSyncJobs reports how many non-terminal sync jobs exist. A non-zero
	// count refuses the restart so shutdown never interrupts an active job.
	ActiveSyncJobs func(context.Context) (int64, error)
	// Trigger requests the process restart. It must be a cheap, non-blocking
	// signal: shutdown runs on the main lifecycle goroutine after Serve returns.
	Trigger func()
}

// state is the restart request lifecycle. Its only values are idle and
// restarting.
type state string

const (
	stateIdle       state = "idle"
	stateRestarting state = "restarting"
)

// event is a request against the restart lifecycle.
type event string

const eventRequest event = "request"

// transitions is the single lifecycle table: request moves idle to restarting
// and is legal from no other state.
var transitions = map[state]map[event]state{
	stateIdle: {eventRequest: stateRestarting},
}

// transition returns the next state after ev and whether the move is legal.
// On an illegal move the state is returned unchanged so callers never act
// first and work out the status afterwards.
func transition(from state, ev event) (state, bool) {
	next, ok := transitions[from][ev]
	if !ok {
		return from, false
	}
	return next, true
}

// Service holds the restart endpoint's dependencies and request state.
type Service struct {
	requireAdmin   func(http.Handler) http.Handler
	activeSyncJobs func(context.Context) (int64, error)
	trigger        func()

	mu    sync.Mutex
	state state
}

// New resolves the dependencies into a Service whose lifecycle starts idle.
func New(deps Dependencies) *Service {
	return &Service{
		requireAdmin:   deps.RequireAdmin,
		activeSyncJobs: deps.ActiveSyncJobs,
		trigger:        deps.Trigger,
		state:          stateIdle,
	}
}

// RegisterRoutes mounts POST /api/system/restart on mux and returns the service.
func RegisterRoutes(mux *http.ServeMux, deps Dependencies) *Service {
	svc := New(deps)
	admin := func(h http.HandlerFunc) http.Handler {
		if svc.requireAdmin == nil {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				writeError(w, http.StatusServiceUnavailable, "authorization is not configured")
			})
		}
		return svc.requireAdmin(h)
	}
	mux.Handle("POST /api/system/restart", admin(svc.handleRestart))
	return svc
}

// handleRestart acknowledges an allowed restart and then signals the lifecycle
// to shut down and re-exec. The 202 response is written and flushed before the
// trigger runs so the client receives the acknowledgement before the serving
// context is cancelled.
func (s *Service) handleRestart(w http.ResponseWriter, r *http.Request) {
	if s.trigger == nil || s.activeSyncJobs == nil {
		writeError(w, http.StatusServiceUnavailable, "restart is not available")
		return
	}

	s.mu.Lock()
	next, ok := transition(s.state, eventRequest)
	if !ok {
		s.mu.Unlock()
		writeError(w, http.StatusConflict, "a restart is already in progress")
		return
	}
	active, err := s.activeSyncJobs(r.Context())
	if err != nil {
		s.mu.Unlock()
		writeError(w, http.StatusInternalServerError, "could not check for active sync jobs")
		return
	}
	if active > 0 {
		s.mu.Unlock()
		writeError(w, http.StatusConflict,
			"cannot restart while a sync job is active; finish or cancel it first")
		return
	}
	s.state = next
	s.mu.Unlock()

	w.Header().Set("Connection", "close")
	writeJSON(w, http.StatusAccepted, map[string]bool{"restarting": true})
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	s.trigger()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	payload, err := json.Marshal(v)
	if err != nil {
		slog.Error("restart: could not encode JSON response", "status", status, "error", err)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"could not encode response"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
