package probe

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// requireTool skips the test when a host binary the fixture needs is missing.
func requireTool(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s not on PATH: %v", name, err)
	}
	return p
}

// makeFixture renders a short Matroska file with the given audio tracks into
// dir. Each track is a 0.5 s sine tone so the render stays well under a second.
type fixtureTrack struct {
	lang  string
	title string
	freq  string
}

func makeFixture(t *testing.T, dir string, tracks ...fixtureTrack) string {
	t.Helper()
	ffmpeg := requireTool(t, "ffmpeg")
	out := filepath.Join(dir, "fixture.mkv")
	args := []string{"-hide_banner", "-loglevel", "error", "-y"}
	for _, tr := range tracks {
		args = append(args, "-f", "lavfi", "-i", "sine=frequency="+tr.freq+":duration=0.5")
	}
	args = append(args, "-c:a", "flac")
	for i, tr := range tracks {
		args = append(args, "-map", itoa(i)+":a")
		if tr.lang != "" {
			args = append(args, "-metadata:s:a:"+itoa(i), "language="+tr.lang)
		}
		if tr.title != "" {
			args = append(args, "-metadata:s:a:"+itoa(i), "title="+tr.title)
		}
		disp := "0"
		if i == 0 {
			disp = "default"
		}
		args = append(args, "-disposition:a:"+itoa(i), disp)
	}
	args = append(args, out)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	if combined, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg fixture failed: %v\n%s", err, combined)
	}
	return out
}

func itoa(i int) string { return strconv.Itoa(i) }

func TestProbeSyntheticMKV(t *testing.T) {
	p := New(Dependencies{})
	path := makeFixture(t, t.TempDir(),
		fixtureTrack{lang: "pol", title: "Polski dubbing", freq: "440"},
		fixtureTrack{lang: "eng", title: "English 5.1", freq: "880"},
	)

	info, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if info.Path != path {
		t.Errorf("Path = %q, want %q", info.Path, path)
	}
	if info.Format == "" || !strings.Contains(info.Format, "matroska") {
		t.Errorf("Format = %q, want a matroska format name", info.Format)
	}
	if info.Size <= 0 {
		t.Errorf("Size = %d, want > 0", info.Size)
	}
	if info.Duration <= 0 {
		t.Errorf("Duration = %v, want > 0", info.Duration)
	}
	if len(info.Tracks) != 2 {
		t.Fatalf("got %d tracks, want 2: %+v", len(info.Tracks), info.Tracks)
	}

	first := info.Tracks[0]
	if first.Index != 0 {
		t.Errorf("track 0 Index = %d, want 0", first.Index)
	}
	if first.Codec != "flac" {
		t.Errorf("track 0 Codec = %q, want flac", first.Codec)
	}
	if first.Channels != 1 || first.ChannelLayout != "mono" {
		t.Errorf("track 0 channels = %d/%q, want 1/mono", first.Channels, first.ChannelLayout)
	}
	if first.Language != "pol" || first.LanguageISO1 != "pl" || first.LanguageISO2B != "pol" {
		t.Errorf("track 0 language = %q/%q/%q, want pol/pl/pol",
			first.Language, first.LanguageISO1, first.LanguageISO2B)
	}
	if first.Title != "Polski dubbing" {
		t.Errorf("track 0 Title = %q", first.Title)
	}
	if !first.Disposition.Default {
		t.Error("track 0 should be the default disposition")
	}

	second := info.Tracks[1]
	if second.LanguageISO1 != "en" || second.LanguageISO2B != "eng" {
		t.Errorf("track 1 language = %q/%q, want en/eng", second.LanguageISO1, second.LanguageISO2B)
	}
	if second.Disposition.Default {
		t.Error("track 1 should not be default")
	}
}

func TestProbeUnknownLanguageBecomesUnd(t *testing.T) {
	p := New(Dependencies{})
	path := makeFixture(t, t.TempDir(), fixtureTrack{freq: "440"})

	info, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if len(info.Tracks) != 1 {
		t.Fatalf("got %d tracks, want 1", len(info.Tracks))
	}
	tr := info.Tracks[0]
	if tr.Language != "" {
		t.Errorf("Language = %q, want empty", tr.Language)
	}
	if tr.LanguageISO1 != "" || tr.LanguageISO2B != "und" {
		t.Errorf("language = %q/%q, want \"\"/und", tr.LanguageISO1, tr.LanguageISO2B)
	}
}

