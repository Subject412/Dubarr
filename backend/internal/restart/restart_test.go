package restart

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func passthroughAdmin(next http.Handler) http.Handler { return next }

func TestTransitionTable(t *testing.T) {
	// Every legal move in the lifecycle table.
	legal := 0
	for from, moves := range transitions {
		for ev, want := range moves {
			legal++
			got, ok := transition(from, ev)
			if !ok || got != want {
				t.Errorf("transition(%q, %q) = (%q, %v), want (%q, true)", from, ev, got, ok, want)
			}
		}
	}
	if legal != 1 {
		t.Fatalf("transition table has %d legal moves, want 1", legal)
	}

	// A sample of illegal moves, including unknown states/events.
	illegal := []struct {
		name string
		from state
		ev   event
	}{
		{"restarting request", stateRestarting, eventRequest},
		{"unknown state request", state("bogus"), eventRequest},
		{"unknown event idle", stateIdle, event("bogus")},
		{"unknown state and event", state("bogus"), event("bogus")},
	}
	for _, tc := range illegal {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := transition(tc.from, tc.ev)
			if ok {
				t.Errorf("transition(%q, %q) accepted, want refused", tc.from, tc.ev)
			}
			if got != tc.from {
				t.Errorf("transition(%q, %q) returned state %q, want unchanged %q",
					tc.from, tc.ev, got, tc.from)
			}
		})
	}
}

