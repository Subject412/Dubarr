package arrgate

import (
	"container/list"
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Class selects one of the per-instance pacing buckets.
type Class int

const (
	// ClassNormal is the 60 requests/min bucket (burst 5) shared by arr
	// library polls, parse/identify requests and rescans.
	ClassNormal Class = iota
	// ClassLookup is the lookup bucket: 10 requests/min, burst 1 and
	// concurrency 1 per instance.
	ClassLookup
)

// Fixed central defaults for the per-instance request gate. These are code
// constants, not user settings.
const (
	DefaultNormalRatePerMinute = 60
	DefaultNormalBurst         = 5
	DefaultLookupRatePerMinute = 10
	DefaultLookupBurst         = 1
	DefaultLookupConcurrency   = 1
	DefaultLookupCacheTTL      = 10 * time.Minute
	DefaultLookupCacheLimit    = 1024
	DefaultRetryAfterCap       = 5 * time.Minute
	DefaultFailureBasePause    = time.Second
	DefaultFailureMaxPause     = 30 * time.Second
)

const (
	statusTooManyRequests = 429
	tokenEpsilon          = 1e-9
)

// Config configures a Gate. Production uses DefaultConfig; tests may override
// the fields (for example tiny rates and an injected Clock) and call New.
type Config struct {
	// NormalRate is tokens per second for the normal bucket
	// (default 60/min = 1 token/s).
	NormalRate float64
	// NormalBurst is the normal bucket's maximum stored tokens (default 5).
	NormalBurst int
	// LookupRate is tokens per second for the lookup bucket
	// (default 10/min = 1 token per 6s).
	LookupRate float64
	// LookupBurst is the lookup bucket's maximum stored tokens (default 1).
	LookupBurst int
	// LookupConcurrency is the maximum in-flight lookups per instance
	// (default 1).
	LookupConcurrency int
	// LookupCacheTTL is how long a successful lookup result stays cached
	// (default 10 min).
	LookupCacheTTL time.Duration
	// LookupCacheLimit bounds cached lookup entries (default 1024).
	LookupCacheLimit int
	// RetryAfterCap caps a caller-supplied Retry-After pause (default 5 min).
	RetryAfterCap time.Duration
	// FailureBasePause is the first pause after a 429/5xx without
	// Retry-After (default 1s); each consecutive failure doubles it.
	FailureBasePause time.Duration
	// FailureMaxPause caps the exponential pause (default 30s).
	FailureMaxPause time.Duration
	// Clock is the time/timer seam; nil means the real clock.
	Clock Clock
}

// Timer is the timer surface the gate needs.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// Clock is the injectable time source for the gate.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
}

type realClock struct{}

func (realClock) Now() time.Time { return time.Now() }

func (realClock) NewTimer(d time.Duration) Timer {
	return &realTimer{t: time.NewTimer(d)}
}

type realTimer struct {
	t *time.Timer
}

func (t *realTimer) C() <-chan time.Time { return t.t.C }

func (t *realTimer) Stop() bool { return t.t.Stop() }

// DefaultConfig returns the fixed central production defaults.
func DefaultConfig() Config {
	return Config{
		NormalRate:        DefaultNormalRatePerMinute / 60.0,
		NormalBurst:       DefaultNormalBurst,
		LookupRate:        DefaultLookupRatePerMinute / 60.0,
		LookupBurst:       DefaultLookupBurst,
		LookupConcurrency: DefaultLookupConcurrency,
		LookupCacheTTL:    DefaultLookupCacheTTL,
		LookupCacheLimit:  DefaultLookupCacheLimit,
		RetryAfterCap:     DefaultRetryAfterCap,
		FailureBasePause:  DefaultFailureBasePause,
		FailureMaxPause:   DefaultFailureMaxPause,
		Clock:             realClock{},
	}
}

