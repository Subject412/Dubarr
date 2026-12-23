package libraryimport

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr/arrmock"
	"github.com/Subject412/dubarr/backend/internal/source"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// TestIdentifyTranslationCandidates pins the translation candidate list: a
// parsed title matching mirrored translations surfaces every row with the
// language-tagged label, and one row still auto-matches through the P4 path.
func TestIdentifyTranslationCandidates(t *testing.T) {
	t.Run("both mirrored Smurfs series are two translation candidates", func(t *testing.T) {
		h := newIdentifyHarness(t, arrmock.Fixtures{
			Parse: arrmock.ParseResponse{
				SeriesTitle:    "Smerfy",
				SeriesYear:     2011,
				SeasonNumbers:  []int{1},
				EpisodeNumbers: []int{1},
			},
		}, time.Second)
		h.enableKind(t, "sonarr")
		first := h.seedLookupEpisodeRow(t, h.sonarrID, "The Smurfs", 2011, 220, 1, 1)
		second := h.seedLookupEpisodeRow(t, h.sonarrID, "Smurfs Show", 2011, 221, 1, 1)
		h.seedTitleVariant(t, first, "pl", "Smerfy", store.LibraryTitleSonarrTranslation)
		h.seedTitleVariant(t, second, "pl", "Smerfy", store.LibraryTitleSonarrTranslation)
		queueID := h.seedUnmatchedCandidate(t, "Smerfy.S01E01.PL.DUB.mkv")

		rec := h.post("/api/library-import/"+itoa(queueID)+"/identify", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("identify = %d, body %s", rec.Code, rec.Body.String())
		}
		body := decodeIdentify(t, rec)
		if len(body.Candidates) != 2 {
			t.Fatalf("candidates = %+v, want both mirrored Smurfs rows", body.Candidates)
		}
		gotIDs := make(map[int64]bool, len(body.Candidates))
		for _, cand := range body.Candidates {
			gotIDs[cand.LibraryCacheID] = true
			if cand.MatchedBy != "translation (pl)" {
				t.Errorf("candidate %d matched_by = %q, want translation (pl)", cand.LibraryCacheID, cand.MatchedBy)
			}
			if cand.Confidence != 1 {
				t.Errorf("candidate %d confidence = %v, want 1 for exact title+year", cand.LibraryCacheID, cand.Confidence)
			}
		}
		if !gotIDs[first] || !gotIDs[second] {
			t.Errorf("candidate ids = %v, want %d and %d", gotIDs, first, second)
		}
		if terms := h.sonarr.Lookups(); len(terms) != 0 {
			t.Errorf("lookup terms = %v, want none when translation candidates exist", terms)
		}
	})

	t.Run("one mirrored Smurfs series is a candidate and an exact match", func(t *testing.T) {
		h := newIdentifyHarness(t, arrmock.Fixtures{
			Parse: arrmock.ParseResponse{
				SeriesTitle:    "Smerfy",
				SeriesYear:     2011,
				SeasonNumbers:  []int{1},
				EpisodeNumbers: []int{1},
			},
		}, time.Second)
		h.enableKind(t, "sonarr")
		cacheID := h.seedLookupEpisodeRow(t, h.sonarrID, "The Smurfs", 2011, 220, 1, 1)
		h.seedTitleVariant(t, cacheID, "pl", "Smerfy", store.LibraryTitleSonarrTranslation)
		queueID := h.seedUnmatchedCandidate(t, "Smerfy.S01E01.PL.DUB.mkv")

		rec := h.post("/api/library-import/"+itoa(queueID)+"/identify", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("identify = %d, body %s", rec.Code, rec.Body.String())
		}
		body := decodeIdentify(t, rec)
		if len(body.Candidates) != 1 {
			t.Fatalf("candidates = %+v, want one translation candidate", body.Candidates)
		}
		if body.Candidates[0].LibraryCacheID != cacheID || body.Candidates[0].MatchedBy != "translation (pl)" {
			t.Errorf("candidate = %+v, want %d labelled translation (pl)", body.Candidates[0], cacheID)
		}

		if _, err := h.svc.matchCandidate(context.Background(), queueID); err != nil {
			t.Fatalf("matchCandidate: %v", err)
		}
		got := h.queueSummary(t, queueID)
		if !got.Matched || got.MatchedLibraryCacheID != cacheID || got.MatchedBy != MatchByTranslation {
			t.Fatalf("row = matched:%v cache:%d by:%q, want cache %d by translation",
				got.Matched, got.MatchedLibraryCacheID, got.MatchedBy, cacheID)
		}
	})

	t.Run("translation labels without language and primary label", func(t *testing.T) {
		// An original-title match has no language: plain "translation".
		h := newIdentifyHarness(t, arrmock.Fixtures{
			Parse: arrmock.ParseResponse{Title: "Kraina Lodu", Year: 2013},
		}, time.Second)
		cacheID := h.seedCacheRow(t, "movie", "Frozen", 2013, 1)
		h.seedTitleVariant(t, cacheID, "", "Kraina Lodu", store.LibraryTitleOriginal)
		queueID := h.seedCandidateWithTarget(t, "Kraina.Lodu.2013.PL.DUB.mkv")
		body := decodeIdentify(t, h.post("/api/library-import/"+itoa(queueID)+"/identify", ""))
		if len(body.Candidates) != 1 || body.Candidates[0].MatchedBy != "translation" {
			t.Fatalf("candidates = %+v, want one plain translation candidate", body.Candidates)
		}

		// A Sonarr translation with no known language is plain "translation".
		h2 := newIdentifyHarness(t, arrmock.Fixtures{
			Parse: arrmock.ParseResponse{
				SeriesTitle:    "Smerfy",
				SeriesYear:     2011,
				SeasonNumbers:  []int{1},
				EpisodeNumbers: []int{1},
			},
		}, time.Second)
		h2.enableKind(t, "sonarr")
		ep := h2.seedLookupEpisodeRow(t, h2.sonarrID, "The Smurfs", 2011, 220, 1, 1)
		h2.seedTitleVariant(t, ep, "", "Smerfy", store.LibraryTitleSonarrTranslation)
		queue2 := h2.seedUnmatchedCandidate(t, "Smerfy.S01E01.PL.DUB.mkv")
		body2 := decodeIdentify(t, h2.post("/api/library-import/"+itoa(queue2)+"/identify", ""))
		if len(body2.Candidates) != 1 || body2.Candidates[0].MatchedBy != "translation" {
			t.Fatalf("candidates = %+v, want one plain translation candidate", body2.Candidates)
		}

		// A primary-title variant keeps the existing "parse" label.
		h3 := newIdentifyHarness(t, arrmock.Fixtures{
			Parse: arrmock.ParseResponse{Title: "Frozen", Year: 2013},
		}, time.Second)
		primary := h3.seedCacheRow(t, "movie", "Frozen", 2013, 1)
		h3.seedTitleVariant(t, primary, "", "Frozen", store.LibraryTitlePrimary)
		queue3 := h3.seedCandidateWithTarget(t, "Frozen.2013.PL.DUB.mkv")
		body3 := decodeIdentify(t, h3.post("/api/library-import/"+itoa(queue3)+"/identify", ""))
		if len(body3.Candidates) != 1 || body3.Candidates[0].MatchedBy != "parse" {
			t.Fatalf("candidates = %+v, want one parse candidate", body3.Candidates)
		}
	})

	t.Run("translation score comes from the matched title and drops zero scores", func(t *testing.T) {
		match := func(title string, year int, matchedTitle string) store.LibraryTitleMatch {
			return store.LibraryTitleMatch{
				LibraryCandidate: store.LibraryCandidate{ID: 1, Title: title, Year: year},
				MatchedTitle:     matchedTitle,
				MatchedSource:    store.LibraryTitleSonarrTranslation,
				MatchedLanguage:  "pl",
			}
		}
		tests := []struct {
			name        string
			parsedTitle string
			parsedYear  int
			match       store.LibraryTitleMatch
			wantScore   float64
			wantDropped bool
		}{
			{
				name:        "exact title and matching year scores 1",
				parsedTitle: "Smerfy",
				parsedYear:  2011,
				match:       match("The Smurfs", 2011, "Smerfy"),
				wantScore:   1,
			},
			{
				name:        "exact title with mismatched year scores 0.8",
				parsedTitle: "Smerfy",
				parsedYear:  2011,
				match:       match("The Smurfs", 1981, "Smerfy"),
				wantScore:   0.8,
			},
			{
				name:        "exact title with absent year scores 0.8",
				parsedTitle: "Smerfy",
				parsedYear:  2011,
				match:       match("The Smurfs", 0, "Smerfy"),
				wantScore:   0.8,
			},
			{
				name:        "blank matched title falls back to the row title",
				parsedTitle: "Smerfy",
				parsedYear:  2011,
				match:       match("Smerfy", 2011, ""),
				wantScore:   1,
			},
			{
				name:        "zero-score matched title is dropped",
				parsedTitle: "Smerfy",
				parsedYear:  2011,
				match:       match("Dragon Ball", 1986, "Dragon Ball"),
				wantDropped: true,
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				got := translationCandidatesFromMatches(tc.parsedTitle, tc.parsedYear, []store.LibraryTitleMatch{tc.match})
				if tc.wantDropped {
					if len(got) != 0 {
						t.Fatalf("candidates = %+v, want zero-score row dropped", got)
					}
					return
				}
				if len(got) != 1 {
					t.Fatalf("candidates = %+v, want one candidate", got)
				}
				if got[0].Confidence != tc.wantScore {
					t.Errorf("confidence = %v, want %v", got[0].Confidence, tc.wantScore)
				}
			})
		}
	})
}

