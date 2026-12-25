package naming

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustRender(t *testing.T, mediaType string, tr Track) string {
	t.Helper()
	stem, err := Render(mediaType, tr)
	if err != nil {
		t.Fatalf("Render(%q, %+v): %v", mediaType, tr, err)
	}
	return stem
}

func mustParseCanonical(t *testing.T, name string) Parsed {
	t.Helper()
	p, err := Parse(name)
	if err != nil {
		t.Fatalf("Parse(%q): %v", name, err)
	}
	return p
}

func TestRenderMovieCanonical(t *testing.T) {
	tests := []struct {
		name string
		tr   Track
		want string
	}{
		{
			name: "full movie",
			tr: Track{
				Title:    "Spirited Away",
				Year:     2001,
				TMDBID:   129,
				IMDBID:   "tt0245429",
				Variant:  "dubbing",
				Role:     "archival",
				LangISO2: "pl",
			},
			want: "Spirited Away (2001) [tmdb-129] [imdb-tt0245429] [Dubbing] [Archival]",
		},
		{
			name: "movie without imdb",
			tr: Track{
				Title:    "Spirited Away",
				Year:     2001,
				TMDBID:   129,
				Variant:  "dubbing",
				Role:     "reference",
				LangISO2: "pl",
			},
			want: "Spirited Away (2001) [tmdb-129] [Dubbing] [Reference]",
		},
		{
			name: "year omitted when zero",
			tr: Track{
				Title:    "Spirited Away",
				TMDBID:   129,
				Variant:  "standard",
				Role:     "archival",
				LangISO2: "pl",
			},
			want: "Spirited Away [tmdb-129] [Standard] [Archival]",
		},
		{
			name: "negative year omitted",
			tr: Track{
				Title:    "Spirited Away",
				Year:     -5,
				TMDBID:   129,
				Variant:  "lektor",
				Role:     "archival",
				LangISO2: "de",
			},
			want: "Spirited Away [tmdb-129] [Lektor] [Archival]",
		},
		{
			name: "title cleaned and variant normalized",
			tr: Track{
				Title:    "A/B: C?",
				Year:     2001,
				TMDBID:   7,
				Variant:  " Standard ",
				Role:     " Archival ",
				LangISO2: "en",
			},
			want: "A B C (2001) [tmdb-7] [Standard] [Archival]",
		},
		{
			name: "invalid imdb omitted",
			tr: Track{
				Title:    "Spirited Away",
				Year:     2001,
				TMDBID:   129,
				IMDBID:   "tt123",
				Variant:  "dubbing",
				Role:     "archival",
				LangISO2: "pl",
			},
			want: "Spirited Away (2001) [tmdb-129] [Dubbing] [Archival]",
		},
		{
			name: "uppercase imdb omitted",
			tr: Track{
				Title:    "Spirited Away",
				Year:     2001,
				TMDBID:   129,
				IMDBID:   "TT0245429",
				Variant:  "dubbing",
				Role:     "archival",
				LangISO2: "pl",
			},
			want: "Spirited Away (2001) [tmdb-129] [Dubbing] [Archival]",
		},
		{
			name: "eight digit imdb accepted",
			tr: Track{
				Title:    "Spirited Away",
				Year:     2001,
				TMDBID:   129,
				IMDBID:   "tt12345678",
				Variant:  "commentary",
				Role:     "reference",
				LangISO2: "pl",
			},
			want: "Spirited Away (2001) [tmdb-129] [imdb-tt12345678] [Commentary] [Reference]",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustRender(t, "movie", tc.tr); got != tc.want {
				t.Fatalf("stem = %q, want %q", got, tc.want)
			}
		})
	}

	tr := Track{
		Title:    "Spirited Away",
		Year:     2001,
		TMDBID:   129,
		IMDBID:   "tt0245429",
		Variant:  "dubbing",
		Role:     "archival",
		LangISO2: "pl",
	}
	stem := mustRender(t, "movie", tr)
	wantPath := "/vault/Spirited Away (2001)/Spirited Away (2001) [tmdb-129] [imdb-tt0245429] [Dubbing] [Archival].pl.mka"
	if got := VaultPath("/vault/Spirited Away (2001)", tr, stem); got != wantPath {
		t.Fatalf("VaultPath = %q, want %q", got, wantPath)
	}
}

