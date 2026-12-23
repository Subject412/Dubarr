package libraryimport

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arrgate"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// AutoMatchStatus is the live indicator published by the continuous auto-match
// worker and served as `auto_match` on GET /api/watch/files. Active is true
// while a row is being processed or at least one eligible row is due now;
// Queued counts the eligible due unmatched pending rows, including the row in
// flight. Rows waiting on the retry schedule are not active and not counted.
type AutoMatchStatus struct {
	Active bool `json:"active"`
	Queued int  `json:"queued"`
}

const (
	autoMatchGapOne     = time.Minute
	autoMatchGapTwo     = 10 * time.Minute
	autoMatchGapThree   = time.Hour
	autoMatchGapCap     = 24 * time.Hour
	autoMatchErrorRetry = time.Second
)

// autoMatchRetryGap is the retry schedule after a recorded attempt count:
// 1 min after the first attempt, 10 min after the second, 1 h after the third,
// and a 24 h cap from the fourth on. Zero (or negative) attempts is due
// immediately.
func autoMatchRetryGap(attempts int) time.Duration {
	switch {
	case attempts <= 0:
		return 0
	case attempts == 1:
		return autoMatchGapOne
	case attempts == 2:
		return autoMatchGapTwo
	case attempts == 3:
		return autoMatchGapThree
	default:
		return autoMatchGapCap
	}
}

// autoMatchDue reports whether one eligible row is due at now. An empty or
// unparseable last-attempt timestamp or zero attempts is due immediately;
// otherwise the row is due once autoMatchRetryGap(attempts) has elapsed since
// the last recorded attempt.
func autoMatchDue(row store.AutoMatchRowState, now time.Time) bool {
	if row.Attempts <= 0 {
		return true
	}
	last, ok := store.ParseTimestamp(strings.TrimSpace(row.LastAttempt))
	if !ok {
		return true
	}
	return !now.Before(last.Add(autoMatchRetryGap(row.Attempts)))
}

// autoMatchNextWait is how long the worker may sleep until the earliest
// backed-off row becomes due. Zero means no future row is known (wait on the
// wake channel only). A due row still present (for example because a retry
// write failed) bounds the wait to the short error retry so the worker neither
// spins nor stalls behind a database fault.
func autoMatchNextWait(rows []store.AutoMatchRowState, now time.Time) time.Duration {
	var earliest time.Duration
	consider := func(wait time.Duration) {
		if wait <= 0 {
			return
		}
		if earliest == 0 || wait < earliest {
			earliest = wait
		}
	}
	for _, row := range rows {
		if autoMatchDue(row, now) {
			consider(autoMatchErrorRetry)
			continue
		}
		last, ok := store.ParseTimestamp(strings.TrimSpace(row.LastAttempt))
		if !ok {
			consider(autoMatchErrorRetry)
			continue
		}
		consider(last.Add(autoMatchRetryGap(row.Attempts)).Sub(now))
	}
	return earliest
}

// realAutoMatchClock is the production clock seam for the worker.
type realAutoMatchClock struct{}

func (realAutoMatchClock) Now() time.Time { return time.Now() }

func (realAutoMatchClock) NewTimer(d time.Duration) arrgate.Timer {
	return &realAutoMatchTimer{timer: time.NewTimer(d)}
}

type realAutoMatchTimer struct{ timer *time.Timer }

func (t *realAutoMatchTimer) C() <-chan time.Time { return t.timer.C }

func (t *realAutoMatchTimer) Stop() bool { return t.timer.Stop() }

func (s *Service) autoMatchClockOrReal() arrgate.Clock {
	if s != nil && s.autoMatchClock != nil {
		return s.autoMatchClock
	}
	return realAutoMatchClock{}
}

func (s *Service) autoMatchWakeChan() chan struct{} {
	s.autoMatchWakeOnce.Do(func() {
		s.autoMatchWake = make(chan struct{}, 1)
	})
	return s.autoMatchWake
}

// WakeAutoMatch requests an immediate worker scan. It is safe to call
// concurrently from any goroutine and never blocks: a wake arriving while one
// is pending coalesces into it.
func (s *Service) WakeAutoMatch() {
	if s == nil {
		return
	}
	select {
	case s.autoMatchWakeChan() <- struct{}{}:
	default:
	}
}

func (s *Service) currentAutoMatchStatus() AutoMatchStatus {
	if s == nil {
		return AutoMatchStatus{}
	}
	if snapshot := s.autoMatchStatus.Load(); snapshot != nil {
		return *snapshot
	}
	return AutoMatchStatus{}
}

