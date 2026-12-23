// Package progress provides in-memory, process-local live progress for running
// extraction, sync and preview work. It is observability only: nothing here is
// persisted, and writing progress can never fail a job.
package progress

import (
	"math"
	"sync"
	"time"
)

// Kind names the product surface a progress entry belongs to.
type Kind string

const (
	KindExtract Kind = "extract"
	KindSync    Kind = "sync"
	KindPreview Kind = "preview"
)

// Snapshot is the wire shape of a progress entry. Optional numeric fields are
// pointers so zero is distinguishable and omitted when absent.
type Snapshot struct {
	Phase      string   `json:"phase"`
	Label      string   `json:"label"`
	Percent    *float64 `json:"percent,omitempty"`
	Done       *int     `json:"done,omitempty"`
	Total      *int     `json:"total,omitempty"`
	BytesDone  *int64   `json:"bytes_done,omitempty"`
	BytesTotal *int64   `json:"bytes_total,omitempty"`
	UpdatedAt  string   `json:"updated_at"`
}

// Key identifies one progress entry.
type Key struct {
	Kind  Kind
	JobID int64
	Scene int
}

const (
	defaultMinInterval = time.Second
	// defaultStaleAfter is a defensive guard, not a phase timer: workers Clear
	// on completion, failure, requeue and panic, and a process restart empties
	// the map. Long silent tool phases (measured ~29-42 s before extraction
	// samples, ~105 s between analysis start and the first checkpoint burst)
	// must keep their last label rather than dropping the UI to fallback.
	defaultStaleAfter = 5 * time.Minute
	maxActivePercent  = 99.0
)

// Option configures a Registry (tests inject a clock, interval and TTL).
type Option func(*Registry)

// WithClock injects the time source used for throttling and staleness.
func WithClock(now func() time.Time) Option {
	return func(r *Registry) {
		if now != nil {
			r.now = now
		}
	}
}

// WithMinInterval sets the minimum time between published samples per key.
func WithMinInterval(d time.Duration) Option {
	return func(r *Registry) {
		if d > 0 {
			r.minInterval = d
		}
	}
}

// WithStaleAfter sets how long an entry survives without updates (default
// defaultStaleAfter). Staleness is measured from the last accepted mutation.
func WithStaleAfter(d time.Duration) Option {
	return func(r *Registry) {
		if d > 0 {
			r.staleAfter = d
		}
	}
}

// Registry holds in-memory progress entries keyed by Kind/job/scene.
type Registry struct {
	mu          sync.RWMutex
	entries     map[Key]*entry
	now         func() time.Time
	minInterval time.Duration
	staleAfter  time.Duration
}

// New returns a Registry with the given options.
func New(opts ...Option) *Registry {
	r := &Registry{
		entries:     make(map[Key]*entry),
		now:         time.Now,
		minInterval: defaultMinInterval,
		staleAfter:  defaultStaleAfter,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}
	return r
}

var defaultRegistry = New()

// Default returns the process-wide singleton registry.
func Default() *Registry { return defaultRegistry }

// Handle is a writer for one progress entry. All methods are safe for
// concurrent callers, and a nil Handle is not used by callers.
type Handle struct {
	reg *Registry
	key Key
	e   *entry
}

// entry is the mutable state of one key. Its mutex guards both the live values
// and the published copy; callers may write from parallel workers.
type entry struct {
	mu sync.Mutex

	// Live (latest accepted) values.
	phase         string
	label         string
	hasPercent    bool
	percent       float64
	hasDone       bool
	done          int
	total         int
	hasBytesDone  bool
	bytesDone     int64
	hasBytesTotal bool
	bytesTotal    int64
	hasTotal      bool

	// updatedAt tracks the last accepted mutation (staleness).
	// lastPublish/dirty drive the 1 s throttle.
	updatedAt   time.Time
	lastPublish time.Time
	dirty       bool

	// Published copy returned by Snapshot.
	pubPhase         string
	pubLabel         string
	pubHasPercent    bool
	pubPercent       float64
	pubHasDone       bool
	pubDone          int
	pubHasTotal      bool
	pubTotal         int
	pubHasBytesDone  bool
	pubBytesDone     int64
	pubHasBytesTotal bool
	pubBytesTotal    int64
	pubUpdatedAt     time.Time
}

