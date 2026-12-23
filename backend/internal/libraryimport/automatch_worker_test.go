package libraryimport

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr/arrmock"
	"github.com/Subject412/dubarr/backend/internal/arrgate"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// testClock is the deterministic arrgate.Clock seam used by both the worker
// tests and the gate-wired identify test. Every NewTimer is recorded and only
// Advance fires the timers whose deadline has passed.
type testClock struct {
	mu       sync.Mutex
	now      time.Time
	timers   []*testTimer
	nowCalls int
}

func newTestClock(now time.Time) *testClock {
	return &testClock{now: now}
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nowCalls++
	return c.now
}

func (c *testClock) NowCalls() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nowCalls
}

func (c *testClock) NewTimer(d time.Duration) arrgate.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &testTimer{
		clock:    c,
		deadline: c.now.Add(d),
		ch:       make(chan time.Time, 1),
	}
	if d <= 0 {
		t.fired = true
		t.ch <- c.now
		return t
	}
	c.timers = append(c.timers, t)
	return t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	now := c.now
	active := c.timers[:0]
	for _, t := range c.timers {
		if t.stopped || t.fired {
			continue
		}
		if t.deadline.After(now) {
			active = append(active, t)
			continue
		}
		t.fired = true
		t.ch <- t.deadline
	}
	c.timers = active
}

func (c *testClock) pendingDeadlines() []time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]time.Time, 0, len(c.timers))
	for _, t := range c.timers {
		if !t.stopped && !t.fired {
			out = append(out, t.deadline)
		}
	}
	return out
}

type testTimer struct {
	clock    *testClock
	deadline time.Time
	ch       chan time.Time
	stopped  bool
	fired    bool
}

func (t *testTimer) C() <-chan time.Time { return t.ch }