func TestRenderEpisodeCanonical(t *testing.T) {
	tests := []struct {
		name string
		tr   Track
		want string
	}{
		{
			name: "full episode",
			tr: Track{
				Title:    "The Office",
				Season:   2,
				Episode:  3,
				TVDBID:   81189,
				IMDBID:   "tt0386676",
				Variant:  "lektor",
				Role:     "archival",
				LangISO2: "pl",
			},
			want: "The Office - S02E03 [tvdb-81189] [imdb-tt0386676] [Lektor] [Archival]",
		},
		{
			name: "episode without imdb ignores year",
			tr: Track{
				Title:    "The Office",
				Year:     2005,
				Season:   2,
				Episode:  3,
				TVDBID:   81189,
				Variant:  "standard",
				Role:     "reference",
				LangISO2: "pl",
			},
			want: "The Office - S02E03 [tvdb-81189] [Standard] [Reference]",
		},
		{
			name: "hundred-scale season and episode",
			tr: Track{
				Title:    "Show",
				Season:   100,
				Episode:  100,
				TVDBID:   1,
				Variant:  "dubbing",
				Role:     "archival",
				LangISO2: "en",
			},
			want: "Show - S100E100 [tvdb-1] [Dubbing] [Archival]",
		},
		{
			name: "specials season zero",
			tr: Track{
				Title:    "Show",
				Season:   0,
				Episode:  1,
				TVDBID:   1,
				Variant:  "dubbing",
				Role:     "archival",
				LangISO2: "en",
			},
			want: "Show - S00E01 [tvdb-1] [Dubbing] [Archival]",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := mustRender(t, "series", tc.tr); got != tc.want {
				t.Fatalf("stem = %q, want %q", got, tc.want)
			}
		})
	}

	tr := Track{
		Title:    "The Office",
		Season:   2,
		Episode:  3,
		TVDBID:   81189,
		IMDBID:   "tt0386676",
		Variant:  "lektor",
		Role:     "archival",
		LangISO2: "pl",
	}
	stem := mustRender(t, "series", tr)
	wantPath := "/vault/The Office (2005)/Season 02/The Office - S02E03 [tvdb-81189] [imdb-tt0386676] [Lektor] [Archival].pl.mka"
	if got := VaultPath("/vault/The Office (2005)/Season 02", tr, stem); got != wantPath {
		t.Fatalf("VaultPath = %q, want %q", got, wantPath)
	}
}