// TestIdentifyLookupCandidates pins the lookup fallback: it runs only when the
// stronger candidate lists are empty, labels mirrored rows "lookup", and a
// lookup failure is non-fatal.
func TestIdentifyLookupCandidates(t *testing.T) {
	t.Run("lookup names a mirrored movie when earlier lists are empty", func(t *testing.T) {
		h := newIdentifyHarness(t, arrmock.Fixtures{
			Parse:       arrmock.ParseResponse{Title: "Smerfy", Year: 2011},
			MovieLookup: []arrmock.Movie{{ID: 42, Title: "Smerfy", Year: 2011}},
		}, time.Second)
		cacheID := h.seedCacheRow(t, "movie", "The Smurfs", 2011, 42)
		queueID := h.seedCandidateWithTarget(t, "Smerfy.2011.PL.DUB.mkv")

		rec := h.post("/api/library-import/"+itoa(queueID)+"/identify", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("identify = %d, body %s", rec.Code, rec.Body.String())
		}
		body := decodeIdentify(t, rec)
		if len(body.Candidates) != 1 {
			t.Fatalf("candidates = %+v, want the lookup-named mirror row", body.Candidates)
		}
		got := body.Candidates[0]
		if got.LibraryCacheID != cacheID || got.MatchedBy != "lookup" || got.Confidence != 0.9 {
			t.Errorf("candidate = %+v, want id %d labelled lookup at 0.9", got, cacheID)
		}
		if terms := h.srv.Lookups(); !slices.Equal(terms, []string{"Smerfy"}) {
			t.Errorf("lookup terms = %v, want [Smerfy]", terms)
		}
	})

	t.Run("lookup maps positive ids at the parsed episode coordinate", func(t *testing.T) {
		h := newIdentifyHarness(t, arrmock.Fixtures{
			Parse: arrmock.ParseResponse{
				SeriesTitle:    "Gumisie",
				SeasonNumbers:  []int{2},
				EpisodeNumbers: []int{2},
			},
			SeriesLookup: []arrmock.Series{{ID: 400, Title: "Dragon Ball 1986", Year: 1986}},
		}, time.Second)
		h.enableKind(t, "sonarr")
		cacheID := h.seedLookupEpisodeRow(t, h.sonarrID, "Dragon Ball", 1986, 400, 2, 2)
		queueID := h.seedUnmatchedCandidate(t, "Gumisie.S02E02.1080p.PL.DUB.mkv")

		body := decodeIdentify(t, h.post("/api/library-import/"+itoa(queueID)+"/identify", ""))
		if len(body.Candidates) != 1 {
			t.Fatalf("candidates = %+v, want the lookup-named episode row", body.Candidates)
		}
		if got := body.Candidates[0]; got.LibraryCacheID != cacheID || got.MatchedBy != "lookup" {
			t.Errorf("candidate = %+v, want id %d labelled lookup", got, cacheID)
		}
		if terms := h.sonarr.Lookups(); !slices.Equal(terms, []string{"Gumisie"}) {
			t.Errorf("lookup terms = %v, want [Gumisie]", terms)
		}
	})

	t.Run("lookup is not called when parse candidates exist", func(t *testing.T) {
		h := newIdentifyHarness(t, arrmock.Fixtures{
			Parse:       arrmock.ParseResponse{Title: "Shrek", Year: 2001},
			MovieLookup: []arrmock.Movie{{ID: 42, Title: "Shrek", Year: 2001}},
		}, time.Second)
		h.seedCacheRow(t, "movie", "Shrek", 2001, 42)
		queueID := h.seedCandidateWithTarget(t, "Shrek.2001.PL.DUB.mkv")

		body := decodeIdentify(t, h.post("/api/library-import/"+itoa(queueID)+"/identify", ""))
		if len(body.Candidates) != 1 || body.Candidates[0].MatchedBy != "parse" {
			t.Fatalf("candidates = %+v, want the parse candidate", body.Candidates)
		}
		if terms := h.srv.Lookups(); len(terms) != 0 {
			t.Errorf("lookup terms = %v, want none when parse candidates exist", terms)
		}
	})

	t.Run("lookup is skipped when an episode has no single coordinate", func(t *testing.T) {
		tests := []struct {
			name     string
			parse    arrmock.ParseResponse
			filename string
		}{
			{
				name: "multi-episode parse",
				parse: arrmock.ParseResponse{
					SeriesTitle:    "Gumisie",
					SeriesYear:     1986,
					SeasonNumbers:  []int{2},
					EpisodeNumbers: []int{2, 3},
				},
				filename: "Gumisie.S02E02E03.1080p.PL.DUB.mkv",
			},
			{
				name: "season-only parse",
				parse: arrmock.ParseResponse{
					SeriesTitle:   "Gumisie",
					SeriesYear:    1986,
					SeasonNumbers: []int{2},
				},
				filename: "Gumisie.S02.1080p.PL.DUB.mkv",
			},
			{
				name: "coordinate-less parse",
				parse: arrmock.ParseResponse{
					SeriesTitle: "Gumisie",
					SeriesYear:  1986,
				},
				filename: "Gumisie.PL.DUB.mkv",
			},
		}
		for _, tc := range tests {
			t.Run(tc.name, func(t *testing.T) {
				h := newIdentifyHarness(t, arrmock.Fixtures{
					Parse:        tc.parse,
					SeriesLookup: []arrmock.Series{{ID: 400, Title: "Gumisie", Year: 1986}},
				}, time.Second)
				h.enableKind(t, "sonarr")
				h.seedLookupEpisodeRow(t, h.sonarrID, "Dragon Ball", 1986, 400, 2, 2)
				queueID := h.seedUnmatchedCandidate(t, tc.filename)

				rec := h.post("/api/library-import/"+itoa(queueID)+"/identify", "")
				if rec.Code != http.StatusOK {
					t.Fatalf("identify = %d, body %s", rec.Code, rec.Body.String())
				}
				body := decodeIdentify(t, rec)
				for _, cand := range body.Candidates {
					if cand.MatchedBy == "lookup" {
						t.Errorf("candidate = %+v, want no lookup candidate without a single coordinate", cand)
					}
				}
				if terms := h.sonarr.Lookups(); len(terms) != 0 {
					t.Errorf("lookup terms = %v, want none without a single coordinate", terms)
				}
			})
		}
	})

	t.Run("lookup surfaces every mirrored row as a lookup candidate", func(t *testing.T) {
		h := newIdentifyHarness(t, arrmock.Fixtures{
			Parse: arrmock.ParseResponse{
				SeriesTitle:    "Gumisie",
				SeriesYear:     1986,
				SeasonNumbers:  []int{2},
				EpisodeNumbers: []int{2},
			},
			SeriesLookup: []arrmock.Series{
				{ID: 400, Title: "Gumisie", Year: 1986},
				{ID: 401, Title: "Gumisie", Year: 1986},
			},
		}, time.Second)
		h.enableKind(t, "sonarr")
		first := h.seedLookupEpisodeRow(t, h.sonarrID, "Dragon Ball", 1986, 400, 2, 2)
		second := h.seedLookupEpisodeRow(t, h.sonarrID, "Dragon Ball Z", 1986, 401, 2, 2)
		queueID := h.seedUnmatchedCandidate(t, "Gumisie.S02E02.1080p.PL.DUB.mkv")

		rec := h.post("/api/library-import/"+itoa(queueID)+"/identify", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("identify = %d, body %s", rec.Code, rec.Body.String())
		}
		body := decodeIdentify(t, rec)
		if len(body.Candidates) != 2 {
			t.Fatalf("candidates = %+v, want both mirrored rows", body.Candidates)
		}
		// Equal confidence sorts by title then id: Dragon Ball before Dragon Ball Z.
		gotIDs := []int64{body.Candidates[0].LibraryCacheID, body.Candidates[1].LibraryCacheID}
		if !slices.Equal(gotIDs, []int64{first, second}) {
			t.Errorf("candidate ids = %v, want [%d %d]", gotIDs, first, second)
		}
		for _, cand := range body.Candidates {
			if cand.MatchedBy != "lookup" || cand.Confidence != 0.9 {
				t.Errorf("candidate = %+v, want lookup at 0.9", cand)
			}
		}
		if terms := h.sonarr.Lookups(); !slices.Equal(terms, []string{"Gumisie"}) {
			t.Errorf("lookup terms = %v, want one [Gumisie] lookup", terms)
		}
	})

	t.Run("lookup failure is non-fatal", func(t *testing.T) {
		h := newIdentifyHarness(t, arrmock.Fixtures{
			Parse:       arrmock.ParseResponse{Title: "Smerfy", Year: 2011},
			MovieLookup: []arrmock.Movie{{ID: 42, Title: "Smerfy", Year: 2011}},
		}, time.Second)
		h.srv.FailLookup(http.StatusInternalServerError)
		h.seedCacheRow(t, "movie", "The Smurfs", 2011, 42)
		queueID := h.seedCandidateWithTarget(t, "The.Smurfs.2011.PL.DUB.mkv")

		rec := h.post("/api/library-import/"+itoa(queueID)+"/identify", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("identify = %d, body %s (a lookup failure must not be a 502)", rec.Code, rec.Body.String())
		}
		body := decodeIdentify(t, rec)
		if len(body.Candidates) != 1 || body.Candidates[0].MatchedBy != "mirror" {
			t.Fatalf("candidates = %+v, want the mirror row after the lookup failed", body.Candidates)
		}
		if terms := h.srv.Lookups(); !slices.Equal(terms, []string{"Smerfy"}) {
			t.Errorf("lookup terms = %v, want one attempted lookup", terms)
		}
	})
}

