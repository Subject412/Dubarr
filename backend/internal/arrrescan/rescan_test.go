package arrrescan_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/arr/arrmock"
	"github.com/Subject412/dubarr/backend/internal/arrgate"
	"github.com/Subject412/dubarr/backend/internal/arrrescan"
	"github.com/Subject412/dubarr/backend/internal/secrets"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// testHTTPTimeout bounds one request to the mock arr. It is a hang guard, not a
// performance assertion: a loaded runner slowing the mock down is not a defect.
const testHTTPTimeout = 30 * time.Second

func testCipher(t *testing.T) *secrets.Cipher {
	t.Helper()
	key := make([]byte, secrets.KeySize)
	if _, err := rand.Read(key); err != nil {
		t.Fatalf("random key: %v", err)
	}
	c, err := secrets.NewCipher(key)
	if err != nil {
		t.Fatalf("NewCipher: %v", err)
	}
	return c
}

// seedInstance inserts one arr_instances row the way the library sync will,
// encrypting the key with the same AES-GCM store used in production.
func seedInstance(t *testing.T, st *store.Store, c *secrets.Cipher, kind, baseURL, apiKey string, enabled bool) int64 {
	t.Helper()
	enc, err := c.EncryptString(apiKey)
	if err != nil {
		t.Fatalf("EncryptString: %v", err)
	}
	last4 := apiKey
	if len(last4) > 4 {
		last4 = last4[len(last4)-4:]
	}
	res, err := st.DB.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		kind, kind, baseURL, enc, last4, enabled)
	if err != nil {
		t.Fatalf("insert arr instance: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("LastInsertId: %v", err)
	}
	return id
}

func newRescanner(t *testing.T, c *secrets.Cipher) (*arrrescan.Rescanner, *store.Store) {
	t.Helper()
	return newRescannerWithGate(t, c, nil)
}

func newRescannerWithGate(t *testing.T, c *secrets.Cipher, gate *arrgate.Gate) (*arrrescan.Rescanner, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	r, err := arrrescan.New(arrrescan.Deps{DB: st.DB, Secrets: c, Timeout: testHTTPTimeout, Gate: gate})
	if err != nil {
		t.Fatalf("arrrescan.New: %v", err)
	}
	return r, st
}

func TestMovieRowRescansRadarr(t *testing.T) {
	ctx := context.Background()
	c := testCipher(t)
	r, st := newRescanner(t, c)

	srv := arrmock.New(arrmock.Radarr, "", arrmock.Fixtures{})
	defer srv.Close()
	id := seedInstance(t, st, c, "radarr", srv.URL, srv.APIKey(), true)

	if err := r.RescanAfterMux(ctx, arrrescan.LibraryCacheRow{
		ArrInstanceID:  id,
		MediaType:      "movie",
		ExternalItemID: 7,
	}); err != nil {
		t.Fatalf("RescanAfterMux: %v", err)
	}

	cmds := srv.Commands()
	if len(cmds) != 1 {
		t.Fatalf("commands = %+v, want one", cmds)
	}
	if want := (arrmock.CommandRequest{Name: "RescanMovie", MovieID: 7}); cmds[0] != want {
		t.Errorf("command = %+v, want %+v", cmds[0], want)
	}
	reqs := srv.Requests()
	last := reqs[len(reqs)-1]
	if last.Method != "POST" || last.Path != "/api/v3/command" {
		t.Errorf("last request = %s %s", last.Method, last.Path)
	}
	if last.APIKey != srv.APIKey() {
		t.Errorf("X-Api-Key = %q, want the decrypted stored key", last.APIKey)
	}
}

func TestEpisodeRowRescansSonarrSeries(t *testing.T) {
	ctx := context.Background()
	c := testCipher(t)
	r, st := newRescanner(t, c)

	srv := arrmock.New(arrmock.Sonarr, "", arrmock.Fixtures{})
	defer srv.Close()
	id := seedInstance(t, st, c, "sonarr", srv.URL, srv.APIKey(), true)

	if err := r.RescanAfterMux(ctx, arrrescan.LibraryCacheRow{
		ArrInstanceID:  id,
		MediaType:      "episode",
		ExternalItemID: 44, // Sonarr episodeId, deliberately not the series id
		SeriesID:       3,
	}); err != nil {
		t.Fatalf("RescanAfterMux: %v", err)
	}

	cmds := srv.Commands()
	if len(cmds) != 1 {
		t.Fatalf("commands = %+v, want one", cmds)
	}
	if want := (arrmock.CommandRequest{Name: "RescanSeries", SeriesID: 3}); cmds[0] != want {
		t.Errorf("command = %+v, want %+v", cmds[0], want)
	}
}

func TestNoInstanceIsSkipped(t *testing.T) {
	c := testCipher(t)
	r, _ := newRescanner(t, c)

	err := r.RescanAfterMux(context.Background(), arrrescan.LibraryCacheRow{
		ArrInstanceID:  999,
		MediaType:      "movie",
		ExternalItemID: 7,
	})
	if !errors.Is(err, arrrescan.ErrNoInstance) {
		t.Fatalf("error = %v, want ErrNoInstance", err)
	}
}