func normalizeConfig(cfg Config) Config {
	def := DefaultConfig()
	if cfg.NormalRate <= 0 {
		cfg.NormalRate = def.NormalRate
	}
	if cfg.NormalBurst <= 0 {
		cfg.NormalBurst = def.NormalBurst
	}
	if cfg.LookupRate <= 0 {
		cfg.LookupRate = def.LookupRate
	}
	if cfg.LookupBurst <= 0 {
		cfg.LookupBurst = def.LookupBurst
	}
	if cfg.LookupConcurrency <= 0 {
		cfg.LookupConcurrency = def.LookupConcurrency
	}
	if cfg.LookupCacheTTL <= 0 {
		cfg.LookupCacheTTL = def.LookupCacheTTL
	}
	if cfg.LookupCacheLimit <= 0 {
		cfg.LookupCacheLimit = def.LookupCacheLimit
	}
	if cfg.RetryAfterCap <= 0 {
		cfg.RetryAfterCap = def.RetryAfterCap
	}
	if cfg.FailureBasePause <= 0 {
		cfg.FailureBasePause = def.FailureBasePause
	}
	if cfg.FailureMaxPause <= 0 {
		cfg.FailureMaxPause = def.FailureMaxPause
	}
	if cfg.Clock == nil {
		cfg.Clock = def.Clock
	}
	return cfg
}

// Gate is the per-instance request pacing gate. It is safe for concurrent use.
type Gate struct {
	cfg       Config
	clock     Clock
	mu        sync.Mutex
	instances map[string]*instance
}

// New builds a gate from cfg. Zero/negative values fall back to the defaults.
func New(cfg Config) *Gate {
	cfg = normalizeConfig(cfg)
	return &Gate{
		cfg:       cfg,
		clock:     cfg.Clock,
		instances: make(map[string]*instance),
	}
}

type priorityKey struct{}

// WithPriority marks ctx as an interactive request so its waiters are
// dispatched before background waiters in the same bucket, still paced.
func WithPriority(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if IsPriority(ctx) {
		return ctx
	}
	return context.WithValue(ctx, priorityKey{}, true)
}

// IsPriority reports whether ctx was marked by WithPriority.
func IsPriority(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	v, _ := ctx.Value(priorityKey{}).(bool)
	return v
}

// InstanceKey returns the canonical gate key for an arr instance: lower-cased
// canonical kind plus the normalised base URL (scheme/host lower-cased,
// trailing slash removed), for example "sonarr|http://sonarr:8989".
func InstanceKey(kind, baseURL string) string {
	kind = strings.ToLower(strings.TrimSpace(kind))
	raw := strings.TrimSpace(baseURL)
	if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
		u.Scheme = strings.ToLower(u.Scheme)
		u.Host = strings.ToLower(u.Host)
		u.Path = strings.TrimRight(u.Path, "/")
		if u.RawPath != "" {
			u.RawPath = strings.TrimRight(u.RawPath, "/")
		}
		return kind + "|" + u.String()
	}
	return kind + "|" + strings.TrimRight(raw, "/")
}

func (g *Gate) instanceLocked(key string) *instance {
	if inst, ok := g.instances[key]; ok {
		return inst
	}
	now := g.clock.Now()
	inst := &instance{
		key: key,
		normal: &bucket{
			class:  ClassNormal,
			tokens: float64(g.cfg.NormalBurst),
			last:   now,
		},
		lookup: &bucket{
			class:  ClassLookup,
			tokens: float64(g.cfg.LookupBurst),
			last:   now,
		},
		wake:     make(chan struct{}),
		cache:    newLookupCache(g.cfg.LookupCacheTTL, g.cfg.LookupCacheLimit),
		inflight: make(map[string]*lookupCall),
	}
	g.instances[key] = inst
	return inst
}

func (g *Gate) rateFor(class Class) float64 {
	if class == ClassLookup {
		return g.cfg.LookupRate
	}
	return g.cfg.NormalRate
}

func (g *Gate) burstFor(class Class) int {
	if class == ClassLookup {
		return g.cfg.LookupBurst
	}
	return g.cfg.NormalBurst
}

// Wait blocks until one request of class may be sent for instanceKey, or ctx
// is cancelled. It never drops a waiter. Waiters share the per-instance
// bucket; priority waiters are dispatched before background waiters (FIFO
// within each priority); a cancelled waiter is removed and returns ctx.Err().
func (g *Gate) Wait(ctx context.Context, instanceKey string, class Class) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	g.mu.Lock()
	inst := g.instanceLocked(instanceKey)
	g.mu.Unlock()
	return g.waitToken(ctx, inst, class)
}