// TestIdentifyParsePreviewLanguagesAndEpisodes pins the additive preview
// fields: Sonarr's languages and resolved episodes ride along in the parse
// response.
func TestIdentifyParsePreviewLanguagesAndEpisodes(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{
			SeriesTitle: "Smerfy",
			SeriesYear:  2011,
			Languages: []arrmock.Language{
				{ID: 1, Name: "Polish"},
				{ID: 2, Name: "English"},
			},
			Episodes: []arrmock.ParsedEpisode{
				{ID: 10, SeriesID: 5, SeasonNumber: 1, EpisodeNumber: 2, Title: "Pilot"},
			},
		},
	}, time.Second)
	h.enableKind(t, "sonarr")
	queueID := h.seedUnmatchedCandidate(t, "Smerfy.S01E02.PL.DUB.mkv")

	rec := h.post("/api/library-import/"+itoa(queueID)+"/identify", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("identify = %d, body %s", rec.Code, rec.Body.String())
	}
	body := decodeIdentify(t, rec)
	if !slices.Equal(body.Parse.Languages, []string{"pl", "en"}) {
		t.Errorf("parse.languages = %v, want [pl en]", body.Parse.Languages)
	}
	if len(body.Parse.Episodes) != 1 {
		t.Fatalf("parse.episodes = %+v, want one resolved episode", body.Parse.Episodes)
	}
	ep := body.Parse.Episodes[0]
	if ep.ID != 10 || ep.SeriesID != 5 || ep.SeasonNumber != 1 || ep.EpisodeNumber != 2 || ep.Title != "Pilot" {
		t.Errorf("parse.episodes[0] = %+v, want the Sonarr episode preview", ep)
	}
}

