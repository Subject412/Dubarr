package arr_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/arrgate"
)

// gateFakeClock is a deterministic arrgate.Clock seam for the client tests. It
// mirrors the gate's own test clock: timers only fire when the test advances
// time, so pacing assertions never depend on wall-clock sleeps.
type gateFakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*gateFakeTimer
}

func newGateFakeClock() *gateFakeClock {
	return &gateFakeClock{now: time.Unix(1_700_000_000, 0).UTC()}
}

func (c *gateFakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *gateFakeClock) NewTimer(d time.Duration) arrgate.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	ft := &gateFakeTimer{clock: c, deadline: c.now.Add(d), ch: make(chan time.Time, 1)}
	if d <= 0 {
		ft.fired = true
		ft.ch <- c.now
		return ft
	}
	c.timers = append(c.timers, ft)
	return ft
}

func (c *gateFakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	now := c.now
	for _, t := range c.timers {
		if t.stopped || t.fired || t.deadline.After(now) {
			continue
		}
		t.fired = true
		t.ch <- t.deadline
	}
	active := c.timers[:0]
	for _, t := range c.timers {
		if !t.fired && !t.stopped {
			active = append(active, t)
		}
	}
	c.timers = active
}

func (c *gateFakeClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, t := range c.timers {
		if !t.stopped && !t.fired {
			n++
		}
	}
	return n
}

func (c *gateFakeClock) nextPendingDeadline() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var earliest time.Time
	found := false
	for _, t := range c.timers {
		if t.stopped || t.fired {
			continue
		}
		if !found || t.deadline.Before(earliest) {
			earliest = t.deadline
			found = true
		}
	}
	return earliest, found
}

type gateFakeTimer struct {
	clock    *gateFakeClock
	deadline time.Time
	ch       chan time.Time
	stopped  bool
	fired    bool
}

func (t *gateFakeTimer) C() <-chan time.Time { return t.ch }

func (t *gateFakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.fired || t.stopped {
		return false
	}
	t.stopped = true
	return true
}

func newClientTestGate(t *testing.T, mutate func(*arrgate.Config)) (*arrgate.Gate, *gateFakeClock) {
	t.Helper()
	clk := newGateFakeClock()
	cfg := arrgate.DefaultConfig()
	cfg.Clock = clk
	if mutate != nil {
		mutate(&cfg)
	}
	return arrgate.New(cfg), clk
}

func waitForClientGate(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestClientUsesGateForNormalRequests(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()

	gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
		cfg.NormalBurst = 1
		cfg.NormalRate = 0.001
	})
	c, err := arr.NewRadarrClient(srv.URL, "test-key", time.Second, arr.WithGate(gate))
	if err != nil {
		t.Fatalf("NewRadarrClient: %v", err)
	}

	if _, err := c.Tags(context.Background()); err != nil {
		t.Fatalf("first Tags: %v", err)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("requests after first call = %d, want 1", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := c.Tags(ctx)
		done <- err
	}()

	waitForClientGate(t, "second request queued in the gate", func() bool { return clk.pending() > 0 })
	if got := hits.Load(); got != 1 {
		t.Fatalf("second request reached the instance before the gate allowed it (requests = %d)", got)
	}

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, arr.ErrNetwork) {
			t.Errorf("queued request error = %v, want ErrNetwork", err)
		}
		if !errors.Is(err, context.Canceled) {
			t.Errorf("queued request error = %v, want context.Canceled preserved", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled gate waiter did not return")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("requests after cancellation = %d, want 1", got)
	}
}