func (g *Gate) waitToken(ctx context.Context, inst *instance, class Class) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w := &waiter{priority: IsPriority(ctx)}
	g.mu.Lock()
	if err := ctx.Err(); err != nil {
		g.mu.Unlock()
		return err
	}
	b := inst.bucketFor(class)
	b.insertWaiter(w)
	for {
		if err := ctx.Err(); err != nil {
			b.removeWaiter(w)
			inst.broadcastLocked()
			g.mu.Unlock()
			return err
		}
		now := g.clock.Now()
		rate := g.rateFor(class)
		b.refill(now, rate, g.burstFor(class))
		if b.head() == w && !now.Before(inst.pausedUntil) && b.canConsume() {
			b.consume()
			b.removeWaiter(w)
			inst.broadcastLocked()
			g.mu.Unlock()
			return nil
		}
		var timer Timer
		var timerC <-chan time.Time
		if b.head() == w {
			next := b.nextReady(now, rate)
			if inst.pausedUntil.After(next) {
				next = inst.pausedUntil
			}
			if next.After(now) {
				timer = g.clock.NewTimer(next.Sub(now))
				timerC = timer.C()
			}
		}
		wake := inst.wake
		g.mu.Unlock()

		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			g.mu.Lock()
			b.removeWaiter(w)
			inst.broadcastLocked()
			err := ctx.Err()
			g.mu.Unlock()
			if err == nil {
				err = context.Canceled
			}
			return err
		case <-wake:
			if timer != nil {
				timer.Stop()
			}
		case <-timerC:
		}
		g.mu.Lock()
	}
}

// Observe records the outcome of one HTTP exchange. A 429 or >=500 pauses the
// instance bucket until now+retryAfter (when supplied) or the exponential
// pause for the current failure streak. Other outcomes clear the failure
// streak. retryAfter is already parsed from the Retry-After header by the
// caller; it is capped at Config.RetryAfterCap.
func (g *Gate) Observe(instanceKey string, status int, retryAfter time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	inst := g.instanceLocked(instanceKey)
	now := g.clock.Now()
	if status == statusTooManyRequests || status >= 500 {
		inst.failureStreak++
		var pause time.Duration
		if retryAfter > 0 {
			pause = retryAfter
		} else {
			pause = failurePauseFor(inst.failureStreak, g.cfg.FailureBasePause, g.cfg.FailureMaxPause)
		}
		if pause > g.cfg.RetryAfterCap {
			pause = g.cfg.RetryAfterCap
		}
		if until := now.Add(pause); until.After(inst.pausedUntil) {
			inst.pausedUntil = until
		}
		inst.broadcastLocked()
		return
	}
	inst.failureStreak = 0
}

func failurePauseFor(streak int, base, max time.Duration) time.Duration {
	if streak < 1 {
		streak = 1
	}
	pause := base
	for i := 1; i < streak && pause < max; i++ {
		if pause > max/2 {
			pause = max
			break
		}
		pause *= 2
	}
	if pause > max {
		pause = max
	}
	return pause
}

// DoLookup serves a cached lookup result or runs fn under the lookup class and
// the per-instance concurrency-1 slot, caching a successful result. Identical
// concurrent cache keys run fn once (single-flight). The returned value is the
// value fn returned.
//
// DoLookup acquires the lookup token and concurrency slot itself; fn performs
// the HTTP exchange and calls Observe, and must not call Wait again for that
// request. An empty cacheKey is never cached. Errors are not cached. If the
// leader's context is cancelled while identical callers are waiting, the
// waiting callers take over the lookup instead of inheriting that cancellation.
func (g *Gate) DoLookup(ctx context.Context, instanceKey, cacheKey string, fn func(context.Context) (any, error)) (any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if fn == nil {
		return nil, errors.New("arrgate: nil lookup function")
	}

	g.mu.Lock()
	inst := g.instanceLocked(instanceKey)
	if cacheKey == "" {
		g.mu.Unlock()
		return g.runLookup(ctx, inst, fn)
	}
	g.mu.Unlock()

	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		g.mu.Lock()
		now := g.clock.Now()
		if value, ok := inst.cache.get(cacheKey, now); ok {
			g.mu.Unlock()
			return value, nil
		}
		if call, ok := inst.inflight[cacheKey]; ok {
			call.waiters++
			g.mu.Unlock()
			select {
			case <-call.done:
				if errors.Is(call.err, errLeaderCanceled) {
					continue
				}
				return call.val, call.err
			case <-ctx.Done():
				g.mu.Lock()
				call.waiters--
				g.mu.Unlock()
				return nil, ctx.Err()
			}
		}
		call := &lookupCall{done: make(chan struct{})}
		inst.inflight[cacheKey] = call
		g.mu.Unlock()
		return g.runLeaderLookup(ctx, inst, cacheKey, call, fn)
	}
}