func (t *testTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

func waitForCondition(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func waitForClockDeadline(t *testing.T, clk *testClock, want time.Time) {
	t.Helper()
	waitForCondition(t, fmt.Sprintf("timer at %s", want.UTC().Format(time.RFC3339)), func() bool {
		for _, d := range clk.pendingDeadlines() {
			if d.Equal(want) {
				return true
			}
		}
		return false
	})
}

func testClockTime() time.Time {
	return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
}

// heldParseServer is a fake arr instance whose first parse request blocks on
// a barrier until the test releases it, so worker overlap/status tests never
// depend on a real-time delay window.
type heldParseServer struct {
	server      *httptest.Server
	started     chan struct{}
	release     chan struct{}
	startOnce   sync.Once
	releaseOnce sync.Once
	calls       atomic.Int64
}

func newHeldParseServer(t *testing.T) *heldParseServer {
	t.Helper()
	s := &heldParseServer{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/parse") {
			s.calls.Add(1)
			s.startOnce.Do(func() {
				close(s.started)
				<-s.release
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(func() {
		s.releaseAll()
		s.server.Close()
	})
	return s
}

func (s *heldParseServer) releaseAll() {
	s.releaseOnce.Do(func() { close(s.release) })
}

func (h *identifyHarness) pointRadarrAt(t *testing.T, baseURL string) {
	t.Helper()
	if _, err := h.db.Exec(`UPDATE arr_instances SET base_url = ? WHERE id = ?`, baseURL, h.instID); err != nil {
		t.Fatalf("point radarr instance at test server: %v", err)
	}
}

func (h *identifyHarness) useTestClock(t *testing.T) *testClock {
	t.Helper()
	clk := newTestClock(testClockTime())
	h.svc.autoMatchClock = clk
	return clk
}

func (h *identifyHarness) startWorker(t *testing.T) func() {
	t.Helper()
	stop := h.svc.StartAutoMatch(context.Background())
	t.Cleanup(stop)
	return stop
}

func autoMatchAttemptsFor(t *testing.T, db *sql.DB, id int64) (int, string) {
	t.Helper()
	var attempts int
	var last string
	if err := db.QueryRow(
		`SELECT auto_match_attempts, COALESCE(auto_match_last_attempt_at, '') FROM import_queue WHERE id = ?`,
		id).Scan(&attempts, &last); err != nil {
		t.Fatalf("read auto-match attempts for %d: %v", id, err)
	}
	return attempts, last
}

func setAutoMatchAttempts(t *testing.T, db *sql.DB, id int64, attempts int, last string) {
	t.Helper()
	var at any
	if last != "" {
		at = last
	}
	if _, err := db.Exec(
		`UPDATE import_queue SET auto_match_attempts = ?, auto_match_last_attempt_at = ? WHERE id = ?`,
		attempts, at, id); err != nil {
		t.Fatalf("set auto-match attempts for %d: %v", id, err)
	}
}

func sqliteUTC(at time.Time) string {
	return at.UTC().Format("2006-01-02 15:04:05")
}

// TestAutoMatchRetryGapTable pins the persisted backoff schedule: 1 min after
// the first attempt, 10 min after the second, 1 h after the third and a 24 h
// cap from the fourth on.
func TestAutoMatchRetryGapTable(t *testing.T) {
	tests := []struct {
		attempts int
		want     time.Duration
	}{
		{attempts: -1, want: 0},
		{attempts: 0, want: 0},
		{attempts: 1, want: time.Minute},
		{attempts: 2, want: 10 * time.Minute},
		{attempts: 3, want: time.Hour},
		{attempts: 4, want: 24 * time.Hour},
		{attempts: 5, want: 24 * time.Hour},
		{attempts: 100, want: 24 * time.Hour},
	}
	for _, tt := range tests {
		if got := autoMatchRetryGap(tt.attempts); got != tt.want {
			t.Errorf("autoMatchRetryGap(%d) = %v, want %v", tt.attempts, got, tt.want)
		}
	}
}

// TestAutoMatchDueUsesLastAttemptAndCap pins the due predicate: no attempts or
// no usable timestamp is due immediately; otherwise the row waits its gap and
// stays capped at 24 h for later attempts.
func TestAutoMatchDueUsesLastAttemptAndCap(t *testing.T) {
	now := testClockTime()
	tests := []struct {
		name string
		row  store.AutoMatchRowState
		want bool
	}{
		{name: "zero attempts no timestamp", row: store.AutoMatchRowState{Attempts: 0}, want: true},
		{name: "zero attempts with timestamp", row: store.AutoMatchRowState{Attempts: 0, LastAttempt: sqliteUTC(now)}, want: true},
		{name: "attempts with empty timestamp", row: store.AutoMatchRowState{Attempts: 2}, want: true},
		{name: "attempts with unparseable timestamp", row: store.AutoMatchRowState{Attempts: 2, LastAttempt: "not-a-time"}, want: true},
		{name: "one attempt before gap", row: store.AutoMatchRowState{Attempts: 1, LastAttempt: sqliteUTC(now.Add(-59 * time.Second))}, want: false},
		{name: "one attempt at gap", row: store.AutoMatchRowState{Attempts: 1, LastAttempt: sqliteUTC(now.Add(-time.Minute))}, want: true},
		{name: "two attempts before gap", row: store.AutoMatchRowState{Attempts: 2, LastAttempt: sqliteUTC(now.Add(-10*time.Minute + time.Second))}, want: false},
		{name: "two attempts at gap", row: store.AutoMatchRowState{Attempts: 2, LastAttempt: sqliteUTC(now.Add(-10 * time.Minute))}, want: true},
		{name: "three attempts before gap", row: store.AutoMatchRowState{Attempts: 3, LastAttempt: sqliteUTC(now.Add(-time.Hour + time.Second))}, want: false},
		{name: "three attempts at gap", row: store.AutoMatchRowState{Attempts: 3, LastAttempt: sqliteUTC(now.Add(-time.Hour))}, want: true},
		{name: "four attempts before cap", row: store.AutoMatchRowState{Attempts: 4, LastAttempt: sqliteUTC(now.Add(-24*time.Hour + time.Second))}, want: false},
		{name: "four attempts at cap", row: store.AutoMatchRowState{Attempts: 4, LastAttempt: sqliteUTC(now.Add(-24 * time.Hour))}, want: true},
		{name: "many attempts still capped at 24h", row: store.AutoMatchRowState{Attempts: 12, LastAttempt: sqliteUTC(now.Add(-24 * time.Hour))}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := autoMatchDue(tt.row, now); got != tt.want {
				t.Errorf("autoMatchDue(%+v) = %v, want %v", tt.row, got, tt.want)
			}
		})
	}
}

// TestContinuousWorkerDrainsAllDueRowsWithoutCap seeds more rows than the old
// 25-row pass cap and proves the continuous worker attempts every one once in
// id order without waiting for a timer or a library pass.
func TestContinuousWorkerDrainsAllDueRowsWithoutCap(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{Title: "Shrek", Year: 2001},
	}, time.Second)
	h.enableKind(t, "radarr")
	clk := h.useTestClock(t)
	const total = 30
	ids := make([]int64, 0, total)
	for i := 0; i < total; i++ {
		ids = append(ids, h.seedUnmatchedCandidate(t, fmt.Sprintf("Shrek.%02d.2001.PL.DUB.mkv", i)))
	}

	stop := h.startWorker(t)
	waitForCondition(t, "all 30 due rows attempted", func() bool {
		for _, id := range ids {
			attempts, last := autoMatchAttemptsFor(t, h.db, id)
			if attempts != 1 || last == "" {
				return false
			}
		}
		return true
	})
	waitForCondition(t, "worker idle after draining", func() bool {
		return h.svc.currentAutoMatchStatus() == (AutoMatchStatus{})
	})
	if got := len(h.srv.ParseRequests()); got != total {
		t.Errorf("parse requests = %d, want exactly %d (one attempt per due row)", got, total)
	}
	wantLast := sqliteUTC(clk.Now())
	for _, id := range ids {
		attempts, last := autoMatchAttemptsFor(t, h.db, id)
		if attempts != 1 || last != wantLast {
			t.Errorf("row %d attempts/last = %d/%q, want 1/%q", id, attempts, last, wantLast)
		}
	}
	stop()
}

// TestWorkerRecordsAttemptOnFailureAndBacksOff proves a parse failure still
// persists the started attempt and schedules 1 m → 10 m → 1 h → 24 h cap; the
// row is inactive and not queued while backed off.
func TestWorkerRecordsAttemptOnFailureAndBacksOff(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{Title: "Shrek", Year: 2001},
	}, time.Second)
	h.enableKind(t, "radarr")
	clk := h.useTestClock(t)
	id := h.seedUnmatchedCandidate(t, "Shrek.2001.PL.DUB.mkv")
	h.srv.FailAll(http.StatusInternalServerError)

	stop := h.startWorker(t)
	defer stop()

	t0 := clk.Now()
	waitForClockDeadline(t, clk, t0.Add(time.Minute))
	attempts, last := autoMatchAttemptsFor(t, h.db, id)
	if attempts != 1 || last != sqliteUTC(t0) {
		t.Fatalf("after first failure attempts/last = %d/%q, want 1/%q", attempts, last, sqliteUTC(t0))
	}
	if status := h.svc.currentAutoMatchStatus(); status != (AutoMatchStatus{}) {
		t.Fatalf("backed-off row status = %+v, want idle {false,0}", status)
	}

	// Not due one second before the first gap.
	clk.Advance(59 * time.Second)
	time.Sleep(20 * time.Millisecond)
	if got, _ := autoMatchAttemptsFor(t, h.db, id); got != 1 {
		t.Fatalf("row retried before the 1m gap: attempts = %d", got)
	}

	steps := []struct {
		name    string
		advance time.Duration
		attempt int
		nextGap time.Duration
	}{
		{name: "first retry after 1m", advance: time.Second, attempt: 2, nextGap: 10 * time.Minute},
		{name: "second retry after 10m", advance: 10 * time.Minute, attempt: 3, nextGap: time.Hour},
		{name: "third retry after 1h", advance: time.Hour, attempt: 4, nextGap: 24 * time.Hour},
		{name: "fourth retry after 24h cap", advance: 24 * time.Hour, attempt: 5, nextGap: 24 * time.Hour},
	}
	for _, step := range steps {
		t.Run(step.name, func(t *testing.T) {
			clk.Advance(step.advance)
			waitForCondition(t, fmt.Sprintf("attempt %d", step.attempt), func() bool {
				got, _ := autoMatchAttemptsFor(t, h.db, id)
				return got == step.attempt
			})
			if got, _ := autoMatchAttemptsFor(t, h.db, id); got != step.attempt {
				t.Fatalf("attempts = %d, want %d", got, step.attempt)
			}
			waitForCondition(t, "worker idle after failed attempt", func() bool {
				return h.svc.currentAutoMatchStatus() == (AutoMatchStatus{})
			})
			wantNext := clk.Now().Add(step.nextGap)
			waitForClockDeadline(t, clk, wantNext)
		})
	}

	// The cap keeps holding after more than four attempts: not 23h later.
	clk.Advance(23 * time.Hour)
	time.Sleep(20 * time.Millisecond)
	if got, _ := autoMatchAttemptsFor(t, h.db, id); got != 5 {
		t.Fatalf("attempts after 23h = %d, want 5 (24h cap)", got)
	}
	clk.Advance(time.Hour)
	waitForCondition(t, "sixth attempt after the 24h cap", func() bool {
		got, _ := autoMatchAttemptsFor(t, h.db, id)
		return got == 6
	})
}