func TestClientRetriesGETOn429HonouringRetryAfterAndNotPOST(t *testing.T) {
	t.Run("get honours retry-after delta seconds", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 5
			cfg.NormalRate = 100
			cfg.FailureBasePause = 10 * time.Second
		})
		var mu sync.Mutex
		attempts := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			attempts++
			n := attempts
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				w.Header().Set("Retry-After", "3")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`[]`))
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := c.Tags(context.Background())
			done <- err
		}()

		waitForClientGate(t, "retry pause timer", func() bool { return clk.pending() > 0 })
		mu.Lock()
		gotAttempts := attempts
		mu.Unlock()
		if gotAttempts != 1 {
			t.Fatalf("attempts before the pause elapsed = %d, want 1", gotAttempts)
		}
		deadline, ok := clk.nextPendingDeadline()
		if !ok {
			t.Fatal("no pending gate timer")
		}
		if pause := deadline.Sub(clk.Now()); pause != 3*time.Second {
			t.Fatalf("gate pause = %v, want Retry-After 3s", pause)
		}

		clk.Advance(3 * time.Second)
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("Tags after retry: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("GET was not retried after the Retry-After pause")
		}
		mu.Lock()
		defer mu.Unlock()
		if attempts != 2 {
			t.Fatalf("GET attempts = %d, want 2", attempts)
		}
	})

	t.Run("get honours retry-after http date", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 5
			cfg.NormalRate = 100
			cfg.FailureBasePause = 20 * time.Minute
			cfg.RetryAfterCap = 20 * time.Minute
		})
		var mu sync.Mutex
		attempts := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			mu.Lock()
			attempts++
			n := attempts
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				// A wide 10-minute margin keeps the HTTP-date assertion robust
				// against scheduling stalls between the handler and parse.
				w.Header().Set("Retry-After", time.Now().Add(10*time.Minute).UTC().Format(http.TimeFormat))
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`[]`))
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := c.Tags(context.Background())
			done <- err
		}()

		waitForClientGate(t, "http-date retry pause timer", func() bool { return clk.pending() > 0 })
		mu.Lock()
		gotAttempts := attempts
		mu.Unlock()
		if gotAttempts != 1 {
			t.Fatalf("attempts before the pause elapsed = %d, want 1", gotAttempts)
		}
		deadline, ok := clk.nextPendingDeadline()
		if !ok {
			t.Fatal("no pending gate timer")
		}
		pause := deadline.Sub(clk.Now())
		if pause <= 5*time.Minute || pause > 10*time.Minute {
			t.Fatalf("gate pause = %v, want the parsed ~10m HTTP-date (not the 20m exponential pause)", pause)
		}

		clk.Advance(10 * time.Minute)
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("Tags after retry: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("GET was not retried after the HTTP-date Retry-After pause")
		}
		mu.Lock()
		defer mu.Unlock()
		if attempts != 2 {
			t.Fatalf("GET attempts = %d, want 2", attempts)
		}
	})

	t.Run("get exhaustion returns the real 429 status error", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 5
			cfg.NormalRate = 100
			cfg.FailureBasePause = time.Second
			cfg.FailureMaxPause = 30 * time.Second
		})
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := c.Tags(context.Background())
			done <- err
		}()

		for want := int32(1); want <= 3; want++ {
			waitForClientGate(t, fmt.Sprintf("attempt %d", want), func() bool { return hits.Load() == want })
			if want < 3 {
				waitForClientGate(t, fmt.Sprintf("backoff before attempt %d", want+1), func() bool { return clk.pending() > 0 })
				clk.Advance(time.Minute)
			}
		}

		select {
		case err := <-done:
			var statusErr *arr.StatusError
			if !errors.As(err, &statusErr) || statusErr.Code != http.StatusTooManyRequests {
				t.Fatalf("Tags error = %v, want *StatusError 429 after exhaustion", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("GET did not return after retry exhaustion")
		}
		if got := hits.Load(); got != 3 {
			t.Fatalf("GET attempts = %d, want 3 total", got)
		}
	})

	t.Run("post is not retried but still pauses the instance", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 5
			cfg.NormalRate = 100
		})
		var postHits, getHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodPost {
				postHits.Add(1)
				w.Header().Set("Retry-After", "2")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			getHits.Add(1)
			_, _ = w.Write([]byte(`[]`))
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		err = c.RescanMovie(context.Background(), 7)
		var statusErr *arr.StatusError
		if !errors.As(err, &statusErr) || statusErr.Code != http.StatusTooManyRequests {
			t.Fatalf("RescanMovie error = %v, want *StatusError 429", err)
		}
		if got := postHits.Load(); got != 1 {
			t.Fatalf("POST attempts = %d, want exactly 1 (never auto-retried)", got)
		}

		done := make(chan error, 1)
		go func() {
			_, err := c.Tags(context.Background())
			done <- err
		}()
		waitForClientGate(t, "post pause timer", func() bool { return clk.pending() > 0 })
		if got := getHits.Load(); got != 0 {
			t.Fatalf("GET reached the instance while the POST 429 pause was active (requests = %d)", got)
		}
		clk.Advance(2 * time.Second)
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("Tags after POST pause: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("GET was not dispatched after the POST Retry-After pause")
		}
		if got := getHits.Load(); got != 1 {
			t.Fatalf("GET attempts = %d, want 1", got)
		}
	})

	t.Run("non-429 4xx is not retried and clears the failure streak", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 10
			cfg.NormalRate = 100
			cfg.FailureBasePause = time.Second
			cfg.FailureMaxPause = 30 * time.Second
		})
		var hits atomic.Int32
		statuses := []int{
			http.StatusServiceUnavailable,
			http.StatusBadRequest,
			http.StatusServiceUnavailable,
			http.StatusOK,
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := int(hits.Add(1))
			status := http.StatusInternalServerError
			if n <= len(statuses) {
				status = statuses[n-1]
			}
			w.Header().Set("Content-Type", "application/json")
			if status == http.StatusOK {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			w.WriteHeader(status)
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}

		// First call: 503 retried once, then a 400 is returned without retry.
		done := make(chan error, 1)
		go func() {
			_, err := c.Tags(context.Background())
			done <- err
		}()
		waitForClientGate(t, "first 503 attempt", func() bool { return hits.Load() == 1 })
		waitForClientGate(t, "pause after first 503", func() bool { return clk.pending() > 0 })
		deadline, ok := clk.nextPendingDeadline()
		if !ok {
			t.Fatal("no pending gate timer after 503")
		}
		if pause := deadline.Sub(clk.Now()); pause != time.Second {
			t.Fatalf("first 503 pause = %v, want FailureBasePause 1s", pause)
		}
		clk.Advance(time.Second)
		select {
		case err := <-done:
			var statusErr *arr.StatusError
			if !errors.As(err, &statusErr) || statusErr.Code != http.StatusBadRequest {
				t.Fatalf("Tags error = %v, want *StatusError 400", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("GET did not return after the 400 response")
		}
		if got := hits.Load(); got != 2 {
			t.Fatalf("GET attempts after 400 = %d, want 2 (503 retried once, 400 not retried)", got)
		}
		if pending := clk.pending(); pending != 0 {
			t.Fatalf("400 left %d pending gate timer(s), want 0", pending)
		}

		// A later 503 must use the base pause again: the 400 cleared the streak.
		done2 := make(chan error, 1)
		go func() {
			_, err := c.Tags(context.Background())
			done2 <- err
		}()
		waitForClientGate(t, "second 503 attempt", func() bool { return hits.Load() == 3 })
		waitForClientGate(t, "pause after second 503", func() bool { return clk.pending() > 0 })
		deadline, ok = clk.nextPendingDeadline()
		if !ok {
			t.Fatal("no pending gate timer after second 503")
		}
		if pause := deadline.Sub(clk.Now()); pause != time.Second {
			t.Fatalf("pause after 400 = %v, want base 1s (failure streak cleared)", pause)
		}
		clk.Advance(time.Second)
		select {
		case err := <-done2:
			if err != nil {
				t.Fatalf("Tags after second 503 retry: %v", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("GET was not retried after the second 503 pause")
		}
		if got := hits.Load(); got != 4 {
			t.Fatalf("GET attempts after final success = %d, want 4", got)
		}
	})

	t.Run("ctx cancellation during retry pause stops retrying", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 5
			cfg.NormalRate = 100
			cfg.FailureBasePause = 5 * time.Second
		})
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			_, err := c.Tags(ctx)
			done <- err
		}()
		waitForClientGate(t, "first 500 attempt", func() bool { return hits.Load() == 1 })
		waitForClientGate(t, "retry pause timer", func() bool { return clk.pending() > 0 })
		cancel()
		select {
		case err := <-done:
			if !errors.Is(err, arr.ErrNetwork) {
				t.Errorf("cancelled retry error = %v, want ErrNetwork", err)
			}
			if !errors.Is(err, context.Canceled) {
				t.Errorf("cancelled retry error = %v, want context.Canceled preserved", err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("cancelled retry waiter did not return")
		}
		if got := hits.Load(); got != 1 {
			t.Fatalf("requests after cancellation = %d, want 1", got)
		}
		if pending := clk.pending(); pending != 0 {
			t.Fatalf("cancelled waiter left %d pending gate timer(s), want 0", pending)
		}
	})

	t.Run("absent invalid or negative retry-after falls back to exponential pause", func(t *testing.T) {
		cases := []struct {
			name    string
			header  string
			present bool
		}{
			{name: "absent"},
			{name: "invalid", header: "soon", present: true},
			{name: "negative", header: "-5", present: true},
			{name: "zero", header: "0", present: true},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
					cfg.NormalBurst = 5
					cfg.NormalRate = 100
					cfg.FailureBasePause = 10 * time.Second
				})
				var hits atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					n := hits.Add(1)
					w.Header().Set("Content-Type", "application/json")
					if n == 1 {
						if tc.present {
							w.Header().Set("Retry-After", tc.header)
						}
						w.WriteHeader(http.StatusTooManyRequests)
						return
					}
					_, _ = w.Write([]byte(`[]`))
				}))
				defer srv.Close()

				c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
				if err != nil {
					t.Fatalf("NewRadarrClient: %v", err)
				}
				done := make(chan error, 1)
				go func() {
					_, err := c.Tags(context.Background())
					done <- err
				}()
				waitForClientGate(t, "first 429 attempt", func() bool { return hits.Load() == 1 })
				waitForClientGate(t, "fallback pause timer", func() bool { return clk.pending() > 0 })
				deadline, ok := clk.nextPendingDeadline()
				if !ok {
					t.Fatal("no pending gate timer")
				}
				if pause := deadline.Sub(clk.Now()); pause != 10*time.Second {
					t.Fatalf("fallback pause = %v, want FailureBasePause 10s", pause)
				}
				clk.Advance(10 * time.Second)
				select {
				case err := <-done:
					if err != nil {
						t.Fatalf("Tags after retry: %v", err)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("GET was not retried after the exponential pause")
				}
				if got := hits.Load(); got != 2 {
					t.Fatalf("GET attempts = %d, want 2", got)
				}
			})
		}
	})

	t.Run("huge retry-after delta seconds clamps to the gate cap", func(t *testing.T) {
		headers := []string{
			"18446744074",
			"999999999999999999999999999999",
		}
		for _, header := range headers {
			t.Run(header, func(t *testing.T) {
				gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
					cfg.NormalBurst = 5
					cfg.NormalRate = 100
					cfg.FailureBasePause = 10 * time.Second
					cfg.RetryAfterCap = 5 * time.Minute
				})
				var hits atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					n := hits.Add(1)
					w.Header().Set("Content-Type", "application/json")
					if n == 1 {
						w.Header().Set("Retry-After", header)
						w.WriteHeader(http.StatusTooManyRequests)
						return
					}
					_, _ = w.Write([]byte(`[]`))
				}))
				defer srv.Close()

				c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
				if err != nil {
					t.Fatalf("NewRadarrClient: %v", err)
				}
				done := make(chan error, 1)
				go func() {
					_, err := c.Tags(context.Background())
					done <- err
				}()
				waitForClientGate(t, "first 429 attempt", func() bool { return hits.Load() == 1 })
				waitForClientGate(t, "capped pause timer", func() bool { return clk.pending() > 0 })
				deadline, ok := clk.nextPendingDeadline()
				if !ok {
					t.Fatal("no pending gate timer")
				}
				if pause := deadline.Sub(clk.Now()); pause != 5*time.Minute {
					t.Fatalf("capped pause = %v, want RetryAfterCap 5m", pause)
				}
				clk.Advance(5 * time.Minute)
				select {
				case err := <-done:
					if err != nil {
						t.Fatalf("Tags after retry: %v", err)
					}
				case <-time.After(2 * time.Second):
					t.Fatal("GET was not retried after the capped pause")
				}
				if got := hits.Load(); got != 2 {
					t.Fatalf("GET attempts = %d, want 2", got)
				}
			})
		}
	})
}