var (
	errLookupAborted  = errors.New("arrgate: lookup aborted before completion")
	errLeaderCanceled = errors.New("arrgate: lookup leader canceled")
)

// runLeaderLookup finalizes the inflight entry even when fn panics, so a
// panicking lookup cannot wedge the cache key or leave followers blocked.
func (g *Gate) runLeaderLookup(ctx context.Context, inst *instance, cacheKey string, call *lookupCall, fn func(context.Context) (any, error)) (any, error) {
	var value any
	var err error
	completed := false
	defer func() {
		if !completed {
			err = errLookupAborted
		}
		g.finishLookup(ctx, inst, cacheKey, call, value, err, completed)
	}()
	value, err = g.runLookup(ctx, inst, fn)
	completed = true
	return value, err
}

func (g *Gate) finishLookup(ctx context.Context, inst *instance, cacheKey string, call *lookupCall, value any, err error, completed bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	// If this caller was cancelled while identical callers are still waiting,
	// hand the lookup to them instead of propagating one caller's cancellation.
	if completed && err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()) && call.waiters > 0 {
		call.val = nil
		call.err = errLeaderCanceled
		delete(inst.inflight, cacheKey)
		close(call.done)
		return
	}
	call.val = value
	call.err = err
	if err == nil {
		inst.cache.put(cacheKey, value, g.clock.Now())
	}
	delete(inst.inflight, cacheKey)
	close(call.done)
}

func (g *Gate) runLookup(ctx context.Context, inst *instance, fn func(context.Context) (any, error)) (any, error) {
	if err := g.acquireLookupSlot(ctx, inst); err != nil {
		return nil, err
	}
	defer g.releaseLookupSlot(inst)
	if err := g.waitToken(ctx, inst, ClassLookup); err != nil {
		return nil, err
	}
	return fn(ctx)
}

func (g *Gate) acquireLookupSlot(ctx context.Context, inst *instance) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	w := &slotWaiter{priority: IsPriority(ctx)}
	g.mu.Lock()
	if err := ctx.Err(); err != nil {
		g.mu.Unlock()
		return err
	}
	inst.insertSlotWaiter(w)
	for {
		if err := ctx.Err(); err != nil {
			inst.removeSlotWaiter(w)
			inst.broadcastLocked()
			g.mu.Unlock()
			return err
		}
		if inst.slotWaiters[0] == w && inst.inFlight < g.cfg.LookupConcurrency {
			inst.inFlight++
			inst.removeSlotWaiter(w)
			inst.broadcastLocked()
			g.mu.Unlock()
			return nil
		}
		wake := inst.wake
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			g.mu.Lock()
			inst.removeSlotWaiter(w)
			inst.broadcastLocked()
			err := ctx.Err()
			g.mu.Unlock()
			if err == nil {
				err = context.Canceled
			}
			return err
		case <-wake:
			g.mu.Lock()
		}
	}
}

func (g *Gate) releaseLookupSlot(inst *instance) {
	g.mu.Lock()
	if inst.inFlight > 0 {
		inst.inFlight--
	}
	inst.broadcastLocked()
	g.mu.Unlock()
}

type instance struct {
	key           string
	normal        *bucket
	lookup        *bucket
	pausedUntil   time.Time
	failureStreak int
	wake          chan struct{}

	inFlight    int
	slotWaiters []*slotWaiter

	cache    *lookupCache
	inflight map[string]*lookupCall
}

func (inst *instance) bucketFor(class Class) *bucket {
	if class == ClassLookup {
		return inst.lookup
	}
	return inst.normal
}

// broadcastLocked wakes every waiter/observer on this instance. g.mu must be
// held by the caller.
func (inst *instance) broadcastLocked() {
	close(inst.wake)
	inst.wake = make(chan struct{})
}

func (inst *instance) insertSlotWaiter(w *slotWaiter) {
	if !w.priority {
		inst.slotWaiters = append(inst.slotWaiters, w)
		return
	}
	idx := 0
	for idx < len(inst.slotWaiters) && inst.slotWaiters[idx].priority {
		idx++
	}
	inst.slotWaiters = append(inst.slotWaiters, nil)
	copy(inst.slotWaiters[idx+1:], inst.slotWaiters[idx:])
	inst.slotWaiters[idx] = w
}