// TestProbeUnmappedLanguageKeepsTheRawTag pins the read-side honesty rule: a
// file tag the table cannot resolve ("zz") reads as unknown, but the raw tag is
// preserved so the operator can see what the file actually says.
func TestProbeUnmappedLanguageKeepsTheRawTag(t *testing.T) {
	p := New(Dependencies{})
	path := makeFixture(t, t.TempDir(), fixtureTrack{lang: "zz", freq: "440"})

	info, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if len(info.Tracks) != 1 {
		t.Fatalf("got %d tracks, want 1", len(info.Tracks))
	}
	tr := info.Tracks[0]
	if tr.Language != "zz" {
		t.Errorf("Language = %q, want the raw tag zz", tr.Language)
	}
	if tr.LanguageISO1 != "" || tr.LanguageISO2B != "und" {
		t.Errorf("language = %q/%q, want \"\"/und", tr.LanguageISO1, tr.LanguageISO2B)
	}
}

func TestProbeMissingFile(t *testing.T) {
	p := New(Dependencies{})
	if _, err := p.Probe(context.Background(), filepath.Join(t.TempDir(), "nope.mkv")); err == nil {
		t.Fatal("Probe on a missing file returned nil error")
	}
}

func TestProbeFFprobeUnavailable(t *testing.T) {
	p := New(Dependencies{
		LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
	})
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("not really media"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := p.Probe(context.Background(), path)
	if !errors.Is(err, ErrFFprobeUnavailable) {
		t.Fatalf("Probe error = %v, want ErrFFprobeUnavailable", err)
	}
}

// fakeRunner records exec calls and serves canned ffprobe JSON.
type fakeRunner struct {
	mu    sync.Mutex
	calls []string
	out   []byte
	err   error
}

func (f *fakeRunner) run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return f.out, f.err
}

func (f *fakeRunner) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

const fakeProbeJSON = `{
  "streams": [
    {"index":0,"codec_name":"aac","codec_type":"audio","channels":2,"channel_layout":"stereo",
     "bit_rate":"128000","sample_rate":48000,"duration":"10.5",
     "tags":{"language":"pol","title":"Dubbing"},"disposition":{"default":1,"dub":0}},
    {"index":1,"codec_name":"ac3","codec_type":"video","channels":0,"tags":{"language":"eng"}}
  ],
  "format":{"format_name":"matroska,webm","duration":"123.456000","size":"42"}
}`

func TestProbeCacheHitOnSameStat(t *testing.T) {
	fr := &fakeRunner{out: []byte(fakeProbeJSON)}
	p := New(Dependencies{Run: fr.run})
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}

	for i := 0; i < 3; i++ {
		info, err := p.Probe(context.Background(), path)
		if err != nil {
			t.Fatalf("Probe #%d: %v", i, err)
		}
		if len(info.Tracks) != 1 {
			t.Fatalf("got %d audio tracks, want 1", len(info.Tracks))
		}
		if info.Tracks[0].LanguageISO1 != "pl" {
			t.Errorf("language = %q, want pl", info.Tracks[0].LanguageISO1)
		}
		if info.Duration != 123456*time.Millisecond {
			t.Errorf("Duration = %v, want 123.456s", info.Duration)
		}
		if info.Tracks[0].BitrateBPS != 128000 {
			t.Errorf("BitrateBPS = %d, want 128000", info.Tracks[0].BitrateBPS)
		}
		if info.Tracks[0].SampleRate != 48000 {
			t.Errorf("SampleRate = %d, want 48000", info.Tracks[0].SampleRate)
		}
		if info.Tracks[0].Duration != 10500*time.Millisecond {
			t.Errorf("Duration = %v, want 10.5s", info.Tracks[0].Duration)
		}
	}
	if got := fr.count(); got != 1 {
		t.Errorf("ffprobe ran %d times, want 1 (cache hit)", got)
	}
	if got := p.CacheLen(); got != 1 {
		t.Errorf("cache entries = %d, want 1", got)
	}
}

func TestProbeCacheInvalidatedByMtimeAndSize(t *testing.T) {
	fr := &fakeRunner{out: []byte(fakeProbeJSON)}
	p := New(Dependencies{Run: fr.run})
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), path); err != nil {
		t.Fatal(err)
	}

	// Same size, different mtime.
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if got := fr.count(); got != 2 {
		t.Fatalf("ffprobe ran %d times after mtime change, want 2", got)
	}

	// Different size, same mtime.
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("media-longer"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if got := fr.count(); got != 3 {
		t.Fatalf("ffprobe ran %d times after size change, want 3", got)
	}
}

func TestProbeCacheLRUEviction(t *testing.T) {
	fr := &fakeRunner{out: []byte(fakeProbeJSON)}
	p := New(Dependencies{Run: fr.run, CacheSize: 1})
	dir := t.TempDir()
	a := filepath.Join(dir, "a.mkv")
	b := filepath.Join(dir, "b.mkv")
	for _, path := range []string{a, b} {
		if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.Probe(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), b); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	if got := fr.count(); got != 3 {
		t.Errorf("ffprobe ran %d times, want 3 (a evicted by b)", got)
	}
}