func TestClientLookupUsesLookupBucketAndCacheHitSkipsHTTP(t *testing.T) {
	t.Run("radarr lookup bucket and cache", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 1
			cfg.NormalRate = 1.0 / 60.0
			cfg.LookupBurst = 1
			cfg.LookupRate = 1.0 / 6.0
		})
		var lookupHits, tagHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/api/v3/movie/lookup":
				lookupHits.Add(1)
				_, _ = w.Write([]byte(`[{"id":42,"title":"Shrek","year":2001,"tmdbId":808,"imdbId":"tt0126029"}]`))
			case "/api/v3/tag":
				tagHits.Add(1)
				_, _ = w.Write([]byte(`[]`))
			default:
				http.NotFound(w, r)
			}
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		got, err := c.Lookup(ctx, "Shrek")
		if err != nil {
			t.Fatalf("first Lookup: %v", err)
		}
		want := []arr.LookupResult{{ID: 42, Title: "Shrek", Year: 2001, TmdbID: 808, ImdbID: "tt0126029"}}
		if len(got) != 1 || got[0] != want[0] {
			t.Fatalf("first Lookup = %+v, want %+v", got, want)
		}
		if got := lookupHits.Load(); got != 1 {
			t.Fatalf("lookup requests = %d, want 1", got)
		}

		// A cache hit returns immediately even though the lookup token is spent.
		cached, err := c.Lookup(ctx, "Shrek")
		if err != nil {
			t.Fatalf("cached Lookup: %v", err)
		}
		if got := lookupHits.Load(); got != 1 {
			t.Fatalf("lookup requests after cache hit = %d, want 1", got)
		}
		cached[0].Title = "MUTATED"
		again, err := c.Lookup(ctx, "Shrek")
		if err != nil {
			t.Fatalf("cached Lookup after mutation: %v", err)
		}
		if again[0].Title != "Shrek" {
			t.Fatalf("cached result was mutated through caller slice: %+v", again[0])
		}
		if got := lookupHits.Load(); got != 1 {
			t.Fatalf("lookup requests after mutated cache hit = %d, want 1", got)
		}

		blank, err := c.Lookup(ctx, "   ")
		if err != nil {
			t.Fatalf("blank Lookup: %v", err)
		}
		if len(blank) != 0 {
			t.Fatalf("blank Lookup = %+v, want empty", blank)
		}
		if got := lookupHits.Load(); got != 1 {
			t.Fatalf("blank term made a request: lookup requests = %d", got)
		}

		// The lookup call must not have consumed the normal bucket.
		if _, err := c.Tags(ctx); err != nil {
			t.Fatalf("Tags after lookup: %v", err)
		}
		if got := tagHits.Load(); got != 1 {
			t.Fatalf("tag requests = %d, want 1", got)
		}

		// A different term needs another lookup token and waits for it.
		otherDone := make(chan struct {
			results []arr.LookupResult
			err     error
		}, 1)
		go func() {
			res, err := c.Lookup(context.Background(), "Other")
			otherDone <- struct {
				results []arr.LookupResult
				err     error
			}{res, err}
		}()
		waitForClientGate(t, "second lookup queued for a lookup token", func() bool { return clk.pending() > 0 })
		if got := lookupHits.Load(); got != 1 {
			t.Fatalf("second distinct lookup reached the instance before the lookup token refilled (requests = %d)", got)
		}
		clk.Advance(7 * time.Second)
		select {
		case out := <-otherDone:
			if out.err != nil {
				t.Fatalf("second distinct Lookup: %v", out.err)
			}
			if len(out.results) != 1 {
				t.Fatalf("second distinct Lookup = %+v, want 1 result", out.results)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("second distinct lookup did not proceed after the lookup token refilled")
		}
		if got := lookupHits.Load(); got != 2 {
			t.Fatalf("lookup requests after refill = %d, want 2", got)
		}
	})

	t.Run("sonarr lookup cached via gate", func(t *testing.T) {
		gate, _ := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.LookupBurst = 1
			cfg.LookupRate = 1.0 / 6.0
		})
		var lookupHits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v5/series/lookup" {
				http.NotFound(w, r)
				return
			}
			lookupHits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"id":220,"title":"Show","year":2021,"tvdbId":76773}]`))
		}))
		defer srv.Close()

		c, err := arr.NewSonarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewSonarrClient: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		first, err := c.Lookup(ctx, "Show")
		if err != nil {
			t.Fatalf("first Sonarr Lookup: %v", err)
		}
		if len(first) != 1 || first[0].ID != 220 || first[0].TvdbID != 76773 {
			t.Fatalf("first Sonarr Lookup = %+v", first)
		}
		second, err := c.Lookup(ctx, "Show")
		if err != nil {
			t.Fatalf("cached Sonarr Lookup: %v", err)
		}
		if len(second) != 1 || second[0] != first[0] {
			t.Fatalf("cached Sonarr Lookup = %+v, want %+v", second, first)
		}
		if got := lookupHits.Load(); got != 1 {
			t.Fatalf("sonarr lookup requests = %d, want 1 (second call cached)", got)
		}
	})
}

func TestClientLookupRetriesOn429And5xx(t *testing.T) {
	type lookupOutcome struct {
		results []arr.LookupResult
		err     error
	}
	startLookup := func(c *arr.RadarrClient, term string) <-chan lookupOutcome {
		ch := make(chan lookupOutcome, 1)
		go func() {
			res, err := c.Lookup(context.Background(), term)
			ch <- lookupOutcome{results: res, err: err}
		}()
		return ch
	}

	t.Run("429 retried after pause and succeeds", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 5
			cfg.NormalRate = 100
			cfg.LookupBurst = 1
			cfg.LookupRate = 1.0
			cfg.FailureBasePause = 10 * time.Second
		})
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v3/movie/lookup" {
				http.NotFound(w, r)
				return
			}
			n := hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if n == 1 {
				w.Header().Set("Retry-After", "5")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
			_, _ = w.Write([]byte(`[{"id":42,"title":"Shrek","year":2001,"tmdbId":808}]`))
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		done := startLookup(c, "Shrek")
		waitForClientGate(t, "first lookup attempt", func() bool { return hits.Load() == 1 })
		waitForClientGate(t, "lookup retry pause timer", func() bool { return clk.pending() > 0 })
		deadline, ok := clk.nextPendingDeadline()
		if !ok {
			t.Fatal("no pending gate timer")
		}
		if pause := deadline.Sub(clk.Now()); pause != 5*time.Second {
			t.Fatalf("lookup retry pause = %v, want Retry-After 5s", pause)
		}
		clk.Advance(5 * time.Second)
		select {
		case out := <-done:
			if out.err != nil {
				t.Fatalf("Lookup after retry: %v", out.err)
			}
			if len(out.results) != 1 || out.results[0].Title != "Shrek" {
				t.Fatalf("Lookup after retry = %+v, want Shrek", out.results)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("lookup was not retried after the Retry-After pause")
		}
		if got := hits.Load(); got != 2 {
			t.Fatalf("lookup attempts = %d, want 2", got)
		}
	})

	t.Run("5xx retried up to three attempts and errors are not cached", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.NormalBurst = 5
			cfg.NormalRate = 100
			cfg.LookupBurst = 1
			cfg.LookupRate = 1.0
			cfg.FailureBasePause = time.Second
			cfg.FailureMaxPause = 30 * time.Second
		})
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v3/movie/lookup" {
				http.NotFound(w, r)
				return
			}
			n := hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if n <= 3 {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_, _ = w.Write([]byte(`[{"id":42,"title":"Shrek","year":2001,"tmdbId":808}]`))
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		done := startLookup(c, "Shrek")
		for want := int32(1); want <= 3; want++ {
			waitForClientGate(t, fmt.Sprintf("lookup attempt %d", want), func() bool { return hits.Load() == want })
			if want < 3 {
				waitForClientGate(t, fmt.Sprintf("lookup backoff before attempt %d", want+1), func() bool { return clk.pending() > 0 })
				clk.Advance(time.Minute)
			}
		}
		select {
		case out := <-done:
			var statusErr *arr.StatusError
			if !errors.As(out.err, &statusErr) || statusErr.Code != http.StatusInternalServerError {
				t.Fatalf("Lookup error = %v, want *StatusError 500 after exhaustion", out.err)
			}
			if len(out.results) != 0 {
				t.Fatalf("Lookup results after exhaustion = %+v, want none", out.results)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("lookup did not return after retry exhaustion")
		}
		if got := hits.Load(); got != 3 {
			t.Fatalf("lookup attempts = %d, want 3 total", got)
		}

		// The 500 error must not have been cached: a new call reaches the
		// instance and caches the now-successful result.
		again := startLookup(c, "Shrek")
		waitForClientGate(t, "lookup after error", func() bool { return clk.pending() > 0 })
		clk.Advance(time.Minute)
		select {
		case out := <-again:
			if out.err != nil {
				t.Fatalf("Lookup after server recovery: %v", out.err)
			}
			if len(out.results) != 1 || out.results[0].Title != "Shrek" {
				t.Fatalf("Lookup after server recovery = %+v, want Shrek", out.results)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("lookup after error did not proceed after the pause")
		}
		if got := hits.Load(); got != 4 {
			t.Fatalf("lookup attempts after recovery = %d, want 4 (error was not cached)", got)
		}
	})

	t.Run("non-429 4xx lookup is not retried", func(t *testing.T) {
		gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
			cfg.LookupBurst = 1
			cfg.LookupRate = 100
		})
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v3/movie/lookup" {
				http.NotFound(w, r)
				return
			}
			hits.Add(1)
			w.WriteHeader(http.StatusBadRequest)
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, arr.WithGate(gate))
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, err = c.Lookup(ctx, "Bad")
		var statusErr *arr.StatusError
		if !errors.As(err, &statusErr) || statusErr.Code != http.StatusBadRequest {
			t.Fatalf("Lookup error = %v, want *StatusError 400", err)
		}
		if got := hits.Load(); got != 1 {
			t.Fatalf("lookup attempts = %d, want 1 (4xx not retried)", got)
		}
		if pending := clk.pending(); pending != 0 {
			t.Fatalf("4xx lookup left %d pending gate timer(s), want 0", pending)
		}
	})
}

func TestClientWithoutGateKeepsExistingBehavior(t *testing.T) {
	t.Run("successful read", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[]`))
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second)
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		tags, err := c.Tags(context.Background())
		if err != nil {
			t.Fatalf("Tags: %v", err)
		}
		if tags == nil || len(tags) != 0 {
			t.Fatalf("Tags = %#v, want empty non-nil slice", tags)
		}
		if got := hits.Load(); got != 1 {
			t.Fatalf("requests = %d, want 1", got)
		}
	})

	t.Run("get 5xx is single attempt with or without a nil gate", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			opts []arr.Option
		}{
			{name: "no option"},
			{name: "explicit nil gate", opts: []arr.Option{arr.WithGate(nil)}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				var hits atomic.Int32
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					hits.Add(1)
					w.WriteHeader(http.StatusInternalServerError)
				}))
				defer srv.Close()

				c, err := arr.NewRadarrClient(srv.URL, "k", time.Second, tc.opts...)
				if err != nil {
					t.Fatalf("NewRadarrClient: %v", err)
				}
				_, err = c.Tags(context.Background())
				var statusErr *arr.StatusError
				if !errors.As(err, &statusErr) || statusErr.Code != http.StatusInternalServerError {
					t.Fatalf("Tags error = %v, want *StatusError 500", err)
				}
				if got := hits.Load(); got != 1 {
					t.Fatalf("requests = %d, want 1 (no gate, no retry)", got)
				}
			})
		}
	})

	t.Run("post 5xx is single attempt", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusBadGateway)
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second)
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		err = c.RescanMovie(context.Background(), 7)
		var statusErr *arr.StatusError
		if !errors.As(err, &statusErr) || statusErr.Code != http.StatusBadGateway {
			t.Fatalf("RescanMovie error = %v, want *StatusError 502", err)
		}
		if got := hits.Load(); got != 1 {
			t.Fatalf("requests = %d, want 1", got)
		}
	})

	t.Run("lookup is not cached without a gate", func(t *testing.T) {
		var hits atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v3/movie/lookup" {
				http.NotFound(w, r)
				return
			}
			hits.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[{"id":42,"title":"Shrek","year":2001,"tmdbId":808}]`))
		}))
		defer srv.Close()

		c, err := arr.NewRadarrClient(srv.URL, "k", time.Second)
		if err != nil {
			t.Fatalf("NewRadarrClient: %v", err)
		}
		for i := 0; i < 2; i++ {
			got, err := c.Lookup(context.Background(), "Shrek")
			if err != nil {
				t.Fatalf("Lookup %d: %v", i+1, err)
			}
			if len(got) != 1 || got[0].Title != "Shrek" {
				t.Fatalf("Lookup %d = %+v", i+1, got)
			}
		}
		if got := hits.Load(); got != 2 {
			t.Fatalf("lookup requests = %d, want 2 (unpaced client keeps no cache)", got)
		}
		blank, err := c.Lookup(context.Background(), " ")
		if err != nil || len(blank) != 0 {
			t.Fatalf("blank Lookup = %+v, %v; want empty, nil", blank, err)
		}
		if got := hits.Load(); got != 2 {
			t.Fatalf("blank term made a request: requests = %d", got)
		}
	})
}