func TestRenderRefusesInvalidInput(t *testing.T) {
	baseMovie := Track{
		Title: "Spirited Away", Year: 2001, TMDBID: 129,
		Variant: "dubbing", Role: "archival", LangISO2: "pl",
	}
	baseEpisode := Track{
		Title: "The Office", Season: 2, Episode: 3, TVDBID: 81189,
		Variant: "dubbing", Role: "archival", LangISO2: "pl",
	}
	tests := []struct {
		name      string
		mediaType string
		tr        Track
		wantErr   string
	}{
		{name: "unknown media type", mediaType: "episode", tr: baseMovie, wantErr: "media type"},
		{name: "empty media type", mediaType: "", tr: baseMovie, wantErr: "media type"},
		{name: "movie missing tmdb", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.TMDBID = 0 }), wantErr: "tmdb"},
		{name: "movie missing tmdb names movie", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.TMDBID = -1 }), wantErr: "movie"},
		{name: "series missing tvdb", mediaType: "series", tr: mutate(baseEpisode, func(tr *Track) { tr.TVDBID = 0 }), wantErr: "tvdb"},
		{name: "series missing tvdb names series", mediaType: "series", tr: mutate(baseEpisode, func(tr *Track) { tr.TVDBID = -1 }), wantErr: "series"},
		{name: "series episode zero", mediaType: "series", tr: mutate(baseEpisode, func(tr *Track) { tr.Episode = 0 }), wantErr: "episode"},
		{name: "series negative season", mediaType: "series", tr: mutate(baseEpisode, func(tr *Track) { tr.Season = -1 }), wantErr: "season"},
		{name: "empty title", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.Title = "   " }), wantErr: "title"},
		{name: "uncleanable title", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.Title = "///..." }), wantErr: "title"},
		{name: "unknown variant", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.Variant = "surround" }), wantErr: "variant"},
		{name: "empty variant", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.Variant = "" }), wantErr: "variant"},
		{name: "unknown role", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.Role = "archived" }), wantErr: "role"},
		{name: "empty role", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.Role = "" }), wantErr: "role"},
		{name: "empty language", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.LangISO2 = "" }), wantErr: "language"},
		{name: "one-letter language", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.LangISO2 = "p" }), wantErr: "language"},
		{name: "three-letter language", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.LangISO2 = "pol" }), wantErr: "language"},
		{name: "uppercase language", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.LangISO2 = "PL" }), wantErr: "language"},
		{name: "digit language", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.LangISO2 = "p1" }), wantErr: "language"},
		{name: "padded language", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.LangISO2 = " pl" }), wantErr: "language"},
		{name: "year over four digits", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.Year = 10000 }), wantErr: "year"},
		{name: "over-long stem", mediaType: "movie", tr: mutate(baseMovie, func(tr *Track) { tr.Title = strings.Repeat("b", MaxStemBytes) }), wantErr: "200"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Render(tc.mediaType, tc.tr)
			if err == nil {
				t.Fatalf("Render(%q, %+v) = nil error, want %q", tc.mediaType, tc.tr, tc.wantErr)
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.wantErr) {
				t.Fatalf("Render error = %q, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func mutate(tr Track, fn func(*Track)) Track {
	fn(&tr)
	return tr
}

func TestParseCanonicalRoundTrip(t *testing.T) {
	tests := []struct {
		name string
		file string
		want Parsed
	}{
		{
			name: "full movie",
			file: "Spirited Away (2001) [tmdb-129] [imdb-tt0245429] [Dubbing] [Archival].pl.mka",
			want: Parsed{
				MediaType: "movie", Title: "Spirited Away", Year: 2001, TMDBID: 129,
				IMDBID: "tt0245429", Variant: "dubbing", Role: "archival", LangISO2: "pl",
			},
		},
		{
			name: "movie without imdb",
			file: "Spirited Away (2001) [tmdb-129] [Dubbing] [Reference].pl.mka",
			want: Parsed{
				MediaType: "movie", Title: "Spirited Away", Year: 2001, TMDBID: 129,
				Variant: "dubbing", Role: "reference", LangISO2: "pl",
			},
		},
		{
			name: "movie without year",
			file: "Spirited Away [tmdb-129] [Standard] [Archival].pl.mka",
			want: Parsed{
				MediaType: "movie", Title: "Spirited Away", TMDBID: 129,
				Variant: "standard", Role: "archival", LangISO2: "pl",
			},
		},
		{
			name: "full episode",
			file: "The Office - S02E03 [tvdb-81189] [imdb-tt0386676] [Lektor] [Archival].pl.mka",
			want: Parsed{
				MediaType: "series", Title: "The Office", Season: 2, Episode: 3, TVDBID: 81189,
				IMDBID: "tt0386676", Variant: "lektor", Role: "archival", LangISO2: "pl",
			},
		},
		{
			name: "episode without imdb",
			file: "The Office - S02E03 [tvdb-81189] [Original] [Reference].en.mka",
			want: Parsed{
				MediaType: "series", Title: "The Office", Season: 2, Episode: 3, TVDBID: 81189,
				Variant: "original", Role: "reference", LangISO2: "en",
			},
		},
		{
			name: "hundred scale",
			file: "Show - S100E100 [tvdb-1] [Commentary] [Archival].pl.mka",
			want: Parsed{
				MediaType: "series", Title: "Show", Season: 100, Episode: 100, TVDBID: 1,
				Variant: "commentary", Role: "archival", LangISO2: "pl",
			},
		},
		{
			name: "specials",
			file: "Show - S00E01 [tvdb-1] [Standard] [Archival].pl.mka",
			want: Parsed{
				MediaType: "series", Title: "Show", Season: 0, Episode: 1, TVDBID: 1,
				Variant: "standard", Role: "archival", LangISO2: "pl",
			},
		},
		{
			name: "title with brackets and dash",
			file: "[REC] - Extended (2007) [tmdb-8329] [Dubbing] [Archival].pl.mka",
			want: Parsed{
				MediaType: "movie", Title: "[REC] - Extended", Year: 2007, TMDBID: 8329,
				Variant: "dubbing", Role: "archival", LangISO2: "pl",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := mustParseCanonical(t, tc.file)
			if got != tc.want {
				t.Fatalf("Parse(%q) = %+v, want %+v", tc.file, got, tc.want)
			}
		})
	}
}

func TestParseRejectsNonCanonicalNames(t *testing.T) {
	validMovie := "Spirited Away (2001) [tmdb-129] [imdb-tt0245429] [Dubbing] [Archival].pl.mka"
	validEpisode := "The Office - S02E03 [tvdb-81189] [imdb-tt0386676] [Lektor] [Archival].pl.mka"
	if _, err := Parse(validMovie); err != nil {
		t.Fatalf("control movie did not parse: %v", err)
	}
	if _, err := Parse(validEpisode); err != nil {
		t.Fatalf("control episode did not parse: %v", err)
	}

	tests := []struct {
		name    string
		file    string
		wantErr string
	}{
		{name: "empty", file: "", wantErr: "empty"},
		{name: "path separator", file: "folder/" + validMovie, wantErr: "basename"},
		{name: "missing mka", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [Archival].pl", wantErr: ".mka"},
		{name: "missing language", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [Archival].mka", wantErr: "language"},
		{name: "uppercase language", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [Archival].PL.mka", wantErr: "language"},
		{name: "one letter language", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [Archival].p.mka", wantErr: "language"},
		{name: "three letter language", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [Archival].pol.mka", wantErr: "language"},
		{name: "old movie template", file: "Spirited Away (2001) [Dubbing EAC3 5.1].pl.mka", wantErr: "role"},
		{name: "old episode template", file: "The Office - S02E03 - Office Olympics [Lektor EAC3 2.0].pl.mka", wantErr: "role"},
		{name: "missing variant group", file: "Spirited Away (2001) [tmdb-129] [Archival].pl.mka", wantErr: "variant"},
		{name: "missing role group", file: "Spirited Away (2001) [tmdb-129] [Dubbing].pl.mka", wantErr: "role"},
		{name: "wrong group order", file: "Spirited Away (2001) [Dubbing] [tmdb-129] [Archival].pl.mka", wantErr: "variant"},
		{name: "swapped variant and role", file: "Spirited Away (2001) [tmdb-129] [Archival] [Dubbing].pl.mka", wantErr: "role"},
		{name: "lowercased variant", file: "Spirited Away (2001) [tmdb-129] [dubbing] [Archival].pl.mka", wantErr: "variant"},
		{name: "lowercased role", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [archival].pl.mka", wantErr: "role"},
		{name: "uppercased variant", file: "Spirited Away (2001) [tmdb-129] [DUBBING] [Archival].pl.mka", wantErr: "variant"},
		{name: "uppercased role", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [ARCHIVAL].pl.mka", wantErr: "role"},
		{name: "uppercased imdb prefix", file: "Spirited Away (2001) [tmdb-129] [IMDB-tt0245429] [Dubbing] [Archival].pl.mka", wantErr: "imdb"},
		{name: "uppercased tmdb prefix", file: "Spirited Away (2001) [TMDB-129] [Dubbing] [Archival].pl.mka", wantErr: "tmdb"},
		{name: "extra bracket after role", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [Archival] [Extra].pl.mka", wantErr: "role"},
		{name: "extra bracket between variant and role", file: "Spirited Away (2001) [tmdb-129] [Dubbing] [Extra] [Archival].pl.mka", wantErr: "variant"},
		{name: "hidden duplicate tmdb in title", file: "Spirited Away (2001) [tmdb-129] [tmdb-130] [Dubbing] [Archival].pl.mka", wantErr: "title"},
		{name: "hidden tvdb in movie", file: "Spirited Away (2001) [tvdb-129] [tmdb-1] [Dubbing] [Archival].pl.mka", wantErr: "title"},
		{name: "duplicate imdb", file: "Spirited Away (2001) [tmdb-129] [imdb-tt0245429] [imdb-tt0245428] [Dubbing] [Archival].pl.mka", wantErr: "imdb"},
		{name: "imdb before tmdb", file: "Spirited Away (2001) [imdb-tt0245429] [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "title"},
		{name: "one digit season", file: "The Office - S2E03 [tvdb-81189] [Lektor] [Archival].pl.mka", wantErr: "episode"},
		{name: "one digit episode", file: "The Office - S02E3 [tvdb-81189] [Lektor] [Archival].pl.mka", wantErr: "episode"},
		{name: "missing episode marker", file: "The Office [tvdb-81189] [Lektor] [Archival].pl.mka", wantErr: "episode"},
		{name: "three digit year", file: "Spirited Away (201) [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "year"},
		{name: "five digit year", file: "Spirited Away (20001) [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "year"},
		{name: "imdb too short", file: "Spirited Away (2001) [tmdb-129] [imdb-tt123] [Dubbing] [Archival].pl.mka", wantErr: "imdb"},
		{name: "imdb too long", file: "Spirited Away (2001) [tmdb-129] [imdb-tt123456789] [Dubbing] [Archival].pl.mka", wantErr: "imdb"},
		{name: "imdb missing tt", file: "Spirited Away (2001) [tmdb-129] [imdb-1234567] [Dubbing] [Archival].pl.mka", wantErr: "imdb"},
		{name: "movie with episode marker", file: "Spirited Away - S01E01 [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "episode"},
		{name: "episode with year", file: "The Office (2005) - S02E03 [tvdb-81189] [Lektor] [Archival].pl.mka", wantErr: "year"},
		{name: "episode with tmdb primary", file: "The Office - S02E03 [tmdb-129] [Lektor] [Archival].pl.mka", wantErr: "movie"},
		{name: "episode with tvdb but no episode", file: "The Office - [tvdb-81189] [Lektor] [Archival].pl.mka", wantErr: "episode"},
		{name: "episode extra marker in title", file: "The Office - S01E01 - S02E03 [tvdb-81189] [Lektor] [Archival].pl.mka", wantErr: "title"},
		{name: "movie missing primary id", file: "Spirited Away (2001) [Dubbing] [Archival].pl.mka", wantErr: "primary id"},
		{name: "malformed tmdb id", file: "Spirited Away (2001) [tmdb-abc] [Dubbing] [Archival].pl.mka", wantErr: "tmdb"},
		{name: "zero tmdb id", file: "Spirited Away (2001) [tmdb-0] [Dubbing] [Archival].pl.mka", wantErr: "tmdb"},
		{name: "leading zero tmdb id", file: "Spirited Away (2001) [tmdb-0129] [Dubbing] [Archival].pl.mka", wantErr: "tmdb"},
		{name: "leading zero padding round trip", file: "The Office - S002E003 [tvdb-81189] [Lektor] [Archival].pl.mka", wantErr: "canonical"},
		{name: "leading/trailing space in title", file: " Spirited Away (2001) [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "clean"},
		{name: "double space in title", file: "Spirited  Away (2001) [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "clean"},
		{name: "forbidden character in title", file: "A:B (2001) [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "clean"},
		{name: "trailing dot in title", file: "Spirited Away. (2001) [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "clean"},
		{name: "trailing separator on movie", file: "Spirited Away - [tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "separator"},
		{name: "trailing separator on episode", file: "The Office - - S02E03 [tvdb-81189] [Lektor] [Archival].pl.mka", wantErr: "separator"},
		{name: "no space before bracket", file: "Spirited Away (2001)[tmdb-129] [Dubbing] [Archival].pl.mka", wantErr: "missing"},
		{name: "joined brackets", file: "Spirited Away (2001) [tmdb-129] [Dubbing][Archival].pl.mka", wantErr: "role"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.file)
			if err == nil {
				t.Fatalf("Parse(%q) = nil error, want %q", tc.file, tc.wantErr)
			}
			if !strings.Contains(strings.ToLower(err.Error()), tc.wantErr) {
				t.Fatalf("Parse(%q) error = %q, want it to contain %q", tc.file, err, tc.wantErr)
			}
		})
	}
}

func TestCleanTitleStripsForbiddenCharacters(t *testing.T) {
	cases := map[string]string{
		"A/B: C?":            "A B C",
		`a\b*c"d<e>f|g`:      "a b c d e f g",
		"  .Trailing dots. ": "Trailing dots",
		"Tab\there":          "Tab here",
		"CON":                "CON", // reserved names are a CleanFileName concern
	}
	for in, want := range cases {
		if got := CleanTitle(in); got != want {
			t.Fatalf("CleanTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanFileNameRejectsReservedAndDotNames(t *testing.T) {
	for _, bad := range []string{"CON", "con", "NUL", "COM1", "com9", "LPT9", ".", "..", "   "} {
		if _, err := CleanFileName(bad); err == nil {
			t.Fatalf("CleanFileName(%q) = nil error, want a refusal", bad)
		}
	}
	for _, good := range []string{"Spirited Away (2001)", "CON (2001)", "Contact", "Season 02"} {
		if _, err := CleanFileName(good); err != nil {
			t.Fatalf("CleanFileName(%q) = %v, want nil", good, err)
		}
	}
	// The device-name rule reaches past an extension, which is how an SMB
	// client resolves it.
	if _, err := CleanFileName("CON.pl"); err == nil {
		t.Fatal("CleanFileName(\"CON.pl\") = nil error, want a refusal")
	}
}

func TestCleanStemTerminalRules(t *testing.T) {
	for _, bad := range []string{"", ".", "..", "CON", "con.pl", "foo.mka", "foo.MKA", strings.Repeat("a", MaxStemBytes+1)} {
		if _, err := cleanStem(bad); err == nil {
			t.Fatalf("cleanStem(%q) = nil error, want a refusal", bad)
		}
	}
	if _, err := cleanStem("Spirited Away (2001) [tmdb-129] [Dubbing] [Archival]"); err != nil {
		t.Fatalf("cleanStem(valid) = %v, want nil", err)
	}
}

func TestVaultPathAlwaysAppendsIso2Suffix(t *testing.T) {
	tr := Track{LangISO2: "pl"}
	if got, want := VaultPath("/vault/Show", tr, "Stem"), "/vault/Show/Stem.pl.mka"; got != want {
		t.Fatalf("VaultPath = %q, want %q", got, want)
	}
	if got, want := VaultPath("/vault/Show/Season 02", tr, "Stem"), "/vault/Show/Season 02/Stem.pl.mka"; got != want {
		t.Fatalf("VaultPath = %q, want %q", got, want)
	}
	iso2, base := "pl", "Spirited Away (2001)"
	want := filepath.Join("/vault", base+"."+iso2+".mka")
	if got := VaultPath("/vault", Track{LangISO2: iso2}, base); got != want {
		t.Fatalf("VaultPath = %q, want %q", got, want)
	}
}

// TestFilenameIDsParsesTmdbImdbTvdb pins the three token kinds in one release
// name, brace style, each landing in its own field and nothing else.
func TestFilenameIDsParsesTmdbImdbTvdb(t *testing.T) {
	got := FilenameIDs("Shrek (2001) {tmdb-808} {imdb-tt0126029} {tvdb-81189}.mkv")
	want := ReleaseIDs{TMDBID: 808, IMDBID: "tt0126029", TVDBID: 81189}
	if got != want {
		t.Fatalf("FilenameIDs = %+v, want %+v", got, want)
	}
}

// TestFilenameIDsParsesBracketedImdbToken is the lab fixture, verbatim: a
// yearless source renamed in the ArcA310 style must carry its imdb id, because
// square brackets are first-class here, not a tolerated accident.
func TestFilenameIDsParsesBracketedImdbToken(t *testing.T) {
	const name = "Shrek (2001) - [ArcA310][Remux-2160p][HDR10][Opus 7.1][AV1][imdb-tt0126029]-EXAMPLEGRP.mkv"
	got := FilenameIDs(name)
	if got.IMDBID != "tt0126029" {
		t.Fatalf("IMDBID = %q, want tt0126029 from the real fixture name", got.IMDBID)
	}
	if got.TMDBID != 0 || got.TVDBID != 0 {
		t.Fatalf("FilenameIDs = %+v, want only the imdb token", got)
	}
}

// TestFilenameIDsAcceptsBraceAndBracketForEveryKind pins both delimiter styles
// and the case-insensitive kind; a brace token and a bracket token of the same
// value are one token, not a conflict.
func TestFilenameIDsAcceptsBraceAndBracketForEveryKind(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want ReleaseIDs
	}{
		{name: "tmdb brackets", in: "Shrek [tmdb-808]", want: ReleaseIDs{TMDBID: 808}},
		{name: "tmdb braces", in: "Shrek {tmdb-808}", want: ReleaseIDs{TMDBID: 808}},
		{name: "tvdb brackets", in: "Show [tvdb-81189]", want: ReleaseIDs{TVDBID: 81189}},
		{name: "tvdb braces", in: "Show {tvdb-81189}", want: ReleaseIDs{TVDBID: 81189}},
		{name: "imdb brackets", in: "Shrek [imdb-tt0126029]", want: ReleaseIDs{IMDBID: "tt0126029"}},
		{name: "imdb braces", in: "Shrek {imdb-tt0126029}", want: ReleaseIDs{IMDBID: "tt0126029"}},
		{name: "kind is case-insensitive", in: "Shrek [TMDB-808] {Imdb-TT0126029} [TvDb-81189]",
			want: ReleaseIDs{TMDBID: 808, IMDBID: "tt0126029", TVDBID: 81189}},
		{name: "same value in both styles", in: "Shrek {tmdb-808}[tmdb-808]",
			want: ReleaseIDs{TMDBID: 808}},
		{name: "same imdb value in both styles", in: "Shrek [imdb-TT0126029]{imdb-tt0126029}",
			want: ReleaseIDs{IMDBID: "tt0126029"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FilenameIDs(tc.in); got != tc.want {
				t.Fatalf("FilenameIDs(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

// TestFilenameIDsRejectsMalformedAndConflictingTokens pins the grammar's
// refusals: a mismatched delimiter pair, a non-digit value, an imdb id without
// its tt prefix, an unclosed token, and two different values of one kind (which
// makes that kind unusable rather than a coin toss). A conflict of one kind
// never poisons another.
func TestFilenameIDsRejectsMalformedAndConflictingTokens(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want ReleaseIDs
	}{
		{name: "mismatched pair", in: "Shrek {tmdb-808]", want: ReleaseIDs{}},
		{name: "mismatched pair the other way", in: "Shrek [tmdb-808}", want: ReleaseIDs{}},
		{name: "empty value", in: "Shrek {tmdb-}", want: ReleaseIDs{}},
		{name: "non-digit value", in: "Shrek {tmdb-abc}", want: ReleaseIDs{}},
		{name: "imdb without tt", in: "Shrek {imdb-123}", want: ReleaseIDs{}},
		{name: "tvdb with tt", in: "Show {tvdb-tt123}", want: ReleaseIDs{}},
		{name: "space instead of dash", in: "Shrek {tmdb 808}", want: ReleaseIDs{}},
		{name: "no delimiter", in: "Shrek tmdb-808", want: ReleaseIDs{}},
		{name: "unclosed brace", in: "Shrek {tmdb-808", want: ReleaseIDs{}},
		{name: "conflicting tmdb", in: "Shrek {tmdb-808}[tmdb-809]", want: ReleaseIDs{}},
		{name: "conflicting imdb", in: "Shrek {imdb-tt1}[imdb-tt2]", want: ReleaseIDs{}},
		{name: "conflicting tvdb", in: "Show {tvdb-1}[tvdb-2]", want: ReleaseIDs{}},
		{name: "one conflict leaves the other kinds", in: "Shrek {tmdb-808}[tmdb-809] [imdb-tt0126029]",
			want: ReleaseIDs{IMDBID: "tt0126029"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := FilenameIDs(tc.in); got != tc.want {
				t.Fatalf("FilenameIDs(%q) = %+v, want %+v", tc.in, got, tc.want)
			}
		})
	}
}

// TestFilenameIDsIgnoresWrongKindTokens pins that a token fills its own field
// only: an imdb-shaped value under tmdb is not a tmdb id, and a bare number
// under imdb is not an imdb id.
func TestFilenameIDsIgnoresWrongKindTokens(t *testing.T) {
	if got := FilenameIDs("Shrek {imdb-808}"); got.TMDBID != 0 || got.IMDBID != "" {
		t.Fatalf("FilenameIDs = %+v, want an imdb token to fill neither tmdb nor imdb", got)
	}
	if got := FilenameIDs("Shrek {tmdb-tt0126029}"); got.TMDBID != 0 || got.IMDBID != "" {
		t.Fatalf("FilenameIDs = %+v, want a tmdb token with an imdb-shaped value to be refused", got)
	}
	if got := FilenameIDs("Shrek {imdb-tt0126029}"); got.TMDBID != 0 || got.TVDBID != 0 {
		t.Fatalf("FilenameIDs = %+v, an imdb token must not fill the other numeric kinds", got)
	}
}

// TestTrashPathIsContainedAndUnique pins the Vault Trash name: one component
// below .trash, dated, scoped to the track and the old digest so two
// replacements cannot collide, and never able to escape the vault through the
// basename.
func TestTrashPathIsContainedAndUnique(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 34, 56, 0, time.UTC)
	const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	rel, err := TrashPath(41, sha, "Spirited Away (2001).pl.mka", now)
	if err != nil {
		t.Fatalf("TrashPath: %v", err)
	}
	want := ".trash/20261130T123456Z-41-01234567-Spirited Away (2001).pl.mka"
	if rel != want {
		t.Fatalf("TrashPath = %q, want %q", rel, want)
	}
	if filepath.IsAbs(rel) || filepath.Dir(rel) != ".trash" {
		t.Fatalf("trash path %q is not one component below .trash", rel)
	}

	// A basename that tries to climb out is reduced to its last component.
	escape, err := TrashPath(41, sha, "../../outside.pl.mka", now)
	if err != nil {
		t.Fatalf("TrashPath(escape): %v", err)
	}
	if filepath.Dir(escape) != ".trash" || strings.Contains(escape, "..") {
		t.Fatalf("escape trash path = %q, want it confined to .trash", escape)
	}

	again, err := TrashPath(41, sha, "Spirited Away (2001).pl.mka", now)
	if err != nil || again != rel {
		t.Fatalf("TrashPath is not deterministic: %q / %v", again, err)
	}
	otherTrack, _ := TrashPath(42, sha, "Spirited Away (2001).pl.mka", now)
	otherSHA, _ := TrashPath(41, strings.Repeat("f", 64), "Spirited Away (2001).pl.mka", now)
	otherSecond, _ := TrashPath(41, sha, "Spirited Away (2001).pl.mka", now.Add(time.Second))
	for _, got := range []string{otherTrack, otherSHA, otherSecond} {
		if got == rel {
			t.Fatalf("TrashPath collision: %q", got)
		}
	}

	if _, err := TrashPath(41, sha, "", now); err == nil {
		t.Fatal("TrashPath(\"\") = nil error, want a refusal")
	}
	if _, err := TrashPath(0, sha, "x.pl.mka", now); err == nil {
		t.Fatal("TrashPath(track 0) = nil error, want a refusal")
	}
	if _, err := TrashPath(41, "not-a-digest", "x.pl.mka", now); err == nil {
		t.Fatal("TrashPath(short digest) = nil error, want a refusal")
	}
}

// TestTrashPathAcceptsAMaximalVaultFilename pins the length rule: VaultPath can
// legally emit a MaxStemBytes stem plus ".<iso2>.mka", and the trash must be
// able to name that exact file. The cap is the filename's, not the stem's.
func TestTrashPathAcceptsAMaximalVaultFilename(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	const sha = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

	longest := strings.Repeat("a", MaxStemBytes) + ".pl.mka"
	if _, err := TrashPath(1, sha, longest, now); err != nil {
		t.Fatalf("TrashPath(maximal vault filename) = %v, want nil", err)
	}
	over := strings.Repeat("a", maxTrashBaseBytes+1)
	if _, err := TrashPath(1, sha, over, now); err == nil {
		t.Fatalf("TrashPath(%d-byte name) = nil error, want the %d-byte cap enforced", len(over), maxTrashBaseBytes)
	}
}