// TestWorkerSequentialWritesAndNoOverlap proves the worker processes rows one
// at a time in id order: the second row's attempt is not recorded while the
// first row's parse is held in flight on a barrier, and each row is attempted
// once.
func TestWorkerSequentialWritesAndNoOverlap(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{}, time.Second)
	h.enableKind(t, "radarr")
	h.useTestClock(t)
	held := newHeldParseServer(t)
	h.pointRadarrAt(t, held.server.URL)
	first := h.seedUnmatchedCandidate(t, "First.Release.2020.mkv")
	second := h.seedUnmatchedCandidate(t, "Second.Release.2020.mkv")

	stop := h.startWorker(t)
	defer stop()

	select {
	case <-held.started:
	case <-time.After(4 * time.Second):
		t.Fatal("timed out waiting for the first parse request to start")
	}
	if attempts, _ := autoMatchAttemptsFor(t, h.db, first); attempts != 1 {
		t.Fatalf("first row attempt = %d, want 1", attempts)
	}
	if attempts, _ := autoMatchAttemptsFor(t, h.db, second); attempts != 0 {
		t.Fatalf("second row attempt = %d while first row was still parsing; writes overlapped", attempts)
	}
	held.releaseAll()
	waitForCondition(t, "both rows attempted and parsed", func() bool {
		a, _ := autoMatchAttemptsFor(t, h.db, first)
		b, _ := autoMatchAttemptsFor(t, h.db, second)
		return a == 1 && b == 1 && held.calls.Load() == 2
	})
	if got := held.calls.Load(); got != 2 {
		t.Errorf("parse requests = %d, want exactly 2", got)
	}
	waitForCondition(t, "worker idle", func() bool {
		return h.svc.currentAutoMatchStatus() == (AutoMatchStatus{})
	})
}