func TestProbeInvalidate(t *testing.T) {
	fr := &fakeRunner{out: []byte(fakeProbeJSON)}
	p := New(Dependencies{Run: fr.run})
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	p.Invalidate(path)
	if _, err := p.Probe(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	if got := fr.count(); got != 2 {
		t.Errorf("ffprobe ran %d times, want 2 after Invalidate", got)
	}
}

func TestProbeFailureAndBadJSON(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}

	boom := errors.New("exit status 1")
	var calls int
	p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
		calls++
		return []byte("boom"), boom
	}})
	if _, err := p.Probe(context.Background(), path); err == nil || !errors.Is(err, boom) {
		t.Errorf("Probe error = %v, want wrapping %v", err, boom)
	}
	if got := p.CacheLen(); got != 1 {
		t.Errorf("cache entries = %d, want 1 after deterministic failure", got)
	}
	if _, err := p.Probe(context.Background(), path); err == nil || !errors.Is(err, boom) {
		t.Errorf("cached Probe error = %v, want wrapping %v", err, boom)
	}
	if calls != 1 {
		t.Errorf("ffprobe calls = %d, want 1 (failure served from cache)", calls)
	}

	var badCalls int
	bad := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
		badCalls++
		return []byte("<html>nope</html>"), nil
	}})
	if _, err := bad.Probe(context.Background(), path); err == nil {
		t.Error("Probe accepted invalid JSON")
	}
	if _, err := bad.Probe(context.Background(), path); err == nil {
		t.Error("cached Probe accepted invalid JSON")
	}
	if got := bad.CacheLen(); got != 1 {
		t.Errorf("bad-JSON cache entries = %d, want 1 after parse failure", got)
	}
	if badCalls != 1 {
		t.Errorf("bad-JSON ffprobe calls = %d, want 1 (parse failure cached)", badCalls)
	}
}

func TestProbeFailureCacheHonoursTTL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("exit status 1")
	var calls int
	now := time.Unix(1000, 0)
	p := New(Dependencies{
		Run: func(context.Context, string, ...string) ([]byte, error) {
			calls++
			return []byte("boom"), boom
		},
		Now: func() time.Time { return now },
	})
	if _, err := p.Probe(context.Background(), path); err == nil || !errors.Is(err, boom) {
		t.Fatalf("first Probe error = %v, want %v", err, boom)
	}
	if calls != 1 || p.CacheLen() != 1 {
		t.Fatalf("after first failure: calls=%d cache=%d, want 1/1", calls, p.CacheLen())
	}

	// Still inside DefaultFailureTTL: cached error, no ffprobe call.
	now = now.Add(DefaultFailureTTL - time.Second)
	if _, err := p.Probe(context.Background(), path); err == nil || !errors.Is(err, boom) {
		t.Fatalf("within-TTL Probe error = %v, want %v", err, boom)
	}
	if calls != 1 {
		t.Fatalf("calls within TTL = %d, want 1", calls)
	}

	// Past the TTL: retry; the new failure is cached again.
	now = now.Add(2 * time.Second)
	if _, err := p.Probe(context.Background(), path); err == nil || !errors.Is(err, boom) {
		t.Fatalf("after-TTL Probe error = %v, want %v", err, boom)
	}
	if calls != 2 {
		t.Fatalf("calls after TTL = %d, want 2 (retry)", calls)
	}
	if p.CacheLen() != 1 {
		t.Errorf("cache len after retry = %d, want 1", p.CacheLen())
	}
}

func TestProbeFailureTTLOverrideAndDisable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("exit status 1")
	var calls int
	now := time.Unix(1000, 0)
	run := func(context.Context, string, ...string) ([]byte, error) {
		calls++
		return nil, boom
	}

	override := New(Dependencies{
		Run:        run,
		Now:        func() time.Time { return now },
		FailureTTL: 5 * time.Second,
	})
	if _, err := override.Probe(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("first override Probe error = %v, want %v", err, boom)
	}
	now = now.Add(4 * time.Second)
	if _, err := override.Probe(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("within override Probe error = %v, want %v", err, boom)
	}
	if calls != 1 {
		t.Fatalf("calls within override TTL = %d, want 1", calls)
	}
	now = now.Add(2 * time.Second)
	if _, err := override.Probe(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("past override Probe error = %v, want %v", err, boom)
	}
	if calls != 2 {
		t.Fatalf("calls past override TTL = %d, want 2", calls)
	}

	disabledCalls := 0
	disabled := New(Dependencies{
		Run: func(context.Context, string, ...string) ([]byte, error) {
			disabledCalls++
			return nil, boom
		},
		FailureTTL: -1,
	})
	for i := 0; i < 2; i++ {
		if _, err := disabled.Probe(context.Background(), path); !errors.Is(err, boom) {
			t.Fatalf("disabled Probe #%d error = %v, want %v", i, err, boom)
		}
	}
	if disabledCalls != 2 {
		t.Errorf("disabled failure cache calls = %d, want 2", disabledCalls)
	}
	if disabled.CacheLen() != 0 {
		t.Errorf("disabled failure cache len = %d, want 0", disabled.CacheLen())
	}
}