func (s *Service) publishAutoMatchStatus(active bool, queued int) {
	if s == nil {
		return
	}
	s.autoMatchStatus.Store(&AutoMatchStatus{Active: active, Queued: queued})
}

// StartAutoMatch starts the single continuous auto-match worker and returns a
// stop function that cancels it and waits for the current attempt to finish.
// It is safe to call concurrently; repeated calls while the worker runs share
// the same worker and stop function. The worker also stops when ctx is
// cancelled. Its status stays the zero value until the first scan and returns
// to zero when it stops.
func (s *Service) StartAutoMatch(ctx context.Context) func() {
	noop := func() {}
	if s == nil || s.store == nil || s.store.DB == nil {
		return noop
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.autoMatchMu.Lock()
	if s.autoMatchCancel != nil && s.autoMatchDone != nil {
		cancel, done := s.autoMatchCancel, s.autoMatchDone
		s.autoMatchMu.Unlock()
		return func() {
			cancel()
			<-done
		}
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	s.autoMatchCancel = cancel
	s.autoMatchDone = done
	s.autoMatchStatus.Store(nil)
	s.autoMatchMu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Default().Warn("library-import auto-match: worker panicked",
					"component", "library-import", "panic", r)
			}
			s.publishAutoMatchStatus(false, 0)
			s.autoMatchMu.Lock()
			if s.autoMatchDone == done {
				s.autoMatchCancel = nil
				s.autoMatchDone = nil
			}
			s.autoMatchMu.Unlock()
			close(done)
		}()
		s.runAutoMatchWorker(runCtx)
	}()
	return func() {
		cancel()
		<-done
	}
}

// runAutoMatchWorker is the worker loop: list all eligible rows, attempt every
// due row in id order (recording the attempt before parsing), publish the
// status snapshot around each row, then wait for the wake channel or the
// earliest retry deadline and re-list.
func (s *Service) runAutoMatchWorker(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}
		rows, err := s.store.ListAutoMatchCandidates(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Default().Warn("library-import auto-match: could not list candidates",
				"component", "library-import", "error", err)
			s.publishAutoMatchStatus(false, 0)
			if !s.waitAutoMatch(ctx, autoMatchErrorRetry) {
				return
			}
			continue
		}
		now := s.autoMatchClockOrReal().Now()
		due := make([]store.AutoMatchRowState, 0, len(rows))
		for _, row := range rows {
			if autoMatchDue(row, now) {
				due = append(due, row)
			}
		}
		if len(due) == 0 {
			s.publishAutoMatchStatus(false, 0)
			if !s.waitAutoMatch(ctx, autoMatchNextWait(rows, now)) {
				return
			}
			continue
		}
		s.publishAutoMatchStatus(true, len(due))
		failed := false
		for i, row := range due {
			if ctx.Err() != nil {
				return
			}
			remaining := len(due) - i
			s.publishAutoMatchStatus(true, remaining)
			now = s.autoMatchClockOrReal().Now()
			applied, markErr := s.store.MarkAutoMatchAttempt(ctx, row.ID, now)
			if markErr != nil {
				if ctx.Err() != nil {
					return
				}
				slog.Default().Warn("library-import auto-match: could not record attempt",
					"component", "library-import", "import_id", row.ID, "error", markErr)
				failed = true
				s.publishAutoMatchStatus(true, remaining)
				continue
			}
			if !applied {
				s.publishAutoMatchStatus(i+1 < len(due), remaining-1)
				continue
			}
			if err := s.AutoMatch(ctx, row.ID); err != nil && ctx.Err() == nil {
				slog.Default().Warn("library-import auto-match: attempt failed",
					"component", "library-import", "import_id", row.ID, "error", err)
			}
			s.publishAutoMatchStatus(i+1 < len(due), remaining-1)
		}
		if failed {
			if !s.waitAutoMatch(ctx, autoMatchErrorRetry) {
				return
			}
		}
	}
}

// waitAutoMatch waits for a wake signal or, when wait is positive, for the
// injected clock timer. It returns false when ctx was cancelled.
func (s *Service) waitAutoMatch(ctx context.Context, wait time.Duration) bool {
	var timer arrgate.Timer
	var timerC <-chan time.Time
	if wait > 0 {
		timer = s.autoMatchClockOrReal().NewTimer(wait)
		timerC = timer.C()
		defer timer.Stop()
	}
	select {
	case <-ctx.Done():
		return false
	case <-s.autoMatchWakeChan():
		return true
	case <-timerC:
		return true
	}
}