// TestManualIdentifyResetsAttemptsAndWakesWorker pins the operator action: a
// backed-off row's schedule is cleared and the worker wakes immediately (without
// advancing the clock), records one fresh attempt and matches it.
func TestManualIdentifyResetsAttemptsAndWakesWorker(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{Title: "Shrek", Year: 2001},
	}, time.Second)
	h.enableKind(t, "radarr")
	h.seedCacheRow(t, "movie", "Shrek", 2001, 1)
	clk := h.useTestClock(t)
	id := h.seedUnmatchedCandidate(t, "Shrek.2001.PL.DUB.mkv")
	t0 := clk.Now()
	setAutoMatchAttempts(t, h.db, id, 1, sqliteUTC(t0))

	stop := h.startWorker(t)
	defer stop()
	waitForClockDeadline(t, clk, t0.Add(time.Minute))
	if got := len(h.srv.ParseRequests()); got != 0 {
		t.Fatalf("worker parsed a backed-off row: requests = %d", got)
	}

	rec := h.post("/api/library-import/"+itoa(id)+"/identify", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("identify = %d, body %s", rec.Code, rec.Body.String())
	}
	waitForCondition(t, "worker wakes and records a fresh attempt", func() bool {
		attempts, last := autoMatchAttemptsFor(t, h.db, id)
		return attempts == 1 && last == sqliteUTC(t0) && len(h.srv.ParseRequests()) >= 2
	})
	waitForCondition(t, "worker idle after wake", func() bool {
		return h.svc.currentAutoMatchStatus() == (AutoMatchStatus{})
	})
	attempts, last := autoMatchAttemptsFor(t, h.db, id)
	if attempts != 1 || last != sqliteUTC(t0) {
		t.Errorf("attempts/last = %d/%q, want 1/%q (reset then one fresh attempt)", attempts, last, sqliteUTC(t0))
	}
	if got := len(h.srv.ParseRequests()); got != 2 {
		t.Errorf("parse requests = %d, want 2 (one identify + one worker attempt)", got)
	}
}