// publish copies the live values into the published snapshot. valueAt is the
// time the published values were accepted (updated_at), while publishAt is when
// they were actually published (drives the throttle).
func (e *entry) publish(publishAt, valueAt time.Time) {
	e.pubPhase = e.phase
	e.pubLabel = e.label
	e.pubHasPercent = e.hasPercent
	e.pubPercent = e.percent
	e.pubHasDone = e.hasDone
	e.pubDone = e.done
	e.pubHasTotal = e.hasTotal
	e.pubTotal = e.total
	e.pubHasBytesDone = e.hasBytesDone
	e.pubBytesDone = e.bytesDone
	e.pubHasBytesTotal = e.hasBytesTotal
	e.pubBytesTotal = e.bytesTotal
	e.pubUpdatedAt = valueAt
	e.lastPublish = publishAt
	e.dirty = false
}

// accept records a mutation and publishes immediately or queues it as pending.
// Caller holds e.mu.
func (e *entry) accept(now time.Time, minInterval time.Duration) {
	e.updatedAt = now
	if e.lastPublish.IsZero() || now.Sub(e.lastPublish) >= minInterval {
		e.publish(now, now)
		return
	}
	e.dirty = true
}

// Begin creates or replaces the entry for key and returns its handle.
func (r *Registry) Begin(kind Kind, jobID int64, scene int) *Handle {
	key := Key{Kind: kind, JobID: jobID, Scene: scene}
	now := r.now()
	e := &entry{updatedAt: now, pubUpdatedAt: now}
	r.mu.Lock()
	if r.entries == nil {
		r.entries = make(map[Key]*entry)
	}
	r.entries[key] = e
	r.mu.Unlock()
	return &Handle{reg: r, key: key, e: e}
}

// Find returns the handle for key if an entry exists and is fresh. It never
// creates an entry.
func (r *Registry) Find(kind Kind, jobID int64, scene int) *Handle {
	key := Key{Kind: kind, JobID: jobID, Scene: scene}
	now := r.now()
	r.mu.RLock()
	defer r.mu.RUnlock()
	e := r.entries[key]
	if e == nil {
		return nil
	}
	e.mu.Lock()
	stale := now.Sub(e.updatedAt) > r.staleAfter
	e.mu.Unlock()
	if stale {
		return nil
	}
	return &Handle{reg: r, key: key, e: e}
}