func TestProbeTransientFailuresAreNotCached(t *testing.T) {
	t.Run("missing file", func(t *testing.T) {
		var calls int
		p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
			calls++
			return []byte(fakeProbeJSON), nil
		}})
		path := filepath.Join(t.TempDir(), "gone.mkv")
		for i := 0; i < 2; i++ {
			if _, err := p.Probe(context.Background(), path); err == nil {
				t.Fatal("missing file Probe succeeded")
			}
		}
		if calls != 0 || p.CacheLen() != 0 {
			t.Errorf("missing file: calls=%d cache=%d, want 0/0", calls, p.CacheLen())
		}
	})

	t.Run("directory", func(t *testing.T) {
		var calls int
		p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
			calls++
			return []byte(fakeProbeJSON), nil
		}})
		path := t.TempDir()
		for i := 0; i < 2; i++ {
			if _, err := p.Probe(context.Background(), path); err == nil {
				t.Fatal("directory Probe succeeded")
			}
		}
		if calls != 0 || p.CacheLen() != 0 {
			t.Errorf("directory: calls=%d cache=%d, want 0/0", calls, p.CacheLen())
		}
	})

	t.Run("ffprobe unavailable", func(t *testing.T) {
		p := New(Dependencies{LookPath: func(string) (string, error) { return "", exec.ErrNotFound }})
		path := filepath.Join(t.TempDir(), "movie.mkv")
		if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if _, err := p.Probe(context.Background(), path); !errors.Is(err, ErrFFprobeUnavailable) {
				t.Fatalf("Probe #%d error = %v, want ErrFFprobeUnavailable", i, err)
			}
		}
		if p.CacheLen() != 0 {
			t.Errorf("ffprobe unavailable cache = %d, want 0", p.CacheLen())
		}
	})

	for _, tc := range []struct {
		name string
		err  error
	}{
		{"canceled", context.Canceled},
		{"deadline", context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int64
			p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
				calls.Add(1)
				return nil, tc.err
			}})
			path := filepath.Join(t.TempDir(), "movie.mkv")
			if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 2; i++ {
				_, err := p.Probe(context.Background(), path)
				if !errors.Is(err, tc.err) {
					t.Fatalf("Probe #%d error = %v, want %v", i, err, tc.err)
				}
			}
			if calls.Load() != 2 || p.CacheLen() != 0 {
				t.Errorf("%s: calls=%d cache=%d, want 2/0", tc.name, calls.Load(), p.CacheLen())
			}
		})
	}

	t.Run("canceled caller context", func(t *testing.T) {
		var calls atomic.Int64
		p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
			calls.Add(1)
			return []byte(fakeProbeJSON), nil
		}})
		path := filepath.Join(t.TempDir(), "movie.mkv")
		if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := p.Probe(ctx, path); !errors.Is(err, context.Canceled) {
			t.Fatalf("canceled Probe error = %v, want context.Canceled", err)
		}
		if calls.Load() != 0 || p.CacheLen() != 0 {
			t.Errorf("canceled caller: calls=%d cache=%d, want 0/0", calls.Load(), p.CacheLen())
		}
	})
}