func (inst *instance) removeSlotWaiter(w *slotWaiter) {
	for i, cur := range inst.slotWaiters {
		if cur == w {
			copy(inst.slotWaiters[i:], inst.slotWaiters[i+1:])
			inst.slotWaiters[len(inst.slotWaiters)-1] = nil
			inst.slotWaiters = inst.slotWaiters[:len(inst.slotWaiters)-1]
			return
		}
	}
}

type waiter struct {
	priority bool
}

type slotWaiter struct {
	priority bool
}

type bucket struct {
	class   Class
	tokens  float64
	last    time.Time
	waiters []*waiter
}

func (b *bucket) refill(now time.Time, rate float64, burst int) {
	if b.last.IsZero() {
		b.last = now
	} else if now.After(b.last) {
		b.tokens += now.Sub(b.last).Seconds() * rate
		b.last = now
	}
	if max := float64(burst); b.tokens > max {
		b.tokens = max
	}
	if b.tokens < 0 {
		b.tokens = 0
	}
}

func (b *bucket) canConsume() bool { return b.tokens >= 1-tokenEpsilon }

func (b *bucket) consume() {
	b.tokens--
	if b.tokens < 0 {
		b.tokens = 0
	}
}

func (b *bucket) nextReady(now time.Time, rate float64) time.Time {
	if b.canConsume() {
		return now
	}
	if rate <= 0 {
		return now
	}
	deficit := 1 - b.tokens
	if deficit <= 0 {
		return now
	}
	d := time.Duration(deficit / rate * float64(time.Second))
	if d < time.Nanosecond {
		d = time.Nanosecond
	}
	return now.Add(d)
}

func (b *bucket) insertWaiter(w *waiter) {
	if !w.priority {
		b.waiters = append(b.waiters, w)
		return
	}
	idx := 0
	for idx < len(b.waiters) && b.waiters[idx].priority {
		idx++
	}
	b.waiters = append(b.waiters, nil)
	copy(b.waiters[idx+1:], b.waiters[idx:])
	b.waiters[idx] = w
}

func (b *bucket) removeWaiter(w *waiter) {
	for i, cur := range b.waiters {
		if cur == w {
			copy(b.waiters[i:], b.waiters[i+1:])
			b.waiters[len(b.waiters)-1] = nil
			b.waiters = b.waiters[:len(b.waiters)-1]
			return
		}
	}
}

func (b *bucket) head() *waiter {
	if len(b.waiters) == 0 {
		return nil
	}
	return b.waiters[0]
}

type lookupCall struct {
	done    chan struct{}
	val     any
	err     error
	waiters int
}

type cacheEntry struct {
	key     string
	value   any
	expires time.Time
	elem    *list.Element
}

type lookupCache struct {
	ttl     time.Duration
	limit   int
	ll      *list.List
	entries map[string]*cacheEntry
}

func newLookupCache(ttl time.Duration, limit int) *lookupCache {
	return &lookupCache{
		ttl:     ttl,
		limit:   limit,
		ll:      list.New(),
		entries: make(map[string]*cacheEntry, limit),
	}
}

func (c *lookupCache) get(key string, now time.Time) (any, bool) {
	e, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	if !now.Before(e.expires) {
		c.remove(e)
		return nil, false
	}
	c.ll.MoveToFront(e.elem)
	return e.value, true
}

func (c *lookupCache) put(key string, value any, now time.Time) {
	if c.limit <= 0 {
		return
	}
	expires := now.Add(c.ttl)
	if e, ok := c.entries[key]; ok {
		e.value = value
		e.expires = expires
		c.ll.MoveToFront(e.elem)
		return
	}
	e := &cacheEntry{key: key, value: value, expires: expires}
	e.elem = c.ll.PushFront(e)
	c.entries[key] = e
	for len(c.entries) > c.limit {
		oldest := c.ll.Back()
		if oldest == nil {
			break
		}
		c.remove(oldest.Value.(*cacheEntry))
	}
}

func (c *lookupCache) remove(e *cacheEntry) {
	c.ll.Remove(e.elem)
	delete(c.entries, e.key)
}
