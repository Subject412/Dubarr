package arrgate

import (
	"context"
	"errors"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeClock is a deterministic Clock/Timer seam for the gate tests.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

func newFakeClock(now time.Time) *fakeClock {
	return &fakeClock{now: now}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) NewTimer(d time.Duration) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	ft := &fakeTimer{clock: c, deadline: c.now.Add(d), ch: make(chan time.Time, 1)}
	if d <= 0 {
		ft.fired = true
		ft.ch <- c.now
		return ft
	}
	c.timers = append(c.timers, ft)
	return ft
}

func (c *fakeClock) Advance(d time.Duration) {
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

func (c *fakeClock) pending() int {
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

type fakeTimer struct {
	clock    *fakeClock
	deadline time.Time
	ch       chan time.Time
	stopped  bool
	fired    bool
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.fired || t.stopped {
		return false
	}
	t.stopped = true
	return true
}

func newTestGate(t *testing.T, mutate func(*Config)) (*Gate, *fakeClock) {
	t.Helper()
	clk := newFakeClock(time.Unix(1_700_000_000, 0).UTC())
	cfg := DefaultConfig()
	cfg.Clock = clk
	if mutate != nil {
		mutate(&cfg)
	}
	return New(cfg), clk
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		runtime.Gosched()
	}
}

func waitQueued(t *testing.T, g *Gate, key string, class Class, n int) {
	t.Helper()
	waitFor(t, "queued waiters", func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		inst := g.instances[key]
		if inst == nil {
			return false
		}
		return len(inst.bucketFor(class).waiters) == n
	})
}

func waitPendingTimer(t *testing.T, clk *fakeClock) {
	t.Helper()
	waitFor(t, "pending fake timer", func() bool {
		return clk.pending() > 0
	})
}

func startWait(ctx context.Context, g *Gate, key string, class Class) <-chan error {
	ch := make(chan error, 1)
	go func() { ch <- g.Wait(ctx, key, class) }()
	return ch
}

func expectDone(t *testing.T, ch <-chan error) {
	t.Helper()
	select {
	case err := <-ch:
		if err != nil {
			t.Fatalf("Wait returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for gate waiter")
	}
}

func expectBlocked(t *testing.T, ch <-chan error) {
	t.Helper()
	select {
	case err := <-ch:
		t.Fatalf("waiter returned unexpectedly: %v", err)
	default:
	}
}

type lookupOutcome struct {
	value any
	err   error
}

func startLookup(ctx context.Context, g *Gate, key, cacheKey string, fn func(context.Context) (any, error)) <-chan lookupOutcome {
	ch := make(chan lookupOutcome, 1)
	go func() {
		v, err := g.DoLookup(ctx, key, cacheKey, fn)
		ch <- lookupOutcome{value: v, err: err}
	}()
	return ch
}

func expectLookup(t *testing.T, ch <-chan lookupOutcome) (any, error) {
	t.Helper()
	select {
	case out := <-ch:
		return out.value, out.err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for DoLookup")
		return nil, nil
	}
}

func expectLookupBlocked(t *testing.T, ch <-chan lookupOutcome) {
	t.Helper()
	select {
	case out := <-ch:
		t.Fatalf("lookup returned unexpectedly: value=%v err=%v", out.value, out.err)
	default:
	}
}

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.NormalRate != 1.0 {
		t.Errorf("NormalRate = %v, want 1 token/s (60/min)", cfg.NormalRate)
	}
	if cfg.NormalBurst != 5 {
		t.Errorf("NormalBurst = %d, want 5", cfg.NormalBurst)
	}
	if math.Abs(cfg.LookupRate-10.0/60.0) > 1e-12 {
		t.Errorf("LookupRate = %v, want 10/min", cfg.LookupRate)
	}
	if cfg.LookupBurst != 1 {
		t.Errorf("LookupBurst = %d, want 1", cfg.LookupBurst)
	}
	if cfg.LookupConcurrency != 1 {
		t.Errorf("LookupConcurrency = %d, want 1", cfg.LookupConcurrency)
	}
	if cfg.LookupCacheTTL != 10*time.Minute {
		t.Errorf("LookupCacheTTL = %v, want 10m", cfg.LookupCacheTTL)
	}
	if cfg.LookupCacheLimit != 1024 {
		t.Errorf("LookupCacheLimit = %d, want 1024", cfg.LookupCacheLimit)
	}
	if cfg.RetryAfterCap != 5*time.Minute {
		t.Errorf("RetryAfterCap = %v, want 5m", cfg.RetryAfterCap)
	}
	if cfg.FailureBasePause != time.Second {
		t.Errorf("FailureBasePause = %v, want 1s", cfg.FailureBasePause)
	}
	if cfg.FailureMaxPause != 30*time.Second {
		t.Errorf("FailureMaxPause = %v, want 30s", cfg.FailureMaxPause)
	}
	if cfg.Clock == nil {
		t.Error("Clock is nil")
	}
}