func TestProbeFailureCacheRetriesOnFileVersionChange(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("exit status 1")
	var calls int
	p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
		calls++
		if calls == 1 {
			return nil, boom
		}
		return []byte(fakeProbeJSON), nil
	}})
	if _, err := p.Probe(context.Background(), path); err == nil || !errors.Is(err, boom) {
		t.Fatalf("first Probe error = %v, want %v", err, boom)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
	if err := os.WriteFile(path, []byte("media-longer"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatalf("Probe after version change: %v", err)
	}
	if calls != 2 {
		t.Errorf("calls after version change = %d, want 2", calls)
	}
	if info == nil || len(info.Tracks) != 1 {
		t.Errorf("info after version change = %+v, want one track", info)
	}
}

func TestProbeInvalidateDropsSuccessAndFailureVersions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("exit status 1")
	var calls atomic.Int64
	p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
		n := calls.Add(1)
		if n%2 == 1 {
			return nil, boom
		}
		return []byte(fakeProbeJSON), nil
	}})
	if _, err := p.Probe(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("first Probe error = %v, want %v", err, boom)
	}
	// Change file version so a second failure entry is cached too.
	if err := os.WriteFile(path, []byte("media-longer"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), path); err != nil {
		t.Fatalf("second Probe: %v", err)
	}
	if p.CacheLen() != 2 {
		t.Fatalf("cache len before Invalidate = %d, want 2", p.CacheLen())
	}
	p.Invalidate(path)
	if p.CacheLen() != 0 {
		t.Fatalf("cache len after Invalidate = %d, want 0", p.CacheLen())
	}
	if _, err := p.Probe(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("Probe after Invalidate error = %v, want %v", err, boom)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("calls after Invalidate = %d, want 3", got)
	}
}

func TestProbeCacheSizeIncludesFailureEntries(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.mkv")
	b := filepath.Join(dir, "b.mkv")
	for _, path := range []string{a, b} {
		if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	boom := errors.New("exit status 1")
	var calls atomic.Int64
	p := New(Dependencies{
		CacheSize: 1,
		Run: func(_ context.Context, _ string, args ...string) ([]byte, error) {
			calls.Add(1)
			path := args[len(args)-1]
			if path == a {
				return nil, boom
			}
			return []byte(fakeProbeJSON), nil
		},
	})
	if _, err := p.Probe(context.Background(), a); !errors.Is(err, boom) {
		t.Fatalf("Probe(a) error = %v, want %v", err, boom)
	}
	if p.CacheLen() != 1 {
		t.Fatalf("cache len after failure = %d, want 1", p.CacheLen())
	}
	if _, err := p.Probe(context.Background(), b); err != nil {
		t.Fatalf("Probe(b): %v", err)
	}
	if p.CacheLen() != 1 {
		t.Fatalf("cache len after success with CacheSize=1 = %d, want 1", p.CacheLen())
	}
	// a's failure was evicted by b's success, so a must re-probe.
	if _, err := p.Probe(context.Background(), a); !errors.Is(err, boom) {
		t.Fatalf("Probe(a) after eviction error = %v, want %v", err, boom)
	}
	if got := calls.Load(); got != 3 {
		t.Errorf("ffprobe calls = %d, want 3", got)
	}
}

// observeErrContext signals when its Err method is first called, so a
// single-flight test can prove a second Probe passed the cache lookup and
// reached the shared-call branch before the in-flight call is released.
type observeErrContext struct {
	context.Context
	entered chan struct{}
	once    sync.Once
}

func (c *observeErrContext) Err() error {
	c.once.Do(func() { close(c.entered) })
	return c.Context.Err()
}

func TestProbeSingleFlightSharesOneCall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int64
	var once sync.Once
	p := New(Dependencies{Run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		calls.Add(1)
		once.Do(func() { close(started) })
		select {
		case <-release:
			return []byte(fakeProbeJSON), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}})

	type result struct {
		info *MediaInfo
		err  error
	}
	first := make(chan result, 1)
	go func() {
		info, err := p.Probe(context.Background(), path)
		first <- result{info, err}
	}()
	<-started

	entered := make(chan struct{})
	secondCtx := &observeErrContext{Context: context.Background(), entered: entered}
	second := make(chan result, 1)
	go func() {
		info, err := p.Probe(secondCtx, path)
		second <- result{info, err}
	}()
	// The second Probe must have passed the cache lookup and reached the
	// in-flight branch before release; otherwise a single-flight-less
	// implementation could hit the cache after release and pass by accident.
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("second Probe did not reach the in-flight shared call")
	}
	select {
	case r := <-second:
		t.Fatalf("second Probe returned before the shared call completed: %+v", r)
	default:
	}
	close(release)

	r1 := <-first
	r2 := <-second
	if r1.err != nil || r2.err != nil {
		t.Fatalf("concurrent Probe errors = %v / %v, want nil", r1.err, r2.err)
	}
	if r1.info == nil || r2.info == nil || len(r1.info.Tracks) != 1 || len(r2.info.Tracks) != 1 {
		t.Fatalf("concurrent results = %+v / %+v", r1.info, r2.info)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("ffprobe calls = %d, want 1 (single-flight)", got)
	}
	if p.CacheLen() != 1 {
		t.Errorf("cache len = %d, want 1", p.CacheLen())
	}
	// Clones are independent per caller.
	r1.info.Tracks[0].Title = "mutated"
	if r2.info.Tracks[0].Title == "mutated" {
		t.Error("single-flight result mutation leaked between callers")
	}
}