// TestReprocessAndClearOverridesResetAttempts proves the edited-row paths clear
// the persisted automatic-match schedule in the same write: reprocess
// (manual pick) and Clear overrides.
func TestReprocessAndClearOverridesResetAttempts(t *testing.T) {
	env := newReprocessEnv(t)
	movie := env.addMovie(t, env.radarrID, "Kraina Lodu", 2013)

	reprocessID := env.seedQueue(t, seedQueueSpec{
		identity: identityNotInLibrary("Kraina Lodu", 2013, "movie", nil, nil, false),
	})
	setAutoMatchAttempts(t, env.db, reprocessID, 2, sqliteUTC(testClockTime()))
	rec := env.postJSON(t, "/api/library-import/reprocess",
		fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, reprocessID, movie))
	if rec.Code != http.StatusOK {
		t.Fatalf("reprocess = %d, body %s", rec.Code, rec.Body.String())
	}
	resp := decodeReprocessResponse(t, rec)
	if len(resp.Rows) != 1 || resp.Rows[0].Outcome != bulkApplied {
		t.Fatalf("reprocess rows = %+v, want one applied", resp.Rows)
	}
	if attempts, last := autoMatchAttemptsFor(t, env.db, reprocessID); attempts != 0 || last != "" {
		t.Errorf("reprocess attempts/last = %d/%q, want 0/empty", attempts, last)
	}

	clearID := env.seedQueue(t, seedQueueSpec{})
	rec = env.postJSON(t, "/api/library-import/reprocess",
		fmt.Sprintf(`[{"id":%d,"library_cache_id":%d}]`, clearID, movie))
	if rec.Code != http.StatusOK {
		t.Fatalf("seed manual reprocess = %d, body %s", rec.Code, rec.Body.String())
	}
	setAutoMatchAttempts(t, env.db, clearID, 3, sqliteUTC(testClockTime()))
	rec = env.postJSON(t, "/api/library-import/bulk/clear-overrides", fmt.Sprintf(`{"ids":[%d]}`, clearID))
	if rec.Code != http.StatusOK {
		t.Fatalf("clear-overrides = %d, body %s", rec.Code, rec.Body.String())
	}
	var clearResp bulkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &clearResp); err != nil {
		t.Fatalf("decode clear-overrides: %v (%s)", err, rec.Body.String())
	}
	if len(clearResp.Results) != 1 || clearResp.Results[0].Outcome != bulkApplied {
		t.Fatalf("clear-overrides results = %+v, want one applied", clearResp.Results)
	}
	if attempts, last := autoMatchAttemptsFor(t, env.db, clearID); attempts != 0 || last != "" {
		t.Errorf("clear-overrides attempts/last = %d/%q, want 0/empty", attempts, last)
	}
}