func TestInstanceKeyNormalisation(t *testing.T) {
	cases := []struct {
		kind, baseURL, want string
	}{
		{"sonarr", "http://sonarr:8989", "sonarr|http://sonarr:8989"},
		{"sonarr", "http://Sonarr:8989/", "sonarr|http://sonarr:8989"},
		{"Sonarr", " HTTP://EXAMPLE.com:8989/Base/ ", "sonarr|http://example.com:8989/Base"},
		{"radarr", "https://Radarr.LAN:7878///", "radarr|https://radarr.lan:7878"},
		{"sonarr", "http://host:8989/sonarr", "sonarr|http://host:8989/sonarr"},
		{"sonarr", "", "sonarr|"},
	}
	for _, tc := range cases {
		if got := InstanceKey(tc.kind, tc.baseURL); got != tc.want {
			t.Errorf("InstanceKey(%q, %q) = %q, want %q", tc.kind, tc.baseURL, got, tc.want)
		}
	}
	if InstanceKey("sonarr", "http://host:8989/") != InstanceKey("sonarr", "http://host:8989") {
		t.Error("trailing slash must normalise to the same key")
	}
	if InstanceKey("sonarr", "http://host:8989") == InstanceKey("radarr", "http://host:8989") {
		t.Error("different arr kinds must get different keys")
	}
}

func TestNormalBucketBurstAndSteadyRate(t *testing.T) {
	g, clk := newTestGate(t, nil)
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()

	for i := 0; i < 5; i++ {
		if err := g.Wait(ctx, key, ClassNormal); err != nil {
			t.Fatalf("burst token %d: %v", i, err)
		}
	}

	ch := startWait(ctx, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 1)
	waitPendingTimer(t, clk)
	expectBlocked(t, ch)
	clk.Advance(500 * time.Millisecond)
	expectBlocked(t, ch)
	clk.Advance(500 * time.Millisecond)
	expectDone(t, ch)

	// Steady state after the burst is one token per second.
	ch = startWait(ctx, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 1)
	waitPendingTimer(t, clk)
	expectBlocked(t, ch)
	clk.Advance(time.Second)
	expectDone(t, ch)

	// Idle time refills to burst 5, never above.
	clk.Advance(10 * time.Second)
	for i := 0; i < 5; i++ {
		expectDone(t, startWait(ctx, g, key, ClassNormal))
	}
	ch = startWait(ctx, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 1)
	waitPendingTimer(t, clk)
	expectBlocked(t, ch)
	clk.Advance(time.Second)
	expectDone(t, ch)
}

func TestRequestsQueueInsteadOfDropping(t *testing.T) {
	g, clk := newTestGate(t, func(c *Config) {
		c.NormalRate = 1
		c.NormalBurst = 1
	})
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()
	if err := g.Wait(ctx, key, ClassNormal); err != nil {
		t.Fatalf("initial Wait: %v", err)
	}

	const n = 5
	results := make([]<-chan error, n)
	for i := 0; i < n; i++ {
		results[i] = startWait(ctx, g, key, ClassNormal)
		waitQueued(t, g, key, ClassNormal, i+1)
	}
	for i := 0; i < n; i++ {
		expectBlocked(t, results[i])
	}
	waitPendingTimer(t, clk)
	for i := 0; i < n; i++ {
		clk.Advance(time.Second)
		expectDone(t, results[i])
		for j := i + 1; j < n; j++ {
			expectBlocked(t, results[j])
		}
		if i+1 < n {
			waitPendingTimer(t, clk)
		}
	}
}

func TestPriorityWaitersDispatchBeforeBackground(t *testing.T) {
	g, clk := newTestGate(t, func(c *Config) {
		c.NormalRate = 1
		c.NormalBurst = 1
	})
	key := InstanceKey("sonarr", "http://sonarr:8989")
	bg := context.Background()
	prio := WithPriority(context.Background())
	if IsPriority(bg) {
		t.Fatal("background context reported priority")
	}
	if !IsPriority(prio) {
		t.Fatal("WithPriority context did not report priority")
	}
	if !IsPriority(WithPriority(prio)) {
		t.Fatal("nested WithPriority lost priority")
	}
	if err := g.Wait(bg, key, ClassNormal); err != nil {
		t.Fatalf("initial Wait: %v", err)
	}

	b1 := startWait(bg, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 1)
	b2 := startWait(bg, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 2)
	p1 := startWait(prio, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 3)
	p2 := startWait(prio, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 4)

	// Priority waiters jump ahead of background waiters, FIFO within each group.
	waitPendingTimer(t, clk)
	clk.Advance(time.Second)
	expectDone(t, p1)
	expectBlocked(t, p2)
	expectBlocked(t, b1)
	expectBlocked(t, b2)

	waitPendingTimer(t, clk)
	clk.Advance(time.Second)
	expectDone(t, p2)
	expectBlocked(t, b1)
	expectBlocked(t, b2)

	waitPendingTimer(t, clk)
	clk.Advance(time.Second)
	expectDone(t, b1)
	expectBlocked(t, b2)

	waitPendingTimer(t, clk)
	clk.Advance(time.Second)
	expectDone(t, b2)
}