// TestIdentifyPathFallbackSendsSourceFilePath pins the shared path fallback on
// the identify route: a Sonarr title parse with no coordinates sends the row's
// source_file_path to ParsePath.
func TestIdentifyPathFallbackSendsSourceFilePath(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{SeriesTitle: "Smerfy", SeriesYear: 2011},
	}, time.Second)
	h.enableKind(t, "sonarr")
	queueID := h.seedUnmatchedCandidate(t, "Smerfy.PL.DUB.mkv")
	var sourcePath string
	if err := h.db.QueryRowContext(context.Background(),
		`SELECT source_file_path FROM import_queue WHERE id = ?`, queueID).Scan(&sourcePath); err != nil {
		t.Fatalf("read source path: %v", err)
	}

	rec := h.post("/api/library-import/"+itoa(queueID)+"/identify", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("identify = %d, body %s", rec.Code, rec.Body.String())
	}
	if got := h.sonarr.ParsePathRequests(); !slices.Equal(got, []string{sourcePath}) {
		t.Errorf("ParsePathRequests = %v, want [%s]", got, sourcePath)
	}
}

// TestAutoMatchPathFallbackSendsSourceFilePath pins the same shared helper on
// the auto-match route.
func TestAutoMatchPathFallbackSendsSourceFilePath(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{SeriesTitle: "Smerfy", SeriesYear: 2011},
	}, time.Second)
	h.enableKind(t, "sonarr")
	queueID := h.seedUnmatchedCandidate(t, "Smerfy.PL.DUB.mkv")
	var sourcePath string
	if err := h.db.QueryRowContext(context.Background(),
		`SELECT source_file_path FROM import_queue WHERE id = ?`, queueID).Scan(&sourcePath); err != nil {
		t.Fatalf("read source path: %v", err)
	}

	if _, err := h.svc.matchCandidate(context.Background(), queueID); err != nil {
		t.Fatalf("matchCandidate: %v", err)
	}
	if got := h.sonarr.ParsePathRequests(); !slices.Equal(got, []string{sourcePath}) {
		t.Errorf("ParsePathRequests = %v, want [%s]", got, sourcePath)
	}
	got := h.queueSummary(t, queueID)
	if got.IdentityOutcome != string(source.IdentityUnusable) {
		t.Errorf("identity outcome = %q, want unusable for a coordinate-less path parse", got.IdentityOutcome)
	}
}