func TestProbeSharedCallBoundedByEarlierParentDeadline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	runnerDone := make(chan error, 1)
	p := New(Dependencies{
		Timeout: 5 * time.Second,
		Run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
			<-ctx.Done()
			runnerDone <- ctx.Err()
			return nil, ctx.Err()
		},
	})
	parent, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := p.Probe(parent, path)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Probe error = %v, want context.DeadlineExceeded", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Probe took %v, want bounded by the 30ms parent deadline", elapsed)
	}
	select {
	case runnerErr := <-runnerDone:
		if !errors.Is(runnerErr, context.DeadlineExceeded) {
			t.Fatalf("shared ffprobe ctx error = %v, want context.DeadlineExceeded", runnerErr)
		}
	case <-time.After(time.Second):
		t.Fatal("shared ffprobe call was not cancelled by the earlier parent deadline")
	}
	if p.CacheLen() != 0 {
		t.Errorf("cache len after deadline = %d, want 0 (deadline not cached)", p.CacheLen())
	}
}

func TestProbeSingleFlightWaiterCancellationDoesNotCancelSharedCall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int64
	var once sync.Once
	p := New(Dependencies{Run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		calls.Add(1)
		once.Do(func() { close(started) })
		select {
		case <-release:
			return []byte(fakeProbeJSON), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}})

	type result struct {
		info *MediaInfo
		err  error
	}
	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	defer cancelLeader()
	leader := make(chan result, 1)
	go func() {
		info, err := p.Probe(leaderCtx, path)
		leader <- result{info, err}
	}()
	<-started

	waiterCtx, cancelWaiter := context.WithCancel(context.Background())
	defer cancelWaiter()
	waiter := make(chan result, 1)
	go func() {
		info, err := p.Probe(waiterCtx, path)
		waiter <- result{info, err}
	}()
	// Wait until the waiter has had a chance to join the in-flight call.
	time.Sleep(20 * time.Millisecond)

	cancelWaiter()
	select {
	case r := <-waiter:
		if !errors.Is(r.err, context.Canceled) {
			t.Fatalf("waiter error = %v, want context.Canceled", r.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled waiter did not return")
	}

	cancelLeader()
	select {
	case r := <-leader:
		if !errors.Is(r.err, context.Canceled) {
			t.Fatalf("leader error = %v, want context.Canceled", r.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("canceled leader did not return")
	}

	// Both callers gave up, but the shared call still completes for any later
	// caller / cache entry and was invoked only once.
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for p.CacheLen() != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if p.CacheLen() != 1 {
		t.Fatalf("cache len after shared call = %d, want 1", p.CacheLen())
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("ffprobe calls = %d, want 1", got)
	}
	if info, err := p.Probe(context.Background(), path); err != nil || info == nil {
		t.Errorf("subsequent Probe = (%+v, %v), want cached success", info, err)
	}
}

func TestProbeSingleFlightWaiterCompletion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls atomic.Int64
	var once sync.Once
	p := New(Dependencies{Run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		calls.Add(1)
		once.Do(func() { close(started) })
		select {
		case <-release:
			return []byte(fakeProbeJSON), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}})

	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	leaderErr := make(chan error, 1)
	go func() {
		_, err := p.Probe(leaderCtx, path)
		leaderErr <- err
	}()
	<-started

	waiterDone := make(chan error, 1)
	go func() {
		_, err := p.Probe(context.Background(), path)
		waiterDone <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancelLeader()
	select {
	case err := <-leaderErr:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("leader error = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("leader did not return on cancellation")
	}
	close(release)
	select {
	case err := <-waiterDone:
		if err != nil {
			t.Fatalf("waiter error = %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("waiter did not complete")
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("ffprobe calls = %d, want 1", got)
	}
}

func TestProbeSingleFlightFailureObeysFailureCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	release := make(chan struct{})
	boom := errors.New("exit status 1")
	var calls atomic.Int64
	var once sync.Once
	p := New(Dependencies{Run: func(ctx context.Context, _ string, _ ...string) ([]byte, error) {
		calls.Add(1)
		once.Do(func() { close(started) })
		select {
		case <-release:
			return nil, boom
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, err := p.Probe(context.Background(), path)
			results <- err
		}()
	}
	<-started
	time.Sleep(20 * time.Millisecond)
	close(release)
	for i := 0; i < 2; i++ {
		if err := <-results; !errors.Is(err, boom) {
			t.Fatalf("result #%d error = %v, want %v", i, err, boom)
		}
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("ffprobe calls = %d, want 1", got)
	}
	if p.CacheLen() != 1 {
		t.Errorf("cache len = %d, want 1", p.CacheLen())
	}
	if _, err := p.Probe(context.Background(), path); !errors.Is(err, boom) {
		t.Fatalf("cached Probe error = %v, want %v", err, boom)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("ffprobe calls after cached Probe = %d, want 1", got)
	}
}

func TestProbeCommandShape(t *testing.T) {
	fr := &fakeRunner{out: []byte(fakeProbeJSON)}
	p := New(Dependencies{FFprobePath: "/opt/bin/ffprobe", Run: fr.run})
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Probe(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	fr.mu.Lock()
	call := fr.calls[0]
	fr.mu.Unlock()
	for _, want := range []string{"/opt/bin/ffprobe", "-show_streams", "-show_format", "-of json", path} {
		if !strings.Contains(call, want) {
			t.Errorf("ffprobe call %q lacks %q", call, want)
		}
	}
}

// TestProbeZeroAudioTracksIsEmptySlice keeps the JSON contract stable: a file
// with no audio stream must emit audio_tracks: [] and never null.
func TestProbeZeroAudioTracksIsEmptySlice(t *testing.T) {
	const videoOnly = `{
	  "streams": [
	    {"index":0,"codec_name":"h264","codec_type":"video","channels":0}
	  ],
	  "format":{"format_name":"matroska,webm","duration":"10.000000"}
	}`
	p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
		return []byte(videoOnly), nil
	}})
	path := filepath.Join(t.TempDir(), "silent.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}

	info, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if info.Tracks == nil {
		t.Fatal("Tracks is nil for a zero-audio file, want an empty slice")
	}
	if len(info.Tracks) != 0 {
		t.Fatalf("got %d tracks, want 0: %+v", len(info.Tracks), info.Tracks)
	}

	raw, err := json.Marshal(info)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !strings.Contains(string(raw), `"audio_tracks":[]`) {
		t.Fatalf("JSON = %s, want audio_tracks:[]", raw)
	}

	// The cache-hit path must preserve the empty-slice contract too; a clone
	// built with append(nil, ...) would turn a zero-length slice into nil.
	cached, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatalf("cached Probe: %v", err)
	}
	if cached.Tracks == nil {
		t.Fatal("cached Tracks is nil, want an empty slice")
	}
	cachedRaw, err := json.Marshal(cached)
	if err != nil {
		t.Fatalf("cached Marshal: %v", err)
	}
	if !strings.Contains(string(cachedRaw), `"audio_tracks":[]`) {
		t.Fatalf("cached JSON = %s, want audio_tracks:[]", cachedRaw)
	}
}

func TestProbeReturnsCopyOfCachedResult(t *testing.T) {
	fr := &fakeRunner{out: []byte(fakeProbeJSON)}
	p := New(Dependencies{Run: fr.run})
	path := filepath.Join(t.TempDir(), "movie.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	first.Tracks[0].Title = "mutated"
	second, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if second.Tracks[0].Title != "Dubbing" {
		t.Errorf("cached Title = %q, want Dubbing (mutation leaked)", second.Tracks[0].Title)
	}
}

// TestParseFrameRate pins the one rational parser both ingest and mux use.
// The 240 fps bound is a plausibility guard, not a film limit: ffprobe states
// container artefacts such as 90000/1 on some MPEG-TS streams, and a fabricated
// rate would make the sync cross-check invent a disagreement.
func TestParseFrameRate(t *testing.T) {
	cases := []struct {
		raw    string
		want   float64
		wantOK bool
	}{
		{"24000/1001", 24000.0 / 1001.0, true},
		{"25", 25, true},
		{"240/1", 240, true},
		{"240.001", 0, false},
		{"90000/1", 0, false},
		{"0/0", 0, false},
		{"1/0", 0, false},
		{"N/A", 0, false},
		{"", 0, false},
		{"NaN/1", 0, false},
		{"Inf/1", 0, false},
	}
	for _, tc := range cases {
		got, ok := ParseFrameRate(tc.raw)
		if ok != tc.wantOK {
			t.Errorf("ParseFrameRate(%q) ok = %v, want %v", tc.raw, ok, tc.wantOK)
			continue
		}
		if ok && math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("ParseFrameRate(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

// probeVideoJSON probes one hand-written ffprobe document through a file that
// exists, and returns the parsed result. Each call builds its own Prober so the
// LRU cache cannot serve a previous document.
func probeVideoJSON(t *testing.T, payload string) *MediaInfo {
	t.Helper()
	p := New(Dependencies{Run: func(context.Context, string, ...string) ([]byte, error) {
		return []byte(payload), nil
	}})
	path := filepath.Join(t.TempDir(), "source.mkv")
	if err := os.WriteFile(path, []byte("media"), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := p.Probe(context.Background(), path)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	return info
}

// TestProbeReadsTheFirstVideoFrameRate proves the ingest probe produces the
// sequence an audio track is extracted from, in the same single ffprobe pass.
func TestProbeReadsTheFirstVideoFrameRate(t *testing.T) {
	info := probeVideoJSON(t, `{
	  "streams": [
	    {"index":0,"codec_name":"h264","codec_type":"video","avg_frame_rate":"25/1","r_frame_rate":"25/1"},
	    {"index":1,"codec_name":"aac","codec_type":"audio","channels":2,"sample_rate":"48000"}
	  ],
	  "format":{"format_name":"matroska,webm","duration":"10.000000"}
	}`)
	if info.VideoFPS != 25 {
		t.Errorf("VideoFPS = %v, want 25", info.VideoFPS)
	}
	if len(info.Tracks) != 1 {
		t.Fatalf("audio tracks = %d, want 1", len(info.Tracks))
	}
	if info.Tracks[0].Index != 1 {
		t.Errorf("audio stream index = %d, want 1 (video stream untouched)", info.Tracks[0].Index)
	}
}

// TestProbeFrameRatePrefersAverage: the container's played clock wins over the
// nominal rate.
func TestProbeFrameRatePrefersAverage(t *testing.T) {
	info := probeVideoJSON(t, `{"streams":[{"index":0,"codec_type":"video","avg_frame_rate":"24000/1001","r_frame_rate":"30/1"}]}`)
	if want := 24000.0 / 1001.0; math.Abs(info.VideoFPS-want) > 1e-9 {
		t.Errorf("VideoFPS = %v, want %v (avg_frame_rate)", info.VideoFPS, want)
	}
}

// TestProbeFrameRateFallsBackToRaw: an unstated average rate falls back to
// r_frame_rate rather than reading as no rate.
func TestProbeFrameRateFallsBackToRaw(t *testing.T) {
	info := probeVideoJSON(t, `{"streams":[{"index":0,"codec_type":"video","avg_frame_rate":"0/0","r_frame_rate":"25/1"}]}`)
	if info.VideoFPS != 25 {
		t.Errorf("VideoFPS = %v, want 25 (r_frame_rate)", info.VideoFPS)
	}
}

// TestProbeFrameRateSkipsAttachedPictures: cover art is a video stream to
// ffprobe but not the picture's clock, so it neither supplies a rate nor
// consumes the "first real video" slot.
func TestProbeFrameRateSkipsAttachedPictures(t *testing.T) {
	t.Run("attached picture then real video", func(t *testing.T) {
		info := probeVideoJSON(t, `{"streams":[
		  {"index":0,"codec_type":"video","avg_frame_rate":"90000/1","r_frame_rate":"90000/1","disposition":{"attached_pic":1}},
		  {"index":1,"codec_type":"video","avg_frame_rate":"25/1","r_frame_rate":"25/1","disposition":{"attached_pic":0}}
		]}`)
		if info.VideoFPS != 25 {
			t.Errorf("VideoFPS = %v, want 25 from the real video stream", info.VideoFPS)
		}
	})
	t.Run("attached picture only", func(t *testing.T) {
		info := probeVideoJSON(t, `{"streams":[
		  {"index":0,"codec_type":"video","avg_frame_rate":"25/1","r_frame_rate":"25/1","disposition":{"attached_pic":1}}
		]}`)
		if info.VideoFPS != 0 {
			t.Errorf("VideoFPS = %v, want 0 (no real video stream)", info.VideoFPS)
		}
	})
}

// TestProbeFrameRateUnknownForNoVideoOrNoRate pins every "do not guess" case,
// including a later rated video after an unrated first one: no scanning.
func TestProbeFrameRateUnknownForNoVideoOrNoRate(t *testing.T) {
	cases := map[string]string{
		"audio only": `{"streams":[{"index":0,"codec_type":"audio","channels":2}]}`,
		"unstated":   `{"streams":[{"index":0,"codec_type":"video","avg_frame_rate":"N/A","r_frame_rate":"N/A"}]}`,
		"zero ratio": `{"streams":[{"index":0,"codec_type":"video","avg_frame_rate":"0/0","r_frame_rate":"0/0"}]}`,
		"first unrated, later rated": `{"streams":[
		  {"index":0,"codec_type":"video"},
		  {"index":1,"codec_type":"video","avg_frame_rate":"25/1","r_frame_rate":"25/1"}
		]}`,
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			if info := probeVideoJSON(t, payload); info.VideoFPS != 0 {
				t.Errorf("VideoFPS = %v, want 0", info.VideoFPS)
			}
		})
	}
}