func TestCancelledWaiterRemoved(t *testing.T) {
	g, clk := newTestGate(t, func(c *Config) {
		c.NormalRate = 1
		c.NormalBurst = 1
	})
	key := InstanceKey("sonarr", "http://sonarr:8989")
	if err := g.Wait(context.Background(), key, ClassNormal); err != nil {
		t.Fatalf("initial Wait: %v", err)
	}

	preCancelled, cancelPre := context.WithCancel(context.Background())
	cancelPre()
	if err := g.Wait(preCancelled, key, ClassNormal); !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-cancelled Wait error = %v, want context.Canceled", err)
	}
	waitQueued(t, g, key, ClassNormal, 0)

	ctx1, cancel1 := context.WithCancel(context.Background())
	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel1()
	w1 := startWait(ctx1, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 1)
	w2 := startWait(ctx2, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 2)

	cancel2()
	select {
	case err := <-w2:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled waiter error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled waiter did not return")
	}
	waitQueued(t, g, key, ClassNormal, 1)

	waitPendingTimer(t, clk)
	clk.Advance(time.Second)
	expectDone(t, w1)
	waitQueued(t, g, key, ClassNormal, 0)

	// Cancelling the head removes it and lets the waiter behind it proceed.
	ctx3, cancel3 := context.WithCancel(context.Background())
	ctx4, cancel4 := context.WithCancel(context.Background())
	defer cancel4()
	w3 := startWait(ctx3, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 1)
	w4 := startWait(ctx4, g, key, ClassNormal)
	waitQueued(t, g, key, ClassNormal, 2)
	cancel3()
	select {
	case err := <-w3:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled head error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled head waiter did not return")
	}
	waitQueued(t, g, key, ClassNormal, 1)
	waitPendingTimer(t, clk)
	clk.Advance(time.Second)
	expectDone(t, w4)
	waitQueued(t, g, key, ClassNormal, 0)
}