func serveRestart(mux *http.ServeMux, header http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/system/restart", nil)
	for k, values := range header {
		for _, v := range values {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func TestRestartSuccessFlushesBeforeTrigger(t *testing.T) {
	var (
		rec          *httptest.ResponseRecorder
		triggerCalls int
		flushed      bool
		bodyAtCall   string
		statusAtCall int
	)
	mux := http.NewServeMux()
	svc := RegisterRoutes(mux, Dependencies{
		RequireAdmin: passthroughAdmin,
		ActiveSyncJobs: func(context.Context) (int64, error) {
			return 0, nil
		},
		Trigger: func() {
			triggerCalls++
			flushed = rec.Flushed
			bodyAtCall = rec.Body.String()
			statusAtCall = rec.Code
		},
	})
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/system/restart", nil))

	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); body != `{"restarting":true}` {
		t.Errorf("body = %q, want %q", body, `{"restarting":true}`)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Errorf("Content-Type = %q, want application/json; charset=utf-8", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	if got := rec.Header().Get("Connection"); got != "close" {
		t.Errorf("Connection = %q, want close", got)
	}
	if triggerCalls != 1 {
		t.Errorf("trigger calls = %d, want 1", triggerCalls)
	}
	if !flushed {
		t.Error("response was not flushed before trigger ran")
	}
	if statusAtCall != http.StatusAccepted || bodyAtCall != `{"restarting":true}` {
		t.Errorf("at trigger time response was status %d body %q, want 202 with ack body",
			statusAtCall, bodyAtCall)
	}

	svc.mu.Lock()
	gotState := svc.state
	svc.mu.Unlock()
	if gotState != stateRestarting {
		t.Errorf("state = %q, want %q", gotState, stateRestarting)
	}
}

func TestRestartRefusesActiveSyncJob(t *testing.T) {
	var active int64 = 1
	var triggerCalls int
	mux := http.NewServeMux()
	svc := RegisterRoutes(mux, Dependencies{
		RequireAdmin: passthroughAdmin,
		ActiveSyncJobs: func(context.Context) (int64, error) {
			return active, nil
		},
		Trigger: func() { triggerCalls++ },
	})

	rec := serveRestart(mux, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	want := `{"error":"cannot restart while a sync job is active; finish or cancel it first"}`
	if rec.Body.String() != want {
		t.Errorf("body = %q, want %q", rec.Body.String(), want)
	}
	if triggerCalls != 0 {
		t.Errorf("trigger calls = %d, want 0", triggerCalls)
	}
	svc.mu.Lock()
	gotState := svc.state
	svc.mu.Unlock()
	if gotState != stateIdle {
		t.Fatalf("state = %q, want %q after refusal", gotState, stateIdle)
	}

	// Once the active job is gone a retry succeeds.
	active = 0
	rec = serveRestart(mux, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("retry status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	if triggerCalls != 1 {
		t.Errorf("trigger calls after retry = %d, want 1", triggerCalls)
	}
}

func TestRestartQueryErrorReturns500AndStaysIdle(t *testing.T) {
	fail := true
	var triggerCalls int
	mux := http.NewServeMux()
	svc := RegisterRoutes(mux, Dependencies{
		RequireAdmin: passthroughAdmin,
		ActiveSyncJobs: func(context.Context) (int64, error) {
			if fail {
				return 0, errors.New("database unavailable")
			}
			return 0, nil
		},
		Trigger: func() { triggerCalls++ },
	})

	rec := serveRestart(mux, nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500: %s", rec.Code, rec.Body.String())
	}
	want := `{"error":"could not check for active sync jobs"}`
	if rec.Body.String() != want {
		t.Errorf("body = %q, want %q", rec.Body.String(), want)
	}
	if triggerCalls != 0 {
		t.Errorf("trigger calls = %d, want 0", triggerCalls)
	}
	svc.mu.Lock()
	gotState := svc.state
	svc.mu.Unlock()
	if gotState != stateIdle {
		t.Fatalf("state = %q, want %q after query error", gotState, stateIdle)
	}

	fail = false
	rec = serveRestart(mux, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("retry status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	if triggerCalls != 1 {
		t.Errorf("trigger calls after retry = %d, want 1", triggerCalls)
	}
}

func TestRestartDuplicateReturns409(t *testing.T) {
	var activeCalls, triggerCalls int
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{
		RequireAdmin: passthroughAdmin,
		ActiveSyncJobs: func(context.Context) (int64, error) {
			activeCalls++
			return 0, nil
		},
		Trigger: func() { triggerCalls++ },
	})

	if rec := serveRestart(mux, nil); rec.Code != http.StatusAccepted {
		t.Fatalf("first status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	rec := serveRestart(mux, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("second status = %d, want 409: %s", rec.Code, rec.Body.String())
	}
	want := `{"error":"a restart is already in progress"}`
	if rec.Body.String() != want {
		t.Errorf("second body = %q, want %q", rec.Body.String(), want)
	}
	if triggerCalls != 1 {
		t.Errorf("trigger calls = %d, want 1", triggerCalls)
	}
	if activeCalls != 1 {
		t.Errorf("active-job queries = %d, want 1 (duplicate checked before query)", activeCalls)
	}
}

func TestRestartUnavailableWithoutAuthMiddleware(t *testing.T) {
	var activeCalls, triggerCalls int
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{
		ActiveSyncJobs: func(context.Context) (int64, error) {
			activeCalls++
			return 0, nil
		},
		Trigger: func() { triggerCalls++ },
	})

	rec := serveRestart(mux, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
	want := `{"error":"authorization is not configured"}`
	if rec.Body.String() != want {
		t.Errorf("body = %q, want %q", rec.Body.String(), want)
	}
	if activeCalls != 0 || triggerCalls != 0 {
		t.Errorf("activeCalls = %d, triggerCalls = %d, want both 0", activeCalls, triggerCalls)
	}
}

func TestRestartUnavailableWithoutTrigger(t *testing.T) {
	var activeCalls int
	mux := http.NewServeMux()
	svc := RegisterRoutes(mux, Dependencies{
		RequireAdmin: passthroughAdmin,
		ActiveSyncJobs: func(context.Context) (int64, error) {
			activeCalls++
			return 0, nil
		},
	})

	rec := serveRestart(mux, nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503: %s", rec.Code, rec.Body.String())
	}
	want := `{"error":"restart is not available"}`
	if rec.Body.String() != want {
		t.Errorf("body = %q, want %q", rec.Body.String(), want)
	}
	if activeCalls != 0 {
		t.Errorf("active-job queries = %d, want 0", activeCalls)
	}
	svc.mu.Lock()
	gotState := svc.state
	svc.mu.Unlock()
	if gotState != stateIdle {
		t.Errorf("state = %q, want %q", gotState, stateIdle)
	}
}

func TestRestartEnforcesRequireAdminWrapper(t *testing.T) {
	requireAdmin := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.Header.Get("X-Role") {
			case "":
				w.WriteHeader(http.StatusUnauthorized)
			case "user":
				w.WriteHeader(http.StatusForbidden)
			case "admin":
				next.ServeHTTP(w, r)
			default:
				w.WriteHeader(http.StatusForbidden)
			}
		})
	}
	var activeCalls, triggerCalls int
	mux := http.NewServeMux()
	RegisterRoutes(mux, Dependencies{
		RequireAdmin: requireAdmin,
		ActiveSyncJobs: func(context.Context) (int64, error) {
			activeCalls++
			return 0, nil
		},
		Trigger: func() { triggerCalls++ },
	})

	cases := []struct {
		name   string
		header http.Header
		want   int
	}{
		{"unauthenticated", nil, http.StatusUnauthorized},
		{"non-admin", http.Header{"X-Role": {"user"}}, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serveRestart(mux, tc.header)
			if rec.Code != tc.want {
				t.Errorf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
	if activeCalls != 0 || triggerCalls != 0 {
		t.Errorf("rejected requests reached handler: activeCalls = %d, triggerCalls = %d",
			activeCalls, triggerCalls)
	}

	rec := serveRestart(mux, http.Header{"X-Role": {"admin"}})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("admin status = %d, want 202: %s", rec.Code, rec.Body.String())
	}
	if activeCalls != 1 || triggerCalls != 1 {
		t.Errorf("admin activeCalls = %d, triggerCalls = %d, want 1 each", activeCalls, triggerCalls)
	}
}