// TestAutoMatchStoresParsedLanguagesInIdentity pins the persisted identity
// round trip: parsed languages are kept in parsed_raw_json.identity.
func TestAutoMatchStoresParsedLanguagesInIdentity(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{
			SeriesTitle:    "Smerfy",
			SeriesYear:     2011,
			SeasonNumbers:  []int{1},
			EpisodeNumbers: []int{1},
			Languages:      []arrmock.Language{{ID: 1, Name: "Polish"}},
		},
	}, time.Second)
	h.enableKind(t, "sonarr")
	h.seedEpisodeCacheRow(t, "Smerfy", 2011, 1, 1)
	queueID := h.seedUnmatchedCandidate(t, "Smerfy.S01E01.PL.DUB.mkv")

	if _, err := h.svc.matchCandidate(context.Background(), queueID); err != nil {
		t.Fatalf("matchCandidate: %v", err)
	}
	var raw string
	if err := h.db.QueryRowContext(context.Background(),
		`SELECT parsed_raw_json FROM import_queue WHERE id = ?`, queueID).Scan(&raw); err != nil {
		t.Fatalf("read parsed_raw_json: %v", err)
	}
	var doc struct {
		Identity store.ImportIdentity `json:"identity"`
	}
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		t.Fatalf("decode parsed_raw_json %q: %v", raw, err)
	}
	if !slices.Equal(doc.Identity.Languages, []string{"pl"}) {
		t.Errorf("identity.languages = %v, want [pl]", doc.Identity.Languages)
	}
}