func TestLookupBucketRateConcurrencyAndCache(t *testing.T) {
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()

	t.Run("rate and cached hit", func(t *testing.T) {
		g, clk := newTestGate(t, nil)
		start := clk.Now()
		var calls atomic.Int32

		out := startLookup(ctx, g, key, "termA", func(context.Context) (any, error) {
			calls.Add(1)
			return "A", nil
		})
		v, err := expectLookup(t, out)
		if err != nil || v != "A" {
			t.Fatalf("first lookup = %v, %v; want A, nil", v, err)
		}

		// The burst token is spent; a cached hit must return without a token.
		out = startLookup(ctx, g, key, "termA", func(context.Context) (any, error) {
			calls.Add(1)
			return "again", nil
		})
		v, err = expectLookup(t, out)
		if err != nil || v != "A" {
			t.Fatalf("cached lookup = %v, %v; want A, nil", v, err)
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("cached lookup called fn: calls = %d, want 1", got)
		}

		// A distinct lookup waits for the 10/min bucket (1 per 6s).
		out = startLookup(ctx, g, key, "termB", func(context.Context) (any, error) {
			calls.Add(1)
			return "B", nil
		})
		waitQueued(t, g, key, ClassLookup, 1)
		waitPendingTimer(t, clk)
		expectLookupBlocked(t, out)
		clk.Advance(5 * time.Second)
		expectLookupBlocked(t, out)
		clk.Advance(time.Second)
		v, err = expectLookup(t, out)
		if err != nil || v != "B" {
			t.Fatalf("second lookup = %v, %v; want B, nil", v, err)
		}
		if got := calls.Load(); got != 2 {
			t.Fatalf("calls = %d, want 2", got)
		}
		if got := clk.Now().Sub(start); got != 6*time.Second {
			t.Fatalf("lookup spacing = %v, want 6s", got)
		}

		// The successful result is cached for later calls.
		out = startLookup(ctx, g, key, "termB", func(context.Context) (any, error) {
			calls.Add(1)
			return "B2", nil
		})
		v, err = expectLookup(t, out)
		if err != nil || v != "B" {
			t.Fatalf("cached termB = %v, %v; want B, nil", v, err)
		}
		if got := calls.Load(); got != 2 {
			t.Fatalf("cached termB called fn: calls = %d, want 2", got)
		}
	})

	t.Run("concurrency one", func(t *testing.T) {
		g, clk := newTestGate(t, nil)
		var calls atomic.Int32
		started := make(chan struct{})
		release := make(chan struct{})
		var startedOnce sync.Once

		outA := startLookup(ctx, g, key, "A", func(ctx context.Context) (any, error) {
			calls.Add(1)
			startedOnce.Do(func() { close(started) })
			select {
			case <-release:
				return "A", nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("first lookup did not start")
		}

		outB := startLookup(ctx, g, key, "B", func(context.Context) (any, error) {
			calls.Add(1)
			return "B", nil
		})
		waitFor(t, "second lookup waiting on concurrency slot", func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			inst := g.instances[key]
			return inst != nil && len(inst.slotWaiters) == 1
		})
		g.mu.Lock()
		inst := g.instances[key]
		bucketWaiters := len(inst.lookup.waiters)
		g.mu.Unlock()
		if bucketWaiters != 0 {
			t.Fatalf("second lookup waited for a token while slot held: %d token waiters", bucketWaiters)
		}

		// Even after a token worth of time, the second lookup must not run or
		// consume a token while the concurrency slot is held.
		clk.Advance(6 * time.Second)
		expectLookupBlocked(t, outB)
		if got := calls.Load(); got != 1 {
			t.Fatalf("second lookup ran while slot held: calls = %d, want 1", got)
		}

		close(release)
		if v, err := expectLookup(t, outA); err != nil || v != "A" {
			t.Fatalf("first lookup = %v, %v; want A, nil", v, err)
		}
		// The accumulated token is still available after the slot releases.
		if v, err := expectLookup(t, outB); err != nil || v != "B" {
			t.Fatalf("second lookup = %v, %v; want B, nil", v, err)
		}
		if got := calls.Load(); got != 2 {
			t.Fatalf("calls = %d, want 2", got)
		}
	})
}

func TestLookupCacheTTLAndEviction(t *testing.T) {
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()

	t.Run("ttl", func(t *testing.T) {
		g, clk := newTestGate(t, nil)
		var calls atomic.Int32
		fn := func(context.Context) (any, error) {
			return calls.Add(1), nil
		}

		v, err := expectLookup(t, startLookup(ctx, g, key, "k", fn))
		if err != nil || v != int32(1) {
			t.Fatalf("first lookup = %v, %v; want 1, nil", v, err)
		}
		clk.Advance(9*time.Minute + 59*time.Second)
		v, err = expectLookup(t, startLookup(ctx, g, key, "k", fn))
		if err != nil || v != int32(1) || calls.Load() != 1 {
			t.Fatalf("lookup before TTL = %v, %v, calls=%d; want cached 1, 1", v, err, calls.Load())
		}
		clk.Advance(time.Second)
		v, err = expectLookup(t, startLookup(ctx, g, key, "k", fn))
		if err != nil || v != int32(2) || calls.Load() != 2 {
			t.Fatalf("lookup at TTL expiry = %v, %v, calls=%d; want fresh 2, 2", v, err, calls.Load())
		}
	})

	t.Run("bounded lru", func(t *testing.T) {
		g, _ := newTestGate(t, func(c *Config) {
			c.LookupBurst = 10
			c.LookupCacheLimit = 2
		})
		counts := make(map[string]int)
		var mu sync.Mutex
		get := func(name string) {
			t.Helper()
			v, err := expectLookup(t, startLookup(ctx, g, key, name, func(context.Context) (any, error) {
				mu.Lock()
				counts[name]++
				mu.Unlock()
				return name, nil
			}))
			if err != nil || v != name {
				t.Fatalf("lookup %s = %v, %v; want %s, nil", name, v, err, name)
			}
		}
		count := func(name string) int {
			mu.Lock()
			defer mu.Unlock()
			return counts[name]
		}

		get("A")
		get("B")
		get("A") // hit refreshes A: order is A, B
		if count("A") != 1 {
			t.Fatalf("A calls = %d, want 1 (cache hit)", count("A"))
		}
		get("C") // miss evicts oldest (B)
		get("B") // miss proves B was evicted; evicts A
		if count("B") != 2 {
			t.Fatalf("B calls = %d, want 2 (evicted then re-fetched)", count("B"))
		}
		get("A") // miss proves A was evicted
		if count("A") != 2 {
			t.Fatalf("A calls = %d, want 2", count("A"))
		}
	})
}

func TestLookupSingleFlightAndErrorsNotCached(t *testing.T) {
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()

	t.Run("single flight identical keys", func(t *testing.T) {
		g, _ := newTestGate(t, func(c *Config) { c.LookupBurst = 10 })
		started := make(chan struct{})
		release := make(chan struct{})
		var startedOnce sync.Once
		var calls atomic.Int32
		fn := func(context.Context) (any, error) {
			calls.Add(1)
			startedOnce.Do(func() { close(started) })
			<-release
			return "shared", nil
		}

		out1 := startLookup(ctx, g, key, "same", fn)
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("lookup did not start")
		}
		out2 := startLookup(ctx, g, key, "same", fn)
		out3 := startLookup(ctx, g, key, "same", fn)
		waitFor(t, "followers joined single flight", func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			inst := g.instances[key]
			if inst == nil {
				return false
			}
			call := inst.inflight["same"]
			return call != nil && call.waiters == 2
		})
		g.mu.Lock()
		inst := g.instances[key]
		slotWaiters, bucketWaiters := len(inst.slotWaiters), len(inst.lookup.waiters)
		g.mu.Unlock()
		if slotWaiters != 0 || bucketWaiters != 0 {
			t.Fatalf("followers queued for slot/token: slot=%d bucket=%d", slotWaiters, bucketWaiters)
		}

		close(release)
		for _, out := range []<-chan lookupOutcome{out1, out2, out3} {
			v, err := expectLookup(t, out)
			if err != nil || v != "shared" {
				t.Fatalf("single-flight result = %v, %v; want shared, nil", v, err)
			}
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("fn calls = %d, want 1", got)
		}
		out4 := startLookup(ctx, g, key, "same", func(context.Context) (any, error) {
			calls.Add(1)
			return "other", nil
		})
		v, err := expectLookup(t, out4)
		if err != nil || v != "shared" || calls.Load() != 1 {
			t.Fatalf("cached after single flight = %v, %v, calls=%d; want shared, 1", v, err, calls.Load())
		}
	})

	t.Run("errors are not cached", func(t *testing.T) {
		g, _ := newTestGate(t, func(c *Config) { c.LookupBurst = 10 })
		errBoom := errors.New("lookup failed")
		started := make(chan struct{})
		release := make(chan struct{})
		var startedOnce sync.Once
		var calls atomic.Int32
		failing := func(context.Context) (any, error) {
			calls.Add(1)
			startedOnce.Do(func() { close(started) })
			<-release
			return nil, errBoom
		}

		out1 := startLookup(ctx, g, key, "fails", failing)
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("failing lookup did not start")
		}
		out2 := startLookup(ctx, g, key, "fails", failing)
		waitFor(t, "follower joined failing single flight", func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			inst := g.instances[key]
			if inst == nil {
				return false
			}
			call := inst.inflight["fails"]
			return call != nil && call.waiters == 1
		})
		close(release)
		for _, out := range []<-chan lookupOutcome{out1, out2} {
			v, err := expectLookup(t, out)
			if v != nil || !errors.Is(err, errBoom) {
				t.Fatalf("failing result = %v, %v; want nil, %v", v, err, errBoom)
			}
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("failing fn calls = %d, want 1", got)
		}

		v, err := expectLookup(t, startLookup(ctx, g, key, "fails", func(context.Context) (any, error) {
			calls.Add(1)
			return "recovered", nil
		}))
		if err != nil || v != "recovered" || calls.Load() != 2 {
			t.Fatalf("retry after error = %v, %v, calls=%d; want recovered, 2", v, err, calls.Load())
		}
		v, err = expectLookup(t, startLookup(ctx, g, key, "fails", func(context.Context) (any, error) {
			calls.Add(1)
			return "again", nil
		}))
		if err != nil || v != "recovered" || calls.Load() != 2 {
			t.Fatalf("success was not cached = %v, %v, calls=%d", v, err, calls.Load())
		}
	})

	t.Run("blank cache key is not cached", func(t *testing.T) {
		g, _ := newTestGate(t, func(c *Config) { c.LookupBurst = 10 })
		var calls atomic.Int32
		fn := func(context.Context) (any, error) {
			return calls.Add(1), nil
		}
		v1, err := expectLookup(t, startLookup(ctx, g, key, "", fn))
		if err != nil || v1 != int32(1) {
			t.Fatalf("first blank-key lookup = %v, %v; want 1", v1, err)
		}
		v2, err := expectLookup(t, startLookup(ctx, g, key, "", fn))
		if err != nil || v2 != int32(2) {
			t.Fatalf("second blank-key lookup = %v, %v; want 2", v2, err)
		}
		g.mu.Lock()
		inst := g.instances[key]
		_, cached := inst.cache.entries[""]
		g.mu.Unlock()
		if cached {
			t.Fatal("blank cache key was cached")
		}
	})
}