// Snapshot returns a copy of the published snapshot for key. Stale entries are
// treated as absent. A pending throttled sample is flushed once due.
func (r *Registry) Snapshot(kind Kind, jobID int64, scene int) (Snapshot, bool) {
	key := Key{Kind: kind, JobID: jobID, Scene: scene}
	now := r.now()
	r.mu.RLock()
	defer r.mu.RUnlock()
	e := r.entries[key]
	if e == nil {
		return Snapshot{}, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if now.Sub(e.updatedAt) > r.staleAfter {
		return Snapshot{}, false
	}
	if e.dirty && (e.lastPublish.IsZero() || now.Sub(e.lastPublish) >= r.minInterval) {
		e.publish(now, e.updatedAt)
	}
	if e.pubPhase == "" || e.pubLabel == "" {
		return Snapshot{}, false
	}
	return e.snapshotLocked(), true
}

func (e *entry) snapshotLocked() Snapshot {
	s := Snapshot{
		Phase:     e.pubPhase,
		Label:     e.pubLabel,
		UpdatedAt: e.pubUpdatedAt.UTC().Format(time.RFC3339),
	}
	if e.pubHasPercent {
		v := e.pubPercent
		s.Percent = &v
	}
	if e.pubHasDone {
		v := e.pubDone
		s.Done = &v
	}
	if e.pubHasTotal {
		v := e.pubTotal
		s.Total = &v
	}
	if e.pubHasBytesDone {
		v := e.pubBytesDone
		s.BytesDone = &v
	}
	if e.pubHasBytesTotal {
		v := e.pubBytesTotal
		s.BytesTotal = &v
	}
	return s
}

// Clear removes the entry for key.
func (r *Registry) Clear(kind Kind, jobID int64, scene int) {
	key := Key{Kind: kind, JobID: jobID, Scene: scene}
	r.mu.Lock()
	delete(r.entries, key)
	r.mu.Unlock()
}

// Phase starts a new phase with the given human label. A different phase name
// resets per-phase percent/count/bytes and publishes immediately. The same
// phase name only publishes immediately when the label text actually changes;
// repeated identical calls go through the normal throttle.
func (h *Handle) Phase(phase, label string) {
	now := h.reg.now()
	e := h.e
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.phase != phase {
		e.phase = phase
		e.label = label
		e.hasPercent = false
		e.percent = 0
		e.hasDone = false
		e.done = 0
		e.total = 0
		e.hasTotal = false
		e.hasBytesDone = false
		e.bytesDone = 0
		e.hasBytesTotal = false
		e.bytesTotal = 0
		e.updatedAt = now
		e.publish(now, now)
		return
	}
	if e.label != label {
		e.label = label
		e.updatedAt = now
		e.publish(now, now)
		return
	}
	e.accept(now, h.reg.minInterval)
}

// Label updates the human sentence for the current phase, publishing
// immediately only when the text actually changes; repeated identical calls go
// through the normal throttle.
func (h *Handle) Label(label string) {
	now := h.reg.now()
	e := h.e
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.label != label {
		e.label = label
		e.updatedAt = now
		e.publish(now, now)
		return
	}
	e.accept(now, h.reg.minInterval)
}

// Percent reports a phase-relative 0..99 percent. Values below 0 clamp to 0,
// values above 99 clamp to 99, and lower samples within a phase are ignored.
func (h *Handle) Percent(percent float64) {
	if math.IsNaN(percent) || math.IsInf(percent, 0) {
		return
	}
	percent = clampPercent(percent)
	now := h.reg.now()
	e := h.e
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.hasPercent && percent < e.percent {
		return
	}
	e.hasPercent = true
	e.percent = percent
	e.accept(now, h.reg.minInterval)
}

// Count sets done/total and derives percent. Lower done samples within a phase
// are ignored; percent never decreases within a phase.
func (h *Handle) Count(done, total int) {
	if done < 0 {
		done = 0
	}
	if total < 0 {
		total = 0
	}
	now := h.reg.now()
	e := h.e
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.hasDone && done < e.done {
		return
	}
	e.hasDone = true
	e.done = done
	e.hasTotal = true
	e.total = total
	if total > 0 {
		e.raisePercent(float64(done) / float64(total) * 100)
	}
	e.accept(now, h.reg.minInterval)
}

// Bytes sets bytes done/total and derives percent. Lower byte samples within a
// phase are ignored; percent never decreases within a phase.
func (h *Handle) Bytes(done, total int64) {
	if done < 0 || total < 0 {
		return
	}
	now := h.reg.now()
	e := h.e
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.hasBytesDone && done < e.bytesDone {
		return
	}
	e.hasBytesDone = true
	e.bytesDone = done
	e.hasBytesTotal = true
	e.bytesTotal = total
	if total > 0 {
		e.raisePercent(float64(done) / float64(total) * 100)
	}
	e.accept(now, h.reg.minInterval)
}

// SetBytesTotal keeps the accumulated bytes_done and sets the total, deriving
// percent when bytes_done is known.
func (h *Handle) SetBytesTotal(total int64) {
	if total < 0 {
		total = 0
	}
	now := h.reg.now()
	e := h.e
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hasBytesTotal = true
	e.bytesTotal = total
	if e.hasBytesDone && total > 0 {
		e.raisePercent(float64(e.bytesDone) / float64(total) * 100)
	}
	e.accept(now, h.reg.minInterval)
}

// AddBytes accumulates bytes_done and publishes at most once per MinInterval.
func (h *Handle) AddBytes(delta int64) {
	if delta <= 0 {
		return
	}
	now := h.reg.now()
	e := h.e
	e.mu.Lock()
	defer e.mu.Unlock()
	e.hasBytesDone = true
	e.bytesDone += delta
	if e.hasBytesTotal && e.bytesTotal > 0 {
		e.raisePercent(float64(e.bytesDone) / float64(e.bytesTotal) * 100)
	}
	e.accept(now, h.reg.minInterval)
}

// raisePercent raises the phase percent monotonically, capped at 99. Caller
// holds e.mu.
func (e *entry) raisePercent(p float64) {
	p = clampPercent(p)
	if e.hasPercent && p <= e.percent {
		return
	}
	e.hasPercent = true
	e.percent = p
}

// Clear removes this handle's entry. It does nothing if a newer Begin has
// replaced the entry for the same key.
func (h *Handle) Clear() {
	h.reg.mu.Lock()
	if h.reg.entries[h.key] == h.e {
		delete(h.reg.entries, h.key)
	}
	h.reg.mu.Unlock()
}

func clampPercent(p float64) float64 {
	if p < 0 {
		return 0
	}
	if p > maxActivePercent {
		return maxActivePercent
	}
	return p
}
