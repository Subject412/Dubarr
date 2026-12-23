package libraryimport

import (
	"context"
	"errors"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/arr"
)

// fakePathParser is a Sonarr-shaped parser: Parse plus the optional ParsePath
// fallback, with both answers scripted by the test.
type fakePathParser struct {
	parsed     arr.ParseResult
	parseErr   error
	pathParsed arr.ParseResult
	pathErr    error
	parseCalls int
	pathCalls  int
	pathTitle  string
	pathValue  string
}

func (f *fakePathParser) Parse(context.Context, string) (arr.ParseResult, error) {
	f.parseCalls++
	return f.parsed, f.parseErr
}

func (f *fakePathParser) ParsePath(_ context.Context, title, path string) (arr.ParseResult, error) {
	f.pathCalls++
	f.pathTitle = title
	f.pathValue = path
	return f.pathParsed, f.pathErr
}

func (f *fakePathParser) Lookup(context.Context, string) ([]arr.LookupResult, error) {
	return nil, nil
}

// fakeTitleOnlyParser is a Radarr-shaped parser: it does not implement
// pathParser, so parseRelease must never attempt a path fallback against it.
type fakeTitleOnlyParser struct {
	parsed     arr.ParseResult
	parseErr   error
	parseCalls int
}

func (f *fakeTitleOnlyParser) Parse(context.Context, string) (arr.ParseResult, error) {
	f.parseCalls++
	return f.parsed, f.parseErr
}

func (f *fakeTitleOnlyParser) Lookup(context.Context, string) ([]arr.LookupResult, error) {
	return nil, nil
}

func TestParseReleasePathFallback(t *testing.T) {
	titleOnly := arr.ParseResult{Parsed: true, Title: "Smerfy", Year: 2011}
	pathParsed := arr.ParseResult{
		Parsed:         true,
		Title:          "Smerfy",
		Year:           2011,
		SeasonNumbers:  []int{1},
		EpisodeNumbers: []int{1},
	}

	t.Run("title parse without coordinates falls back to path", func(t *testing.T) {
		p := &fakePathParser{parsed: titleOnly, pathParsed: pathParsed}
		got, err := parseRelease(context.Background(), p, "Override.Smerfy", "/tv/Smerfy/Season 1/file.mkv")
		if err != nil {
			t.Fatalf("parseRelease: %v", err)
		}
		if p.parseCalls != 1 || p.pathCalls != 1 {
			t.Fatalf("parse calls = %d path calls = %d, want 1/1", p.parseCalls, p.pathCalls)
		}
		if p.pathTitle != "Override.Smerfy" || p.pathValue != "/tv/Smerfy/Season 1/file.mkv" {
			t.Errorf("ParsePath args = %q/%q, want the override title and row path", p.pathTitle, p.pathValue)
		}
		if len(got.SeasonNumbers) != 1 || got.SeasonNumbers[0] != 1 {
			t.Errorf("coordinates = %v/%v, want the path parse result", got.SeasonNumbers, got.EpisodeNumbers)
		}
	})

	t.Run("title parse with coordinates skips path", func(t *testing.T) {
		p := &fakePathParser{
			parsed: arr.ParseResult{
				Parsed:         true,
				Title:          "Smerfy",
				Year:           2011,
				SeasonNumbers:  []int{1},
				EpisodeNumbers: []int{1},
			},
			pathParsed: pathParsed,
		}
		got, err := parseRelease(context.Background(), p, "Smerfy", "/tv/Smerfy/file.mkv")
		if err != nil {
			t.Fatalf("parseRelease: %v", err)
		}
		if p.pathCalls != 0 {
			t.Errorf("ParsePath calls = %d, want 0 when title parse carries coordinates", p.pathCalls)
		}
		if got.Title != "Smerfy" {
			t.Errorf("title = %q, want the title parse result", got.Title)
		}
	})

	t.Run("empty path skips path", func(t *testing.T) {
		p := &fakePathParser{parsed: titleOnly, pathParsed: pathParsed}
		if _, err := parseRelease(context.Background(), p, "Smerfy", "   "); err != nil {
			t.Fatalf("parseRelease: %v", err)
		}
		if p.pathCalls != 0 {
			t.Errorf("ParsePath calls = %d, want 0 for an empty path", p.pathCalls)
		}
	})

	t.Run("path parse error keeps the title-only verdict", func(t *testing.T) {
		p := &fakePathParser{
			parsed:     titleOnly,
			pathErr:    errors.New("path parse failed"),
			pathParsed: pathParsed,
		}
		got, err := parseRelease(context.Background(), p, "Smerfy", "/tv/Smerfy/file.mkv")
		if err != nil {
			t.Fatalf("parseRelease returned an error: %v", err)
		}
		if p.pathCalls != 1 {
			t.Fatalf("ParsePath calls = %d, want 1", p.pathCalls)
		}
		if got.Title != "Smerfy" || len(got.SeasonNumbers) != 0 || len(got.EpisodeNumbers) != 0 {
			t.Errorf("result = %+v, want the title-only verdict", got)
		}
	})

	t.Run("path result without coordinates keeps the title-only verdict", func(t *testing.T) {
		p := &fakePathParser{parsed: titleOnly, pathParsed: titleOnly}
		got, err := parseRelease(context.Background(), p, "Smerfy", "/tv/Smerfy/file.mkv")
		if err != nil {
			t.Fatalf("parseRelease: %v", err)
		}
		if p.pathCalls != 1 {
			t.Fatalf("ParsePath calls = %d, want 1", p.pathCalls)
		}
		if got.Title != titleOnly.Title || got.Year != titleOnly.Year {
			t.Errorf("result = %+v, want the title-only verdict", got)
		}
	})

	t.Run("radarr-shaped parser never gets a path call", func(t *testing.T) {
		p := &fakeTitleOnlyParser{parsed: arr.ParseResult{Parsed: true, Title: "Shrek", Year: 2001}}
		got, err := parseRelease(context.Background(), p, "Shrek.2001", "/movies/Shrek.mkv")
		if err != nil {
			t.Fatalf("parseRelease: %v", err)
		}
		if p.parseCalls != 1 || got.Title != "Shrek" {
			t.Errorf("result = %+v calls = %d, want the title-only parse", got, p.parseCalls)
		}
	})

	t.Run("parse error is returned and path is not tried", func(t *testing.T) {
		parseErr := errors.New("parse failed")
		p := &fakePathParser{parseErr: parseErr, pathParsed: pathParsed}
		if _, err := parseRelease(context.Background(), p, "Smerfy", "/tv/Smerfy/file.mkv"); !errors.Is(err, parseErr) {
			t.Fatalf("err = %v, want %v", err, parseErr)
		}
		if p.pathCalls != 0 {
			t.Errorf("ParsePath calls = %d, want 0 after a parse error", p.pathCalls)
		}
	})
}