func TestRetryAfterHeaderSecondsAndDateHonoured(t *testing.T) {
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()
	newGate := func(t *testing.T) (*Gate, *fakeClock) {
		return newTestGate(t, func(c *Config) {
			c.NormalBurst = 10
			c.NormalRate = 1
			c.LookupBurst = 10
			c.LookupRate = 1
		})
	}
	expectPause := func(t *testing.T, status int, retryAfter, want time.Duration) {
		t.Helper()
		g, clk := newGate(t)
		g.Observe(key, status, retryAfter)
		ch := startWait(ctx, g, key, ClassNormal)
		waitQueued(t, g, key, ClassNormal, 1)
		waitPendingTimer(t, clk)
		expectBlocked(t, ch)
		clk.Advance(want - time.Millisecond)
		expectBlocked(t, ch)
		clk.Advance(time.Millisecond)
		expectDone(t, ch)
	}

	// Delta-seconds header already parsed by the caller.
	t.Run("delta seconds", func(t *testing.T) {
		expectPause(t, 429, 2*time.Second, 2*time.Second)
	})
	// HTTP-date header converted to the remaining duration by the caller.
	t.Run("http date", func(t *testing.T) {
		expectPause(t, 429, 90*time.Second, 90*time.Second)
	})
	// 5xx with a Retry-After header uses the header duration as well.
	t.Run("5xx header", func(t *testing.T) {
		expectPause(t, 503, 3*time.Second, 3*time.Second)
	})
	// Retry-After is capped at 5 min.
	t.Run("capped", func(t *testing.T) {
		expectPause(t, 429, time.Hour, 5*time.Minute)
	})
	t.Run("pauses whole instance", func(t *testing.T) {
		g, clk := newGate(t)
		g.Observe(key, 429, 2*time.Second)
		normal := startWait(ctx, g, key, ClassNormal)
		lookup := startWait(ctx, g, key, ClassLookup)
		waitQueued(t, g, key, ClassNormal, 1)
		waitQueued(t, g, key, ClassLookup, 1)
		waitPendingTimer(t, clk)
		expectBlocked(t, normal)
		expectBlocked(t, lookup)
		clk.Advance(time.Second)
		expectBlocked(t, normal)
		expectBlocked(t, lookup)
		clk.Advance(time.Second)
		expectDone(t, normal)
		expectDone(t, lookup)
	})
}