// TestRowEditsWakeBackedOffWorkerWithoutClockAdvance proves the edited-row
// paths that reset auto_match_attempts also wake the worker: a row sleeping on
// its old backoff timer is attempted immediately without advancing the clock.
func TestRowEditsWakeBackedOffWorkerWithoutClockAdvance(t *testing.T) {
	newHarness := func(t *testing.T, filename string) (*identifyHarness, *testClock, int64, time.Time) {
		t.Helper()
		h := newIdentifyHarness(t, arrmock.Fixtures{}, time.Second)
		h.enableKind(t, "radarr")
		clk := h.useTestClock(t)
		id := h.seedUnmatchedCandidate(t, filename)
		return h, clk, id, clk.Now()
	}
	waitAttemptedNow := func(t *testing.T, h *identifyHarness, id int64, t0 time.Time) {
		t.Helper()
		waitForCondition(t, "woken worker attempts the reset row at the test clock", func() bool {
			attempts, last := autoMatchAttemptsFor(t, h.db, id)
			return attempts == 1 && last == sqliteUTC(t0)
		})
		waitForCondition(t, "worker idle after the woken attempt", func() bool {
			return h.svc.currentAutoMatchStatus() == (AutoMatchStatus{}) && len(h.srv.ParseRequests()) == 1
		})
	}

	t.Run("clear overrides", func(t *testing.T) {
		h, clk, id, t0 := newHarness(t, "Clear.Release.2026.mkv")
		if _, err := h.db.Exec(`UPDATE import_queue SET parse_confidence = 'manual' WHERE id = ?`, id); err != nil {
			t.Fatalf("mark row manual: %v", err)
		}
		setAutoMatchAttempts(t, h.db, id, 3, sqliteUTC(t0))
		stop := h.startWorker(t)
		defer stop()
		waitForCondition(t, "worker scanned while the manual row was excluded", func() bool {
			return clk.NowCalls() >= 1
		})
		if got := len(h.srv.ParseRequests()); got != 0 {
			t.Fatalf("manual row was attempted before the edit: %d parse(s)", got)
		}
		rec := h.post("/api/library-import/bulk/clear-overrides", fmt.Sprintf(`{"ids":[%d]}`, id))
		if rec.Code != http.StatusOK {
			t.Fatalf("clear-overrides = %d, body %s", rec.Code, rec.Body.String())
		}
		var resp bulkResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatalf("decode clear-overrides: %v", err)
		}
		if len(resp.Results) != 1 || resp.Results[0].Outcome != bulkApplied {
			t.Fatalf("clear-overrides results = %+v, want one applied", resp.Results)
		}
		waitAttemptedNow(t, h, id, t0)
	})

	for _, tc := range []struct {
		name   string
		status string
	}{
		{name: "restore ignored row", status: "ignored"},
		{name: "requeue extracting row", status: "extracting"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, clk, id, t0 := newHarness(t, tc.name+".2026.mkv")
			if _, err := h.db.Exec(`UPDATE import_queue SET status = ? WHERE id = ?`, tc.status, id); err != nil {
				t.Fatalf("set row status %s: %v", tc.status, err)
			}
			setAutoMatchAttempts(t, h.db, id, 2, sqliteUTC(t0))
			stop := h.startWorker(t)
			defer stop()
			waitForCondition(t, "worker scanned while the row is out of the pending queue", func() bool {
				return clk.NowCalls() >= 1
			})
			rec := h.post("/api/library-import/"+itoa(id)+"/requeue", "")
			if rec.Code != http.StatusOK {
				t.Fatalf("requeue = %d, body %s", rec.Code, rec.Body.String())
			}
			waitAttemptedNow(t, h, id, t0)
		})
	}
}