func TestDisabledInstanceIsSkipped(t *testing.T) {
	c := testCipher(t)
	r, st := newRescanner(t, c)

	srv := arrmock.New(arrmock.Radarr, "", arrmock.Fixtures{})
	defer srv.Close()
	id := seedInstance(t, st, c, "radarr", srv.URL, srv.APIKey(), false)

	err := r.RescanAfterMux(context.Background(), arrrescan.LibraryCacheRow{
		ArrInstanceID:  id,
		MediaType:      "movie",
		ExternalItemID: 7,
	})
	if !errors.Is(err, arrrescan.ErrNoInstance) {
		t.Fatalf("error = %v, want ErrNoInstance", err)
	}
	if got := len(srv.Requests()); got != 0 {
		t.Errorf("disabled instance saw %d requests, want 0", got)
	}
}

func TestInstanceKindMismatchIsAnError(t *testing.T) {
	c := testCipher(t)
	r, st := newRescanner(t, c)

	srv := arrmock.New(arrmock.Sonarr, "", arrmock.Fixtures{})
	defer srv.Close()
	id := seedInstance(t, st, c, "sonarr", srv.URL, srv.APIKey(), true)

	err := r.RescanAfterMux(context.Background(), arrrescan.LibraryCacheRow{
		ArrInstanceID:  id,
		MediaType:      "movie",
		ExternalItemID: 7,
	})
	if !errors.Is(err, arrrescan.ErrInstanceKind) {
		t.Fatalf("error = %v, want ErrInstanceKind", err)
	}
	if got := len(srv.Requests()); got != 0 {
		t.Errorf("mismatched instance saw %d requests, want 0", got)
	}
}

func TestInvalidLibraryRowIsRejected(t *testing.T) {
	c := testCipher(t)
	r, st := newRescanner(t, c)

	srv := arrmock.New(arrmock.Radarr, "", arrmock.Fixtures{})
	defer srv.Close()
	id := seedInstance(t, st, c, "radarr", srv.URL, srv.APIKey(), true)

	tests := []arrrescan.LibraryCacheRow{
		{ArrInstanceID: 0, MediaType: "movie", ExternalItemID: 7},
		{ArrInstanceID: id, MediaType: "movie", ExternalItemID: 0},
		{ArrInstanceID: id, MediaType: "episode", ExternalItemID: 44, SeriesID: 0},
		{ArrInstanceID: id, MediaType: "series", ExternalItemID: 7},
	}
	for _, row := range tests {
		if err := r.RescanAfterMux(context.Background(), row); !errors.Is(err, arrrescan.ErrInvalidLibraryRow) {
			t.Errorf("row %+v error = %v, want ErrInvalidLibraryRow", row, err)
		}
	}
	if got := len(srv.Requests()); got != 0 {
		t.Errorf("invalid rows produced %d requests, want 0", got)
	}
}

func TestArrFailureIsReturned(t *testing.T) {
	c := testCipher(t)
	r, st := newRescanner(t, c)

	srv := arrmock.New(arrmock.Radarr, "", arrmock.Fixtures{})
	defer srv.Close()
	srv.FailAll(500)
	id := seedInstance(t, st, c, "radarr", srv.URL, srv.APIKey(), true)

	err := r.RescanAfterMux(context.Background(), arrrescan.LibraryCacheRow{
		ArrInstanceID:  id,
		MediaType:      "movie",
		ExternalItemID: 7,
	})
	if err == nil {
		t.Fatal("RescanAfterMux returned nil on a failing instance")
	}
	if errors.Is(err, arrrescan.ErrNoInstance) {
		t.Fatalf("error = %v, must not be ErrNoInstance", err)
	}
	if !errors.Is(err, arr.ErrUnexpectedStatus) {
		t.Fatalf("error = %v, want arr.ErrUnexpectedStatus", err)
	}
}

// gateTestClock is a deterministic arrgate.Clock seam for the rescan gate test.
type gateTestClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*gateTestTimer
}

func newGateTestClock(now time.Time) *gateTestClock {
	return &gateTestClock{now: now}
}

func (c *gateTestClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *gateTestClock) NewTimer(d time.Duration) arrgate.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &gateTestTimer{clock: c, deadline: c.now.Add(d), ch: make(chan time.Time, 1)}
	if d <= 0 {
		t.fired = true
		t.ch <- c.now
		return t
	}
	c.timers = append(c.timers, t)
	return t
}