func Test5xxExponentialPauseResetsOnSuccess(t *testing.T) {
	g, clk := newTestGate(t, func(c *Config) {
		c.NormalBurst = 100
		c.NormalRate = 1
	})
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()

	expectPause := func(status int, want time.Duration) {
		t.Helper()
		g.Observe(key, status, 0)
		ch := startWait(ctx, g, key, ClassNormal)
		waitQueued(t, g, key, ClassNormal, 1)
		waitPendingTimer(t, clk)
		expectBlocked(t, ch)
		clk.Advance(want - time.Millisecond)
		expectBlocked(t, ch)
		clk.Advance(time.Millisecond)
		expectDone(t, ch)
	}

	expectPause(500, 1*time.Second)
	expectPause(502, 2*time.Second)
	expectPause(500, 4*time.Second)
	expectPause(429, 8*time.Second)
	expectPause(500, 16*time.Second)
	expectPause(500, 30*time.Second) // 32s capped at 30s

	// A 2xx clears the failure streak: the next failure starts at 1s again.
	g.Observe(key, 200, 0)
	expectPause(500, 1*time.Second)

	// Any other non-429/5xx outcome clears the streak too.
	g.Observe(key, 404, 0)
	expectPause(503, 1*time.Second)
}

func TestNoPauseWithout429Or5xx(t *testing.T) {
	g, clk := newTestGate(t, func(c *Config) {
		c.NormalBurst = 100
		c.NormalRate = 1
	})
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()

	statuses := []int{200, 201, 202, 204, 301, 302, 400, 401, 403, 404, 409, 422}
	for _, status := range statuses {
		g.Observe(key, status, 5*time.Second)
		g.mu.Lock()
		inst := g.instances[key]
		pausedUntil := inst.pausedUntil
		g.mu.Unlock()
		if pausedUntil.After(clk.Now()) {
			t.Fatalf("status %d paused the bucket until %v", status, pausedUntil)
		}
		expectDone(t, startWait(ctx, g, key, ClassNormal))
	}

	for _, status := range []int{429, 500, 503} {
		key := InstanceKey("radarr", "http://radarr:7878")
		g.Observe(key, status, 0)
		g.mu.Lock()
		inst := g.instances[key]
		pausedUntil := inst.pausedUntil
		g.mu.Unlock()
		if !pausedUntil.After(clk.Now()) {
			t.Fatalf("status %d did not pause the bucket", status)
		}
	}
}