func (c *gateTestClock) Advance(d time.Duration) {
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

func (c *gateTestClock) pendingDeadlines() []time.Time {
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

type gateTestTimer struct {
	clock    *gateTestClock
	deadline time.Time
	ch       chan time.Time
	stopped  bool
	fired    bool
}

func (t *gateTestTimer) C() <-chan time.Time { return t.ch }

func (t *gateTestTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

// gateProbeCtx records the first time arrgate asks this context for its
// priority marker. RescanAfterMux must pass the caller's context through
// unchanged (background); a priority wrapper would supply the marker itself
// and the parent's Value would never be consulted.
type gateProbeCtx struct {
	context.Context
	once sync.Once
	seen chan struct{}
}

func newGateProbeCtx(parent context.Context) *gateProbeCtx {
	return &gateProbeCtx{Context: parent, seen: make(chan struct{})}
}

func (c *gateProbeCtx) Value(key any) any {
	if fmt.Sprintf("%T", key) == "arrgate.priorityKey" {
		c.once.Do(func() { close(c.seen) })
	}
	return c.Context.Value(key)
}

// TestRescanAfterMuxUsesGate pins that RescanAfterMux builds its client with
// Deps.Gate and passes the caller context unchanged (background, never
// interactive priority): the gate holds the rescan until a token is available,
// and the gate's priority probe reaches the caller's own context.
func TestRescanAfterMuxUsesGate(t *testing.T) {
	ctx := context.Background()
	c := testCipher(t)
	srv := arrmock.New(arrmock.Radarr, "", arrmock.Fixtures{})
	defer srv.Close()

	clk := newGateTestClock(time.Unix(1_700_000_000, 0).UTC())
	cfg := arrgate.DefaultConfig()
	cfg.Clock = clk
	cfg.NormalRate = 1
	cfg.NormalBurst = 1
	gate := arrgate.New(cfg)

	r, st := newRescannerWithGate(t, c, gate)
	id := seedInstance(t, st, c, "radarr", srv.URL, srv.APIKey(), true)

	key := arrgate.InstanceKey("radarr", srv.URL)
	if err := gate.Wait(ctx, key, arrgate.ClassNormal); err != nil {
		t.Fatalf("consume initial token: %v", err)
	}

	probe := newGateProbeCtx(ctx)
	done := make(chan error, 1)
	go func() {
		done <- r.RescanAfterMux(probe, arrrescan.LibraryCacheRow{
			ArrInstanceID:  id,
			MediaType:      "movie",
			ExternalItemID: 7,
		})
	}()

	deadline := time.Now().Add(2 * time.Second)
waitGate:
	for {
		select {
		case <-probe.seen:
			break waitGate
		case err := <-done:
			t.Fatalf("RescanAfterMux returned before the gate held it: %v", err)
		default:
			if got := len(srv.Requests()); got != 0 {
				t.Fatalf("rescan reached arr without the gate: %d request(s)", got)
			}
			if time.Now().After(deadline) {
				t.Fatal("rescan never reached the gate with the caller context")
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
	if got := len(srv.Requests()); got != 0 {
		t.Fatalf("rescan reached arr before a token was available: %d request(s)", got)
	}

	// probe.seen closes inside IsPriority, before the waiter's refill timer
	// is registered; advance only after the timer is armed so its deadline
	// cannot land after the clock move.
	armDeadline := time.Now().Add(2 * time.Second)
	for len(clk.pendingDeadlines()) < 1 {
		if time.Now().After(armDeadline) {
			t.Fatal("rescan waiter never armed its gate timer")
		}
		time.Sleep(2 * time.Millisecond)
	}

	clk.Advance(time.Second)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("RescanAfterMux: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("rescan did not complete after its token")
	}
	if cmds := srv.Commands(); len(cmds) != 1 || cmds[0].Name != "RescanMovie" || cmds[0].MovieID != 7 {
		t.Fatalf("commands = %+v, want one RescanMovie for movie 7", cmds)
	}
}

func TestNewRequiresDatabaseAndSecrets(t *testing.T) {
	if _, err := arrrescan.New(arrrescan.Deps{}); err == nil {
		t.Error("New accepted empty deps")
	}
	if _, err := arrrescan.New(arrrescan.Deps{DB: nil, Secrets: testCipher(t)}); err == nil {
		t.Error("New accepted nil DB")
	}
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()
	if _, err := arrrescan.New(arrrescan.Deps{DB: st.DB}); err == nil {
		t.Error("New accepted nil secrets")
	}
}

// TestUnreadableKeyReturnsError proves a corrupt ciphertext fails loudly and is
// never sent to the instance as an empty key.
func TestUnreadableKeyReturnsError(t *testing.T) {
	c := testCipher(t)
	r, st := newRescanner(t, c)

	srv := arrmock.New(arrmock.Radarr, "", arrmock.Fixtures{})
	defer srv.Close()
	res, err := st.DB.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES ('radarr', 'radarr', ?, ?, 'last', 1)`, srv.URL, []byte("not-a-valid-blob"))
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	id, _ := res.LastInsertId()

	err = r.RescanAfterMux(context.Background(), arrrescan.LibraryCacheRow{
		ArrInstanceID:  id,
		MediaType:      "movie",
		ExternalItemID: 7,
	})
	if err == nil {
		t.Fatal("RescanAfterMux accepted a corrupt API key blob")
	}
	if got := len(srv.Requests()); got != 0 {
		t.Errorf("corrupt key produced %d requests, want 0", got)
	}
}

func TestRescannerIsNilSafe(t *testing.T) {
	var r *arrrescan.Rescanner
	if err := r.RescanAfterMux(context.Background(), arrrescan.LibraryCacheRow{}); err == nil {
		t.Error("nil Rescanner returned nil")
	}
}