func TestLookupSlotWaitersPriorityOrder(t *testing.T) {
	g, clk := newTestGate(t, nil)
	key := InstanceKey("sonarr", "http://sonarr:8989")
	bg := context.Background()
	prio := WithPriority(context.Background())

	holderStarted := make(chan struct{})
	holderRelease := make(chan struct{})
	var holderOnce sync.Once
	holder := startLookup(bg, g, key, "holder", func(ctx context.Context) (any, error) {
		holderOnce.Do(func() { close(holderStarted) })
		select {
		case <-holderRelease:
			return "holder", nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	})
	select {
	case <-holderStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("holder lookup did not start")
	}

	lookupFn := func(name string) func(context.Context) (any, error) {
		return func(context.Context) (any, error) { return name, nil }
	}
	waitSlotWaiters := func(n int) {
		t.Helper()
		waitFor(t, "slot waiters queued", func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			inst := g.instances[key]
			return inst != nil && len(inst.slotWaiters) == n
		})
	}
	b1 := startLookup(bg, g, key, "bg1", lookupFn("bg1"))
	waitSlotWaiters(1)
	b2 := startLookup(bg, g, key, "bg2", lookupFn("bg2"))
	waitSlotWaiters(2)
	p1 := startLookup(prio, g, key, "pr1", lookupFn("pr1"))
	waitSlotWaiters(3)
	p2 := startLookup(prio, g, key, "pr2", lookupFn("pr2"))
	waitSlotWaiters(4)

	g.mu.Lock()
	inst := g.instances[key]
	var gotOrder []bool
	for _, w := range inst.slotWaiters {
		gotOrder = append(gotOrder, w.priority)
	}
	g.mu.Unlock()
	wantOrder := []bool{true, true, false, false}
	if len(gotOrder) != len(wantOrder) {
		t.Fatalf("slot waiter order length = %d, want %d", len(gotOrder), len(wantOrder))
	}
	for i := range wantOrder {
		if gotOrder[i] != wantOrder[i] {
			t.Fatalf("slot waiter priorities = %v, want %v (priority FIFO first)", gotOrder, wantOrder)
		}
	}

	close(holderRelease)
	if v, err := expectLookup(t, holder); err != nil || v != "holder" {
		t.Fatalf("holder lookup = %v, %v; want holder, nil", v, err)
	}

	// Lookups share one token per 6s: priority slot waiters run first, FIFO
	// within each priority group.
	pending := []struct {
		name string
		out  <-chan lookupOutcome
	}{
		{"pr1", p1},
		{"pr2", p2},
		{"bg1", b1},
		{"bg2", b2},
	}
	for i, tc := range pending {
		waitPendingTimer(t, clk)
		clk.Advance(6 * time.Second)
		v, err := expectLookup(t, tc.out)
		if err != nil || v != tc.name {
			t.Fatalf("lookup %s = %v, %v; want %s, nil", tc.name, v, err, tc.name)
		}
		for _, rest := range pending[i+1:] {
			expectLookupBlocked(t, rest.out)
		}
	}
}

func TestDoLookupPanicReleasesInflightKey(t *testing.T) {
	g, _ := newTestGate(t, func(c *Config) { c.LookupBurst = 10 })
	key := InstanceKey("sonarr", "http://sonarr:8989")
	ctx := context.Background()

	panicCh := make(chan any, 1)
	go func() {
		defer func() { panicCh <- recover() }()
		_, _ = g.DoLookup(ctx, key, "panic-key", func(context.Context) (any, error) {
			panic("boom")
		})
	}()
	select {
	case p := <-panicCh:
		if p != "boom" {
			t.Fatalf("recovered panic = %v, want boom", p)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("panicking lookup did not finish")
	}

	g.mu.Lock()
	inst := g.instances[key]
	_, inflight := inst.inflight["panic-key"]
	_, cached := inst.cache.entries["panic-key"]
	inFlight := inst.inFlight
	g.mu.Unlock()
	if inflight {
		t.Fatal("inflight entry left after panic")
	}
	if cached {
		t.Fatal("panicked lookup was cached")
	}
	if inFlight != 0 {
		t.Fatalf("inFlight = %d after panic, want 0", inFlight)
	}

	v, err := expectLookup(t, startLookup(ctx, g, key, "panic-key", func(context.Context) (any, error) {
		return "recovered", nil
	}))
	if err != nil || v != "recovered" {
		t.Fatalf("reused key lookup = %v, %v; want recovered, nil", v, err)
	}
}

func TestDoLookupContextCancelReleasesSlot(t *testing.T) {
	key := InstanceKey("sonarr", "http://sonarr:8989")
	bg := context.Background()

	waitInFlight := func(t *testing.T, g *Gate, want int) {
		t.Helper()
		waitFor(t, "lookup inFlight state", func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			inst := g.instances[key]
			return inst != nil && inst.inFlight == want
		})
	}

	t.Run("waiting token", func(t *testing.T) {
		g, clk := newTestGate(t, nil)
		if v, err := expectLookup(t, startLookup(bg, g, key, "first", func(context.Context) (any, error) {
			return "first", nil
		})); err != nil || v != "first" {
			t.Fatalf("first lookup = %v, %v; want first, nil", v, err)
		}
		waitInFlight(t, g, 0)

		cancelCtx, cancel := context.WithCancel(context.Background())
		var calls atomic.Int32
		second := startLookup(cancelCtx, g, key, "second", func(context.Context) (any, error) {
			calls.Add(1)
			return "second", nil
		})
		waitQueued(t, g, key, ClassLookup, 1)
		g.mu.Lock()
		inFlight := g.instances[key].inFlight
		g.mu.Unlock()
		if inFlight != 1 {
			t.Fatalf("inFlight while waiting token = %d, want 1", inFlight)
		}

		cancel()
		v, err := expectLookup(t, second)
		if v != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled token waiter = %v, %v; want nil, context.Canceled", v, err)
		}
		waitInFlight(t, g, 0)
		waitQueued(t, g, key, ClassLookup, 0)
		if got := calls.Load(); got != 0 {
			t.Fatalf("cancelled waiter called fn %d times, want 0", got)
		}

		third := startLookup(bg, g, key, "third", func(context.Context) (any, error) {
			return "third", nil
		})
		waitQueued(t, g, key, ClassLookup, 1)
		waitPendingTimer(t, clk)
		clk.Advance(6 * time.Second)
		v, err = expectLookup(t, third)
		if err != nil || v != "third" {
			t.Fatalf("lookup after cancel = %v, %v; want third, nil", v, err)
		}
		waitInFlight(t, g, 0)
	})

	t.Run("waiting slot", func(t *testing.T) {
		g, clk := newTestGate(t, nil)
		holderStarted := make(chan struct{})
		holderRelease := make(chan struct{})
		var holderOnce sync.Once
		holder := startLookup(bg, g, key, "holder", func(ctx context.Context) (any, error) {
			holderOnce.Do(func() { close(holderStarted) })
			select {
			case <-holderRelease:
				return "holder", nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		})
		select {
		case <-holderStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("holder lookup did not start")
		}

		cancelCtx, cancel := context.WithCancel(context.Background())
		var calls atomic.Int32
		second := startLookup(cancelCtx, g, key, "second", func(context.Context) (any, error) {
			calls.Add(1)
			return "second", nil
		})
		waitFor(t, "second lookup waiting on slot", func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			inst := g.instances[key]
			return inst != nil && len(inst.slotWaiters) == 1
		})
		waitInFlight(t, g, 1)

		cancel()
		v, err := expectLookup(t, second)
		if v != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled slot waiter = %v, %v; want nil, context.Canceled", v, err)
		}
		waitFor(t, "cancelled slot waiter removed", func() bool {
			g.mu.Lock()
			defer g.mu.Unlock()
			inst := g.instances[key]
			return inst != nil && len(inst.slotWaiters) == 0
		})
		if got := calls.Load(); got != 0 {
			t.Fatalf("cancelled slot waiter called fn %d times, want 0", got)
		}

		close(holderRelease)
		if v, err := expectLookup(t, holder); err != nil || v != "holder" {
			t.Fatalf("holder lookup = %v, %v; want holder, nil", v, err)
		}
		waitInFlight(t, g, 0)

		third := startLookup(bg, g, key, "third", func(context.Context) (any, error) {
			return "third", nil
		})
		waitQueued(t, g, key, ClassLookup, 1)
		waitPendingTimer(t, clk)
		clk.Advance(6 * time.Second)
		v, err = expectLookup(t, third)
		if err != nil || v != "third" {
			t.Fatalf("lookup after slot cancel = %v, %v; want third, nil", v, err)
		}
		waitInFlight(t, g, 0)
	})
}

func TestLookupLeaderCancellationHandsOffToFollowers(t *testing.T) {
	g, _ := newTestGate(t, func(c *Config) { c.LookupBurst = 10 })
	key := InstanceKey("sonarr", "http://sonarr:8989")
	bg := context.Background()

	leaderCtx, cancelLeader := context.WithCancel(bg)
	defer cancelLeader()
	started := make(chan struct{})
	var startedOnce sync.Once
	var calls atomic.Int32
	fn := func(ctx context.Context) (any, error) {
		if calls.Add(1) == 1 {
			startedOnce.Do(func() { close(started) })
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return "ok", nil
	}

	leader := startLookup(leaderCtx, g, key, "handoff", fn)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("leader lookup did not start")
	}
	follower := startLookup(bg, g, key, "handoff", fn)
	waitFor(t, "follower joined leader", func() bool {
		g.mu.Lock()
		defer g.mu.Unlock()
		inst := g.instances[key]
		if inst == nil {
			return false
		}
		call := inst.inflight["handoff"]
		return call != nil && call.waiters == 1
	})

	cancelLeader()
	v, err := expectLookup(t, leader)
	if v != nil || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled leader = %v, %v; want nil, context.Canceled", v, err)
	}
	v, err = expectLookup(t, follower)
	if err != nil || v != "ok" {
		t.Fatalf("follower after leader cancel = %v, %v; want ok, nil", v, err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("fn calls = %d, want 2 (follower re-ran lookup)", got)
	}

	v, err = expectLookup(t, startLookup(bg, g, key, "handoff", func(context.Context) (any, error) {
		calls.Add(1)
		return "unexpected", nil
	}))
	if err != nil || v != "ok" || calls.Load() != 2 {
		t.Fatalf("cached handoff result = %v, %v, calls=%d; want ok, 2", v, err, calls.Load())
	}
}
