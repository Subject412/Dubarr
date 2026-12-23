package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
)

func TestNormaliseTitle(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"polish s-acute", "Śmierć", "smierc"},
		{"polish l-stroke and o-acute", "Łódź", "lodz"},
		{"decomposed combining acute", "S\u0301mierc", "smierc"},
		{"case and whitespace collapse", "  Hello\t  WORLD \n", "hello world"},
		{"already folded", "smierc", "smierc"},
		{"punctuation preserved", "Kraina Lodu: The Series", "kraina lodu: the series"},
		{"german sharp s", "Straße", "strasse"},
		{"ligatures", "Æther Œuvre", "aether oeuvre"},
		{"extended A", "Český Krumlov", "cesky krumlov"},
		{"czech extended letters", "Žluťoučký kůň", "zlutoucky kun"},
		{"romanian comma below", "Știință și țară", "stiinta si tara"},
		{"outside fold table stays lowercased", "ΣΟΦΙΑ 千と千尋", "σοφια 千と千尋"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormaliseTitle(tc.in); got != tc.want {
				t.Errorf("NormaliseTitle(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
	if NormaliseTitle("Kraina Lodu: The Series") == NormaliseTitle("Kraina Lodu") {
		t.Error("punctuation was stripped: the two titles must stay distinct")
	}
}

func openTitleStore(t *testing.T) (*Store, context.Context) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, context.Background()
}

func titleFixtureInstance(t *testing.T, s *Store, ctx context.Context, name, kind string) int64 {
	t.Helper()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, ?, 'http://arr.invalid', x'00', '0000', 1)`, name, kind)
	if err != nil {
		t.Fatalf("insert arr instance %s: %v", name, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("instance id: %v", err)
	}
	return id
}

func seedTitleCacheRow(t *testing.T, s *Store, ctx context.Context, instanceID int64,
	mediaType string, externalID int64, title, original string, year int, season, episode *int) int64 {
	t.Helper()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, original_title,
		  original_language_iso2, year, season_number, episode_number,
		  target_file_path, audio_languages_json, eligibility_status)
		 VALUES (?, ?, ?, ?, ?, 'en', ?, ?, ?, ?, '["en"]', 'eligible')`,
		instanceID, mediaType, externalID, title, nullStr(original), year,
		nullIntPtr(season), nullIntPtr(episode),
		fmt.Sprintf("/media/%s-%d.mkv", mediaType, externalID))
	if err != nil {
		t.Fatalf("insert title fixture row %q: %v", title, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("title fixture row id: %v", err)
	}
	return id
}

func seedTitleVariant(t *testing.T, s *Store, ctx context.Context,
	cacheID int64, language, title, source string) {
	t.Helper()
	if _, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_library_titles
		 (library_cache_id, language, title, normalised_title, source)
		 VALUES (?, ?, ?, ?, ?)`,
		cacheID, language, title, NormaliseTitle(title), source); err != nil {
		t.Fatalf("insert title variant %q: %v", title, err)
	}
}

type storedTitleRow struct {
	ID                          int64
	CacheID                     int64
	Language, Title, Normalised string
	Source                      string
}

func storedTitleRows(t *testing.T, s *Store, ctx context.Context, cacheID int64) []storedTitleRow {
	t.Helper()
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, library_cache_id, language, title, normalised_title, source
		 FROM arr_library_titles WHERE library_cache_id = ? ORDER BY id`, cacheID)
	if err != nil {
		t.Fatalf("read title rows: %v", err)
	}
	defer rows.Close()
	out := []storedTitleRow{}
	for rows.Next() {
		var row storedTitleRow
		if err := rows.Scan(&row.ID, &row.CacheID, &row.Language, &row.Title,
			&row.Normalised, &row.Source); err != nil {
			t.Fatalf("scan title row: %v", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate title rows: %v", err)
	}
	return out
}

func titleCountForCache(t *testing.T, s *Store, ctx context.Context, cacheID int64) int {
	t.Helper()
	var count int
	if err := s.DB.QueryRowContext(ctx,
		`SELECT count(*) FROM arr_library_titles WHERE library_cache_id = ?`, cacheID).Scan(&count); err != nil {
		t.Fatalf("count title rows: %v", err)
	}
	return count
}

func upsertTitleItem(t *testing.T, s *Store, ctx context.Context, instanceID int64, item LibraryCacheItem) int64 {
	t.Helper()
	if err := s.UpdateLibraryCacheItem(ctx, instanceID, item); err != nil {
		t.Fatalf("UpdateLibraryCacheItem %s %d: %v", item.MediaType, item.ExternalItemID, err)
	}
	var id int64
	if err := s.DB.QueryRowContext(ctx,
		`SELECT id FROM arr_library_cache
		 WHERE arr_instance_id = ? AND media_type = ? AND external_item_id = ?`,
		instanceID, item.MediaType, item.ExternalItemID).Scan(&id); err != nil {
		t.Fatalf("read upserted cache row id: %v", err)
	}
	return id
}

func TestExactTitleMatchesMovies(t *testing.T) {
	s, ctx := openTitleStore(t)
	instance := titleFixtureInstance(t, s, ctx, "main", "radarr")

	primary := seedTitleCacheRow(t, s, ctx, instance, "movie", 1,
		"Kraina Lodu", "Frozen", 2013, nil, nil)
	otherYear := seedTitleCacheRow(t, s, ctx, instance, "movie", 2,
		"Kraina Lodu", "", 2020, nil, nil)
	alternate := seedTitleCacheRow(t, s, ctx, instance, "movie", 3,
		"Smurfs", "", 2011, nil, nil)
	seedTitleVariant(t, s, ctx, alternate, "", "Smerfy", LibraryTitleRadarrAlternate)
	diacritic := seedTitleCacheRow(t, s, ctx, instance, "movie", 4,
		"Śmierć", "", 1995, nil, nil)
	legacy := seedTitleCacheRow(t, s, ctx, instance, "movie", 5,
		"Legacy Movie", "Legacy Original", 2000, nil, nil)

	check := func(name, mediaType, title string, year, season, episode int,
		wantIDs []int64, wantSource []string, wantTitle []string, wantLanguage []string) {
		t.Helper()
		got, err := s.ExactTitleMatches(ctx, 0, mediaType, title, year, season, episode)
		if err != nil {
			t.Fatalf("%s: ExactTitleMatches: %v", name, err)
		}
		if len(got) != len(wantIDs) {
			t.Fatalf("%s: matches = %+v, want %d", name, got, len(wantIDs))
		}
		for i := range wantIDs {
			if got[i].ID != wantIDs[i] {
				t.Errorf("%s: match[%d].ID = %d, want %d", name, i, got[i].ID, wantIDs[i])
			}
			if got[i].MatchedSource != wantSource[i] {
				t.Errorf("%s: match[%d].MatchedSource = %q, want %q", name, i, got[i].MatchedSource, wantSource[i])
			}
			if got[i].MatchedTitle != wantTitle[i] {
				t.Errorf("%s: match[%d].MatchedTitle = %q, want %q", name, i, got[i].MatchedTitle, wantTitle[i])
			}
			if got[i].MatchedLanguage != wantLanguage[i] {
				t.Errorf("%s: match[%d].MatchedLanguage = %q, want %q", name, i, got[i].MatchedLanguage, wantLanguage[i])
			}
		}
	}

	check("primary", "movie", "Kraina Lodu", 2013, 0, 0,
		[]int64{primary}, []string{LibraryTitlePrimary}, []string{"Kraina Lodu"}, []string{""})
	check("primary folded case", "movie", "KRAINA LODU", 2013, 0, 0,
		[]int64{primary}, []string{LibraryTitlePrimary}, []string{"Kraina Lodu"}, []string{""})
	check("original", "movie", "frozen", 2013, 0, 0,
		[]int64{primary}, []string{LibraryTitleOriginal}, []string{"Frozen"}, []string{""})
	check("same title other year", "movie", "Kraina Lodu", 2020, 0, 0,
		[]int64{otherYear}, []string{LibraryTitlePrimary}, []string{"Kraina Lodu"}, []string{""})
	check("alternate", "movie", "smerfy", 2011, 0, 0,
		[]int64{alternate}, []string{LibraryTitleRadarrAlternate}, []string{"Smerfy"}, []string{""})
	check("diacritic fold", "movie", "Smierc", 1995, 0, 0,
		[]int64{diacritic}, []string{LibraryTitlePrimary}, []string{"Śmierć"}, []string{""})
	check("legacy primary", "movie", "Legacy Movie", 2000, 0, 0,
		[]int64{legacy}, []string{LibraryTitlePrimary}, []string{"Legacy Movie"}, []string{""})
	check("legacy original", "movie", "legacy original", 2000, 0, 0,
		[]int64{legacy}, []string{LibraryTitleOriginal}, []string{"Legacy Original"}, []string{""})
	check("movie needs year", "movie", "Smerfy", 0, 0, 0, nil, nil, nil, nil)
	check("movie year mismatch", "movie", "Smerfy", 2012, 0, 0, nil, nil, nil, nil)
	check("blank title", "movie", "   ", 2013, 0, 0, nil, nil, nil, nil)
	check("unknown media type", "series", "Kraina Lodu", 2013, 0, 0, nil, nil, nil, nil)

	// ExactLibraryMatches is the primary-only wrapper.
	got, err := s.ExactLibraryMatches(ctx, 0, "movie", "Smerfy", 2011, 0, 0)
	if err != nil {
		t.Fatalf("ExactLibraryMatches translation: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("primary wrapper matches translation-only row: %+v", got)
	}
	got, err = s.ExactLibraryMatches(ctx, 0, "movie", "Kraina Lodu", 2013, 0, 0)
	if err != nil {
		t.Fatalf("ExactLibraryMatches primary: %v", err)
	}
	if len(got) != 1 || got[0].ID != primary {
		t.Errorf("primary wrapper = %+v, want row %d", got, primary)
	}
}

func TestExactTitleMatchesEpisodes(t *testing.T) {
	s, ctx := openTitleStore(t)
	instance := titleFixtureInstance(t, s, ctx, "main", "sonarr")

	s1e1 := seedTitleCacheRow(t, s, ctx, instance, "episode", 1,
		"The Smurfs", "Les Schtroumpfs", 1981, intPtr(1), intPtr(1))
	seedTitleVariant(t, s, ctx, s1e1, "pl", "Smerfy", LibraryTitleSonarrTranslation)
	s1e2 := seedTitleCacheRow(t, s, ctx, instance, "episode", 2,
		"The Smurfs", "Les Schtroumpfs", 1981, intPtr(1), intPtr(2))
	seedTitleVariant(t, s, ctx, s1e2, "pl", "Smerfy", LibraryTitleSonarrTranslation)
	special := seedTitleCacheRow(t, s, ctx, instance, "episode", 3,
		"Special Show", "", 1981, intPtr(0), intPtr(7))

	checkOne := func(name, title string, year, season, episode int,
		wantID int64, wantSource, wantTitle, wantLanguage string) {
		t.Helper()
		got, err := s.ExactTitleMatches(ctx, 0, "episode", title, year, season, episode)
		if err != nil {
			t.Fatalf("%s: ExactTitleMatches: %v", name, err)
		}
		if len(got) != 1 {
			t.Fatalf("%s: matches = %+v, want 1", name, got)
		}
		if got[0].ID != wantID || got[0].MatchedSource != wantSource ||
			got[0].MatchedTitle != wantTitle || got[0].MatchedLanguage != wantLanguage {
			t.Errorf("%s: match = %+v, want id %d source %q title %q language %q",
				name, got[0], wantID, wantSource, wantTitle, wantLanguage)
		}
	}
	checkEmpty := func(name, title string, year, season, episode int) {
		t.Helper()
		got, err := s.ExactTitleMatches(ctx, 0, "episode", title, year, season, episode)
		if err != nil {
			t.Fatalf("%s: ExactTitleMatches: %v", name, err)
		}
		if len(got) != 0 {
			t.Errorf("%s: matches = %+v, want none", name, got)
		}
	}

	checkOne("translation", "Smerfy", 0, 1, 1,
		s1e1, LibraryTitleSonarrTranslation, "Smerfy", "pl")
	checkOne("single translation ignores mismatched parsed year", "Smerfy", 2011, 1, 1,
		s1e1, LibraryTitleSonarrTranslation, "Smerfy", "pl")
	checkOne("second episode", "Smerfy", 0, 1, 2,
		s1e2, LibraryTitleSonarrTranslation, "Smerfy", "pl")
	checkOne("primary with no parsed year", "The Smurfs", 0, 1, 1,
		s1e1, LibraryTitlePrimary, "The Smurfs", "")
	checkOne("primary with matching year", "The Smurfs", 1981, 1, 1,
		s1e1, LibraryTitlePrimary, "The Smurfs", "")
	checkOne("original with matching year", "Les Schtroumpfs", 1981, 1, 1,
		s1e1, LibraryTitleOriginal, "Les Schtroumpfs", "")
	checkOne("special season zero", "Special Show", 0, 0, 7,
		special, LibraryTitlePrimary, "Special Show", "")

	checkEmpty("primary with mismatched year", "The Smurfs", 2011, 1, 1)
	checkEmpty("coordinate-less parse", "Smerfy", 0, 0, 0)
	checkEmpty("wrong coordinate", "Special Show", 0, 1, 7)
	checkEmpty("coordinate-less primary", "The Smurfs", 0, 0, 0)
}

func TestExactTitleMatchesEpisodeTranslationYearRules(t *testing.T) {
	s, ctx := openTitleStore(t)
	instance := titleFixtureInstance(t, s, ctx, "main", "sonarr")

	older := seedTitleCacheRow(t, s, ctx, instance, "episode", 1,
		"Show 1981", "", 1981, intPtr(1), intPtr(1))
	seedTitleVariant(t, s, ctx, older, "pl", "Smerfy", LibraryTitleSonarrTranslation)
	newer := seedTitleCacheRow(t, s, ctx, instance, "episode", 2,
		"Show 2021", "", 2021, intPtr(1), intPtr(1))
	seedTitleVariant(t, s, ctx, newer, "pl", "Smerfy", LibraryTitleSonarrTranslation)

	ids := func(year int) []int64 {
		t.Helper()
		got, err := s.ExactTitleMatches(ctx, 0, "episode", "Smerfy", year, 1, 1)
		if err != nil {
			t.Fatalf("ExactTitleMatches year %d: %v", year, err)
		}
		out := make([]int64, len(got))
		for i := range got {
			out[i] = got[i].ID
		}
		return out
	}

	if got := ids(2021); len(got) != 1 || got[0] != newer {
		t.Errorf("year matching one candidate = %v, want [%d]", got, newer)
	}
	if got := ids(1981); len(got) != 1 || got[0] != older {
		t.Errorf("year matching older candidate = %v, want [%d]", got, older)
	}
	for _, year := range []int{1999, 0} {
		got := ids(year)
		if len(got) != 2 || got[0] != older || got[1] != newer {
			t.Errorf("year %d matching none = %v, want both in id order", year, got)
		}
	}
}

func TestExactTitleMatchesVariantPrecedence(t *testing.T) {
	s, ctx := openTitleStore(t)
	instance := titleFixtureInstance(t, s, ctx, "main", "radarr")
	id := seedTitleCacheRow(t, s, ctx, instance, "movie", 1,
		"Alpha", "Beta", 2001, nil, nil)
	seedTitleVariant(t, s, ctx, id, "fr", "Alpha", LibraryTitleSonarrTranslation)
	seedTitleVariant(t, s, ctx, id, "de", "Beta", LibraryTitleSonarrTranslation)
	seedTitleVariant(t, s, ctx, id, "de", "Echo", LibraryTitleSonarrTranslation)
	seedTitleVariant(t, s, ctx, id, "pl", "Echo", LibraryTitleSonarrTranslation)
	seedTitleVariant(t, s, ctx, id, "pl", "Zeta", LibraryTitleSonarrTranslation)
	seedTitleVariant(t, s, ctx, id, "", "Echo", LibraryTitleRadarrAlternate)
	seedTitleVariant(t, s, ctx, id, "", "Omega", LibraryTitleRadarrAlternate)

	for _, tc := range []struct {
		title, wantSource, wantTitle, wantLanguage string
	}{
		{"Alpha", LibraryTitlePrimary, "Alpha", ""},
		{"Beta", LibraryTitleOriginal, "Beta", ""},
		{"Echo", LibraryTitleSonarrTranslation, "Echo", "de"},
		{"Zeta", LibraryTitleSonarrTranslation, "Zeta", "pl"},
		{"Omega", LibraryTitleRadarrAlternate, "Omega", ""},
	} {
		got, err := s.ExactTitleMatches(ctx, 0, "movie", tc.title, 2001, 0, 0)
		if err != nil {
			t.Fatalf("ExactTitleMatches %q: %v", tc.title, err)
		}
		if len(got) != 1 {
			t.Fatalf("ExactTitleMatches %q = %+v, want one deduped row", tc.title, got)
		}
		if got[0].ID != id || got[0].MatchedSource != tc.wantSource ||
			got[0].MatchedTitle != tc.wantTitle || got[0].MatchedLanguage != tc.wantLanguage {
			t.Errorf("%q chosen = %+v, want id %d source %q title %q language %q",
				tc.title, got[0], id, tc.wantSource, tc.wantTitle, tc.wantLanguage)
		}
	}
}

func TestExactTitleMatchesFiltersAndUncapped(t *testing.T) {
	s, ctx := openTitleStore(t)
	first := titleFixtureInstance(t, s, ctx, "one", "radarr")
	second := titleFixtureInstance(t, s, ctx, "two", "radarr")

	firstRow := seedTitleCacheRow(t, s, ctx, first, "movie", 1,
		"Shared", "", 2001, nil, nil)
	secondRow := seedTitleCacheRow(t, s, ctx, second, "movie", 1,
		"Shared", "", 2001, nil, nil)

	got, err := s.ExactTitleMatches(ctx, first, "movie", "Shared", 2001, 0, 0)
	if err != nil {
		t.Fatalf("ExactTitleMatches narrowed: %v", err)
	}
	if len(got) != 1 || got[0].ID != firstRow {
		t.Fatalf("narrowed hits = %+v, want only %d", got, firstRow)
	}
	both, err := s.ExactTitleMatches(ctx, 0, "movie", "Shared", 2001, 0, 0)
	if err != nil {
		t.Fatalf("ExactTitleMatches unfiltered: %v", err)
	}
	if len(both) != 2 || both[0].ID != firstRow || both[1].ID != secondRow {
		t.Fatalf("unfiltered hits = %+v, want [%d %d] in id order", both, firstRow, secondRow)
	}
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE arr_instances SET enabled = 0 WHERE id = ?`, second); err != nil {
		t.Fatalf("disable second instance: %v", err)
	}
	enabled, err := s.ExactTitleMatches(ctx, 0, "movie", "Shared", 2001, 0, 0)
	if err != nil {
		t.Fatalf("ExactTitleMatches after disable: %v", err)
	}
	if len(enabled) != 1 || enabled[0].ID != firstRow {
		t.Fatalf("after disable hits = %+v, want only %d", enabled, firstRow)
	}

	// No cap: more matching translation rows than IdentifyPoolLimit are all
	// returned.
	items := make([]LibraryCacheItem, 0, IdentifyPoolLimit+5)
	for i := 0; i < IdentifyPoolLimit+5; i++ {
		item := movieItem(int64(100+i), fmt.Sprintf("Filler %03d", i))
		item.Year = 2001
		item.Titles = []LibraryTitle{{
			Language: "", Title: "Uncapped", Source: LibraryTitleRadarrAlternate,
		}}
		items = append(items, item)
	}
	if stats, err := s.SyncLibraryCache(ctx, first, items); err != nil || stats.Inserted != len(items) {
		t.Fatalf("seed uncapped rows stats = %+v, err = %v", stats, err)
	}
	uncapped, err := s.ExactTitleMatches(ctx, first, "movie", "Uncapped", 2001, 0, 0)
	if err != nil {
		t.Fatalf("ExactTitleMatches uncapped: %v", err)
	}
	if len(uncapped) != len(items) {
		t.Errorf("uncapped hits = %d, want %d", len(uncapped), len(items))
	}
	primaryOnly, err := s.ExactLibraryMatches(ctx, first, "movie", "Uncapped", 2001, 0, 0)
	if err != nil {
		t.Fatalf("ExactLibraryMatches uncapped translations: %v", err)
	}
	if len(primaryOnly) != 0 {
		t.Errorf("primary wrapper hits = %d, want 0 for translation-only rows", len(primaryOnly))
	}
}

func TestIdentifyTitleMatchesSourcesAndFilters(t *testing.T) {
	s, ctx := openTitleStore(t)
	main := titleFixtureInstance(t, s, ctx, "main", "radarr")
	other := titleFixtureInstance(t, s, ctx, "other", "radarr")

	rowPrimary := movieItem(1, "Target")
	rowPrimary.Year = 2001
	primaryID := upsertTitleItem(t, s, ctx, main, rowPrimary)

	rowOriginal := movieItem(2, "Original Primary")
	rowOriginal.Year = 2002
	rowOriginal.OriginalTitle = "Target"
	originalID := upsertTitleItem(t, s, ctx, main, rowOriginal)

	rowTranslation := movieItem(3, "Translation Primary")
	rowTranslation.Year = 2003
	rowTranslation.Titles = []LibraryTitle{{
		Language: "PL ", Title: " Target ", Source: LibraryTitleSonarrTranslation,
	}}
	translationID := upsertTitleItem(t, s, ctx, main, rowTranslation)

	rowAlternate := movieItem(4, "Alternate Primary")
	rowAlternate.Year = 2004
	rowAlternate.Titles = []LibraryTitle{{
		Language: "", Title: "Target", Source: LibraryTitleRadarrAlternate,
	}}
	alternateID := upsertTitleItem(t, s, ctx, main, rowAlternate)

	rowDup := movieItem(5, "Same")
	rowDup.Year = 2005
	rowDup.Titles = []LibraryTitle{{
		Language: "pl", Title: "same", Source: LibraryTitleSonarrTranslation,
	}}
	dupID := upsertTitleItem(t, s, ctx, main, rowDup)

	rowDiacritic := movieItem(6, "Śmierć")
	rowDiacritic.Year = 2006
	diacriticID := upsertTitleItem(t, s, ctx, main, rowDiacritic)

	otherRow := movieItem(1, "Target")
	otherRow.Year = 2010
	otherID := upsertTitleItem(t, s, ctx, other, otherRow)

	got, err := s.IdentifyTitleMatches(ctx, main, "movie", "Target", 0, 0)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches: %v", err)
	}
	wantIDs := []int64{primaryID, originalID, translationID, alternateID}
	wantSources := []string{
		LibraryTitlePrimary, LibraryTitleOriginal,
		LibraryTitleSonarrTranslation, LibraryTitleRadarrAlternate,
	}
	wantLanguages := []string{"", "", "pl", ""}
	if len(got) != len(wantIDs) {
		t.Fatalf("matches = %+v, want %d", got, len(wantIDs))
	}
	for i := range wantIDs {
		if got[i].ID != wantIDs[i] || got[i].MatchedSource != wantSources[i] ||
			got[i].MatchedTitle != "Target" || got[i].MatchedLanguage != wantLanguages[i] {
			t.Errorf("match[%d] = %+v, want id %d source %q language %q title Target",
				i, got[i], wantIDs[i], wantSources[i], wantLanguages[i])
		}
	}

	dup, err := s.IdentifyTitleMatches(ctx, main, "movie", "same", 0, 0)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches same: %v", err)
	}
	if len(dup) != 1 || dup[0].ID != dupID || dup[0].MatchedSource != LibraryTitlePrimary {
		t.Errorf("deduped match = %+v, want row %d primary", dup, dupID)
	}

	diacritic, err := s.IdentifyTitleMatches(ctx, main, "movie", "smierc", 0, 0)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches diacritic: %v", err)
	}
	if len(diacritic) != 1 || diacritic[0].ID != diacriticID ||
		diacritic[0].MatchedTitle != "Śmierć" {
		t.Errorf("diacritic match = %+v, want row %d matched title Śmierć", diacritic, diacriticID)
	}

	if episodeOnly, err := s.IdentifyTitleMatches(ctx, main, "episode", "Target", 0, 0); err != nil || len(episodeOnly) != 0 {
		t.Errorf("media filter = %+v, err %v, want none", episodeOnly, err)
	}
	if otherOnly, err := s.IdentifyTitleMatches(ctx, other, "movie", "Target", 0, 0); err != nil ||
		len(otherOnly) != 1 || otherOnly[0].ID != otherID {
		t.Errorf("instance filter = %+v, err %v, want only %d", otherOnly, err, otherID)
	}
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE arr_instances SET enabled = 0 WHERE id = ?`, other); err != nil {
		t.Fatalf("disable other instance: %v", err)
	}
	all, err := s.IdentifyTitleMatches(ctx, 0, "movie", "Target", 0, 0)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches unfiltered: %v", err)
	}
	if len(all) != 4 {
		t.Errorf("unfiltered matches = %+v, want 4 (disabled instance excluded)", all)
	}
	if blank, err := s.IdentifyTitleMatches(ctx, main, "movie", "   ", 0, 0); err != nil || len(blank) != 0 {
		t.Errorf("blank title = %+v, err %v, want none", blank, err)
	}
}

func TestIdentifyTitleMatchesEpisodesAndCoordinate(t *testing.T) {
	s, ctx := openTitleStore(t)
	instance := titleFixtureInstance(t, s, ctx, "main", "sonarr")

	e1 := episodeItem(10, 3, 1, 1)
	e1.Title = "Series"
	e1.Titles = []LibraryTitle{{
		Language: "pl", Title: "Smerfy", Source: LibraryTitleSonarrTranslation,
	}}
	e1ID := upsertTitleItem(t, s, ctx, instance, e1)

	e2 := episodeItem(11, 3, 1, 2)
	e2.Title = "Series"
	e2.Titles = []LibraryTitle{{
		Language: "pl", Title: "Smerfy", Source: LibraryTitleSonarrTranslation,
	}}
	e2ID := upsertTitleItem(t, s, ctx, instance, e2)

	special := episodeItem(12, 3, 0, 5)
	special.Title = "Series"
	special.Titles = []LibraryTitle{{
		Language: "pl", Title: "Smerfy", Source: LibraryTitleSonarrTranslation,
	}}
	specialID := upsertTitleItem(t, s, ctx, instance, special)

	got, err := s.IdentifyTitleMatches(ctx, instance, "episode", "Smerfy", 1, 1)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches S01E01: %v", err)
	}
	if len(got) != 1 || got[0].ID != e1ID {
		t.Fatalf("S01E01 matches = %+v, want only %d", got, e1ID)
	}
	if got[0].MatchedSource != LibraryTitleSonarrTranslation ||
		got[0].MatchedLanguage != "pl" || got[0].MatchedTitle != "Smerfy" {
		t.Errorf("S01E01 matched variant = %+v", got[0])
	}

	got, err = s.IdentifyTitleMatches(ctx, instance, "episode", "Smerfy", 1, 2)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches S01E02: %v", err)
	}
	if len(got) != 1 || got[0].ID != e2ID {
		t.Errorf("S01E02 matches = %+v, want only %d", got, e2ID)
	}

	got, err = s.IdentifyTitleMatches(ctx, instance, "episode", "Smerfy", 0, 5)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches S00E05: %v", err)
	}
	if len(got) != 1 || got[0].ID != specialID {
		t.Errorf("S00E05 matches = %+v, want only %d", got, specialID)
	}

	got, err = s.IdentifyTitleMatches(ctx, instance, "episode", "Smerfy", 0, 0)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches coordinate-less: %v", err)
	}
	if len(got) != 3 || got[0].ID != e1ID || got[1].ID != e2ID || got[2].ID != specialID {
		t.Errorf("coordinate-less matches = %+v, want [%d %d %d]", got, e1ID, e2ID, specialID)
	}
}

func TestIdentifyTitleMatchesPoolBound(t *testing.T) {
	s, ctx := openTitleStore(t)
	instance := titleFixtureInstance(t, s, ctx, "main", "radarr")

	items := make([]LibraryCacheItem, 0, IdentifyPoolLimit+5)
	for i := 0; i < IdentifyPoolLimit+5; i++ {
		item := movieItem(int64(i+1), "Bound")
		item.Year = 1900 + i
		items = append(items, item)
	}
	if stats, err := s.SyncLibraryCache(ctx, instance, items); err != nil || stats.Inserted != len(items) {
		t.Fatalf("seed bound rows stats = %+v, err = %v", stats, err)
	}
	ids := make([]int64, 0, len(items))
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM arr_library_cache ORDER BY id`)
	if err != nil {
		t.Fatalf("read seeded ids: %v", err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatalf("scan seeded id: %v", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate seeded ids: %v", err)
	}
	_ = rows.Close()

	got, err := s.IdentifyTitleMatches(ctx, 0, "movie", "Bound", 0, 0)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches bound: %v", err)
	}
	if len(got) != IdentifyPoolLimit {
		t.Fatalf("bounded matches = %d, want %d", len(got), IdentifyPoolLimit)
	}
	if got[0].ID != ids[0] || got[len(got)-1].ID != ids[IdentifyPoolLimit-1] {
		t.Errorf("bounded matches = first %d last %d, want first %d last %d",
			got[0].ID, got[len(got)-1].ID, ids[0], ids[IdentifyPoolLimit-1])
	}
}

func TestSyncLibraryCacheTitleLifecycle(t *testing.T) {
	s, ctx := openTitleStore(t)
	instanceID := syncFixture(t, s, ctx)

	item := movieItem(1, "Śmierć")
	item.OriginalTitle = "  Original Movie  "
	item.Titles = []LibraryTitle{
		{Language: " PL ", Title: "  Smierc  ", Source: LibraryTitleSonarrTranslation},
		{Language: "pl", Title: "Smierc", Source: LibraryTitleSonarrTranslation}, // duplicate after canonicalisation
		{Language: "", Title: "Death", Source: LibraryTitleRadarrAlternate},
	}
	stats, err := s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{item})
	if err != nil {
		t.Fatalf("SyncLibraryCache insert: %v", err)
	}
	if stats.Inserted != 1 || stats.Updated != 0 || stats.Unchanged != 0 {
		t.Fatalf("insert stats = %+v, want 1 inserted", stats)
	}
	cacheID := func() int64 {
		var id int64
		if err := s.DB.QueryRowContext(ctx,
			`SELECT id FROM arr_library_cache WHERE media_type = 'movie' AND external_item_id = 1`,
		).Scan(&id); err != nil {
			t.Fatalf("read cache id: %v", err)
		}
		return id
	}()

	wantRows := []storedTitleRow{
		{Language: "", Title: "Śmierć", Normalised: "smierc", Source: LibraryTitlePrimary},
		{Language: "", Title: "Original Movie", Normalised: "original movie", Source: LibraryTitleOriginal},
		{Language: "pl", Title: "Smierc", Normalised: "smierc", Source: LibraryTitleSonarrTranslation},
		{Language: "", Title: "Death", Normalised: "death", Source: LibraryTitleRadarrAlternate},
	}
	rows := storedTitleRows(t, s, ctx, cacheID)
	if len(rows) != len(wantRows) {
		t.Fatalf("title rows = %+v, want %d", rows, len(wantRows))
	}
	for i, want := range wantRows {
		got := rows[i]
		if got.CacheID != cacheID || got.Language != want.Language || got.Title != want.Title ||
			got.Normalised != want.Normalised || got.Source != want.Source {
			t.Errorf("title row[%d] = %+v, want %+v", i, got, want)
		}
	}
	originalIDs := make([]int64, len(rows))
	for i := range rows {
		originalIDs[i] = rows[i].ID
	}

	// Identical pass: unchanged and no child rewrite.
	stats, err = s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{item})
	if err != nil || stats.Unchanged != 1 || stats.Updated != 0 {
		t.Fatalf("unchanged pass stats = %+v, err %v", stats, err)
	}
	rows = storedTitleRows(t, s, ctx, cacheID)
	if len(rows) != len(originalIDs) {
		t.Fatalf("title rows after unchanged pass = %d, want %d", len(rows), len(originalIDs))
	}
	for i := range originalIDs {
		if rows[i].ID != originalIDs[i] {
			t.Errorf("unchanged pass rewrote title row %d (id %d -> %d)", i, originalIDs[i], rows[i].ID)
		}
	}

	// Translation-only change marks the row updated and replaces the whole set.
	changed := item
	changed.Titles = []LibraryTitle{{
		Language: "DE", Title: "Tod", Source: LibraryTitleSonarrTranslation,
	}}
	stats, err = s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{changed})
	if err != nil || stats.Updated != 1 || stats.Unchanged != 0 {
		t.Fatalf("translation-only pass stats = %+v, err %v, want 1 updated", stats, err)
	}
	rows = storedTitleRows(t, s, ctx, cacheID)
	if len(rows) != 3 {
		t.Fatalf("title rows after translation change = %+v, want 3", rows)
	}
	if rows[0].Source != LibraryTitlePrimary || rows[1].Source != LibraryTitleOriginal ||
		rows[2].Source != LibraryTitleSonarrTranslation || rows[2].Language != "de" ||
		rows[2].Title != "Tod" || rows[2].Normalised != "tod" {
		t.Errorf("translation change rows = %+v", rows)
	}

	// Removing all translations leaves primary and original only.
	noTitles := changed
	noTitles.Titles = nil
	stats, err = s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{noTitles})
	if err != nil || stats.Updated != 1 {
		t.Fatalf("translation removal stats = %+v, err %v, want 1 updated", stats, err)
	}
	rows = storedTitleRows(t, s, ctx, cacheID)
	if len(rows) != 2 {
		t.Fatalf("title rows after removing translations = %+v, want 2", rows)
	}

	// Original equal (after normalisation) to primary is not stored as original.
	second := movieItem(2, "Śmierć")
	second.OriginalTitle = "Smierc"
	stats, err = s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{noTitles, second})
	if err != nil || stats.Updated != 0 || stats.Inserted != 1 || stats.Unchanged != 1 {
		t.Fatalf("second title pass stats = %+v, err %v", stats, err)
	}
	var secondID int64
	if err := s.DB.QueryRowContext(ctx,
		`SELECT id FROM arr_library_cache WHERE media_type = 'movie' AND external_item_id = 2`,
	).Scan(&secondID); err != nil {
		t.Fatalf("read second cache id: %v", err)
	}
	secondRows := storedTitleRows(t, s, ctx, secondID)
	if len(secondRows) != 1 || secondRows[0].Source != LibraryTitlePrimary {
		t.Errorf("second row titles = %+v, want only primary (original normalises equal)", secondRows)
	}

	// A vanished cache row cascades its title rows.
	stats, err = s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{noTitles})
	if err != nil || stats.Deleted != 1 {
		t.Fatalf("vanishing row stats = %+v, err %v, want 1 deleted", stats, err)
	}
	if count := titleCountForCache(t, s, ctx, secondID); count != 0 {
		t.Errorf("vanished row title rows = %d, want 0 (cascade)", count)
	}
	stats, err = s.SyncLibraryCache(ctx, instanceID, nil)
	if err != nil || stats.Deleted != 1 {
		t.Fatalf("empty snapshot stats = %+v, err %v, want 1 deleted", stats, err)
	}
	if count := titleCountForCache(t, s, ctx, cacheID); count != 0 {
		t.Errorf("all rows deleted: cache title rows = %d, want 0 (cascade)", count)
	}
	var total int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM arr_library_titles`).Scan(&total); err != nil {
		t.Fatalf("count all title rows: %v", err)
	}
	if total != 0 {
		t.Errorf("all title rows after empty snapshot = %d, want 0", total)
	}
}

func TestUpdateLibraryCacheItemRefreshesTitles(t *testing.T) {
	s, ctx := openTitleStore(t)
	instanceID := syncFixture(t, s, ctx)

	item := movieItem(10, "Update Movie")
	item.OriginalTitle = "Original Update"
	item.Titles = []LibraryTitle{{
		Language: "PL", Title: "Film", Source: LibraryTitleSonarrTranslation,
	}}
	if err := s.UpdateLibraryCacheItem(ctx, instanceID, item); err != nil {
		t.Fatalf("UpdateLibraryCacheItem insert: %v", err)
	}
	var cacheID int64
	if err := s.DB.QueryRowContext(ctx,
		`SELECT id FROM arr_library_cache WHERE media_type = 'movie' AND external_item_id = 10`,
	).Scan(&cacheID); err != nil {
		t.Fatalf("read cache id: %v", err)
	}
	rows := storedTitleRows(t, s, ctx, cacheID)
	if len(rows) != 3 {
		t.Fatalf("title rows after update insert = %+v, want 3", rows)
	}
	primaryID := rows[0].ID

	if err := s.UpdateLibraryCacheItem(ctx, instanceID, item); err != nil {
		t.Fatalf("UpdateLibraryCacheItem unchanged: %v", err)
	}
	rows = storedTitleRows(t, s, ctx, cacheID)
	if len(rows) != 3 || rows[0].ID != primaryID {
		t.Errorf("unchanged update rewrote titles: %+v (primary was %d)", rows, primaryID)
	}

	changed := item
	changed.Titles = []LibraryTitle{{
		Language: "de", Title: "Film Neu", Source: LibraryTitleSonarrTranslation,
	}}
	if err := s.UpdateLibraryCacheItem(ctx, instanceID, changed); err != nil {
		t.Fatalf("UpdateLibraryCacheItem translation change: %v", err)
	}
	rows = storedTitleRows(t, s, ctx, cacheID)
	if len(rows) != 3 {
		t.Fatalf("title rows after update change = %+v, want 3", rows)
	}
	if rows[2].Language != "de" || rows[2].Title != "Film Neu" || rows[2].Normalised != "film neu" {
		t.Errorf("updated translation row = %+v, want de/Film Neu", rows[2])
	}
	for _, row := range rows {
		if row.Title == "Film" {
			t.Errorf("old translation survived single-item update: %+v", rows)
		}
	}

	// Vanished cache row cascade.
	if _, err := s.DB.ExecContext(ctx, `DELETE FROM arr_library_cache WHERE id = ?`, cacheID); err != nil {
		t.Fatalf("delete cache row: %v", err)
	}
	if count := titleCountForCache(t, s, ctx, cacheID); count != 0 {
		t.Errorf("title rows after cache delete = %d, want 0 (cascade)", count)
	}
}

func TestLibraryTitleValidation(t *testing.T) {
	s, ctx := openTitleStore(t)
	instanceID := syncFixture(t, s, ctx)

	for _, tc := range []struct {
		name   string
		titles []LibraryTitle
	}{
		{"empty title", []LibraryTitle{{Title: "  ", Source: LibraryTitleSonarrTranslation}}},
		{"empty source", []LibraryTitle{{Title: "Title"}}},
		{"primary as input source", []LibraryTitle{{Title: "Title", Source: LibraryTitlePrimary}}},
		{"original as input source", []LibraryTitle{{Title: "Title", Source: LibraryTitleOriginal}}},
		{"unknown source", []LibraryTitle{{Title: "Title", Source: "other"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := movieItem(20, "Validation Movie")
			item.Titles = tc.titles
			if _, err := s.SyncLibraryCache(ctx, instanceID, []LibraryCacheItem{item}); !errors.Is(err, ErrInvalidLibraryItem) {
				t.Errorf("SyncLibraryCache error = %v, want ErrInvalidLibraryItem", err)
			}
			if err := s.UpdateLibraryCacheItem(ctx, instanceID, item); !errors.Is(err, ErrInvalidLibraryItem) {
				t.Errorf("UpdateLibraryCacheItem error = %v, want ErrInvalidLibraryItem", err)
			}
		})
	}
	var cacheCount, titleCount int
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM arr_library_cache`).Scan(&cacheCount); err != nil {
		t.Fatalf("count cache rows: %v", err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT count(*) FROM arr_library_titles`).Scan(&titleCount); err != nil {
		t.Fatalf("count title rows: %v", err)
	}
	if cacheCount != 0 || titleCount != 0 {
		t.Errorf("invalid items wrote cache=%d titles=%d, want 0/0", cacheCount, titleCount)
	}
}

// TestMigration0025StaleBackfillRepairedOnSync pins the repair promise: the 0025
// backfill writes lower(trim(title)), which is stale for folded titles and
// internal whitespace, so an otherwise unchanged first sync must rewrite the
// stored children with NormaliseTitle values; IdentifyTitleMatches then finds
// the folded spelling. A second unchanged sync must not touch canonical rows.
func TestMigration0025StaleBackfillRepairedOnSync(t *testing.T) {
	pre := openPreMigrationsDB(t, 25) // through 0024
	res, err := pre.Exec(
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES ('main', 'radarr', 'http://radarr.invalid', x'00', '0000', 1)`)
	if err != nil {
		t.Fatalf("seed pre-0025 instance: %v", err)
	}
	instanceID, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("instance id: %v", err)
	}
	if _, err := pre.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, original_title, year, eligibility_status)
		 VALUES (?, 'movie', 1, 'Śmierć', 'Original Śmierć', 1995, 'eligible')`,
		instanceID); err != nil {
		t.Fatalf("seed pre-0025 diacritic row: %v", err)
	}
	if _, err := pre.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, year, eligibility_status)
		 VALUES (?, 'movie', 2, '  Multi   Space  ', 2000, 'eligible')`,
		instanceID); err != nil {
		t.Fatalf("seed pre-0025 whitespace row: %v", err)
	}

	dataDir := t.TempDir()
	copyPath := filepath.Join(dataDir, DBFile)
	if _, err := pre.Exec(`VACUUM INTO ?`, copyPath); err != nil {
		t.Fatalf("copy pre-0025 database: %v", err)
	}

	// Open applies migration 0025's backfill to the copied database.
	s, err := Open(dataDir)
	if err != nil {
		t.Fatalf("Open migrated copy: %v", err)
	}
	defer func() { _ = s.Close() }()
	ctx := context.Background()

	// Before any sync, the backfilled normalised_title is stale and the folded
	// query misses (proving the fixture exercises the 0025 backfill).
	if before, err := s.IdentifyTitleMatches(ctx, 0, "movie", "Smierc", 0, 0); err != nil || len(before) != 0 {
		t.Fatalf("pre-sync folded identify = %+v, err %v, want none (stale backfill)", before, err)
	}

	rows, err := s.libraryCacheRows(ctx, instanceID)
	if err != nil {
		t.Fatalf("read migrated rows: %v", err)
	}
	items := make([]LibraryCacheItem, 0, len(rows))
	for _, row := range rows {
		item := row.LibraryCacheItem
		item.Titles = nil
		items = append(items, item)
	}
	if len(items) != 2 {
		t.Fatalf("migrated items = %d, want 2", len(items))
	}

	stats, err := s.SyncLibraryCache(ctx, instanceID, items)
	if err != nil {
		t.Fatalf("first sync after migrate: %v", err)
	}
	if stats.Updated != 2 || stats.Unchanged != 0 {
		t.Fatalf("first sync stats = %+v, want 2 updated (stale primary/original repair)", stats)
	}

	got, err := s.IdentifyTitleMatches(ctx, 0, "movie", "Smierc", 0, 0)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches Smierc: %v", err)
	}
	if len(got) != 1 || got[0].Title != "Śmierć" || got[0].MatchedTitle != "Śmierć" ||
		got[0].MatchedSource != LibraryTitlePrimary {
		t.Errorf("folded identify = %+v, want Śmierć primary", got)
	}
	got, err = s.IdentifyTitleMatches(ctx, 0, "movie", "multi space", 0, 0)
	if err != nil {
		t.Fatalf("IdentifyTitleMatches multi space: %v", err)
	}
	if len(got) != 1 || got[0].Title != "  Multi   Space  " {
		t.Errorf("whitespace identify = %+v, want the multi-space row", got)
	}

	// Rows are canonical now; a second sync must be unchanged and rewrite no
	// child rows.
	idsBefore := map[int64][]int64{}
	for _, row := range rows {
		for _, stored := range storedTitleRows(t, s, ctx, row.ID) {
			idsBefore[row.ID] = append(idsBefore[row.ID], stored.ID)
		}
	}
	stats, err = s.SyncLibraryCache(ctx, instanceID, items)
	if err != nil {
		t.Fatalf("second sync after repair: %v", err)
	}
	if stats.Unchanged != 2 || stats.Updated != 0 {
		t.Fatalf("second sync stats = %+v, want 2 unchanged", stats)
	}
	for cacheID, wantIDs := range idsBefore {
		after := storedTitleRows(t, s, ctx, cacheID)
		if len(after) != len(wantIDs) {
			t.Fatalf("cache row %d title rows after second sync = %d, want %d", cacheID, len(after), len(wantIDs))
		}
		for i := range wantIDs {
			if after[i].ID != wantIDs[i] {
				t.Errorf("cache row %d title[%d] rewritten %d -> %d on unchanged sync",
					cacheID, i, wantIDs[i], after[i].ID)
			}
		}
	}

	// UpdateLibraryCacheItem uses the same equality: simulate a stale child and
	// prove the single-item path repairs it.
	for _, row := range rows {
		if row.Title == "Śmierć" {
			if _, err := s.DB.ExecContext(ctx,
				`UPDATE arr_library_titles SET normalised_title = 'Śmierć'
				 WHERE library_cache_id = ? AND source = 'primary'`, row.ID); err != nil {
				t.Fatalf("make primary child stale: %v", err)
			}
			item := row.LibraryCacheItem
			item.Titles = nil
			if err := s.UpdateLibraryCacheItem(ctx, instanceID, item); err != nil {
				t.Fatalf("UpdateLibraryCacheItem stale repair: %v", err)
			}
			if repaired, err := s.IdentifyTitleMatches(ctx, 0, "movie", "Smierc", 0, 0); err != nil ||
				len(repaired) != 1 || repaired[0].ID != row.ID {
				t.Errorf("folded identify after update repair = %+v, err %v, want row %d", repaired, err, row.ID)
			}
		}
	}
}

// TestLibraryTitlesEqualChildlessRow pins the zero-child hardening: a cache row
// with no arr_library_titles children compares unequal to an item that derives
// entries, so a live sync/update repairs it; only an item with no entries at
// all equals a childless row.
func TestLibraryTitlesEqualChildlessRow(t *testing.T) {
	item := movieItem(1, "Film")
	if libraryTitlesEqual(libraryCacheRow{LibraryCacheItem: item}, item) {
		t.Error("childless row compared equal to a non-empty item; its children would never be written")
	}
	empty := LibraryCacheItem{}
	if !libraryTitlesEqual(libraryCacheRow{LibraryCacheItem: empty}, empty) {
		t.Error("childless row compared unequal to an item that derives no entries")
	}
}

// TestChildlessCacheRowRepairedOnUpdate proves UpdateLibraryCacheItem writes the
// derived primary child for a direct cache row that has none, even when every
// other synced field already matches.
func TestChildlessCacheRowRepairedOnUpdate(t *testing.T) {
	s, ctx := openTitleStore(t)
	instanceID := syncFixture(t, s, ctx)
	item := movieItem(1, "Repaired Film")
	if err := s.UpdateLibraryCacheItem(ctx, instanceID, item); err != nil {
		t.Fatalf("seed cache row: %v", err)
	}
	row, ok, err := s.libraryCacheRowByKey(ctx, instanceID, item.MediaType, item.ExternalItemID)
	if err != nil || !ok {
		t.Fatalf("read seeded cache row: ok=%v err=%v", ok, err)
	}
	if _, err := s.DB.ExecContext(ctx,
		`DELETE FROM arr_library_titles WHERE library_cache_id = ?`, row.ID); err != nil {
		t.Fatalf("drop title children: %v", err)
	}
	if count := titleCountForCache(t, s, ctx, row.ID); count != 0 {
		t.Fatalf("title children before repair = %d, want 0", count)
	}
	if err := s.UpdateLibraryCacheItem(ctx, instanceID, row.LibraryCacheItem); err != nil {
		t.Fatalf("UpdateLibraryCacheItem repair: %v", err)
	}
	rows := storedTitleRows(t, s, ctx, row.ID)
	if len(rows) != 1 || rows[0].Source != LibraryTitlePrimary || rows[0].Title != "Repaired Film" ||
		rows[0].Normalised != "repaired film" {
		t.Errorf("repaired title rows = %+v, want one primary child", rows)
	}
}

// TestExactTitleRowsFoldedNearestAdvice pins the not-in-library nearest advice
// read: the primary child's normalised_title is indexed, so a folded query
// (Smierc, collapsed whitespace) reaches a diacritic cache title, while
// punctuation stays distinct, translation-only children never satisfy the
// advice, and instance/media/enabled filters still apply.
func TestExactTitleRowsFoldedNearestAdvice(t *testing.T) {
	s, ctx := openTitleStore(t)
	instance := titleFixtureInstance(t, s, ctx, "main", "radarr")
	otherInstance := titleFixtureInstance(t, s, ctx, "other", "radarr")
	disabled := titleFixtureInstance(t, s, ctx, "removed", "radarr")
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE arr_instances SET enabled = 0 WHERE id = ?`, disabled); err != nil {
		t.Fatalf("disable instance: %v", err)
	}

	diacritic := seedTitleCacheRow(t, s, ctx, instance, "movie", 1,
		"Śmierć", "", 1995, nil, nil)
	spaced := seedTitleCacheRow(t, s, ctx, instance, "movie", 2,
		"Multi   Space", "", 2000, nil, nil)
	punctuated := seedTitleCacheRow(t, s, ctx, instance, "movie", 3,
		"Kraina Lodu: The Series", "", 2013, nil, nil)
	seedTitleVariant(t, s, ctx, diacritic, "", "Śmierć", LibraryTitlePrimary)
	seedTitleVariant(t, s, ctx, spaced, "", "Multi   Space", LibraryTitlePrimary)
	seedTitleVariant(t, s, ctx, punctuated, "", "Kraina Lodu: The Series", LibraryTitlePrimary)

	// Only the translation child matches "Smerfy"; the primary does not, so the
	// nearest-advice read must not offer this row.
	variantOnly := seedTitleCacheRow(t, s, ctx, instance, "movie", 4,
		"Frozen", "", 2013, nil, nil)
	seedTitleVariant(t, s, ctx, variantOnly, "", "Frozen", LibraryTitlePrimary)
	seedTitleVariant(t, s, ctx, variantOnly, "pl", "Smerfy", LibraryTitleSonarrTranslation)

	// The same primary title on another instance, another media kind and a
	// disabled instance: each must be excluded by its own predicate.
	otherMovie := seedTitleCacheRow(t, s, ctx, otherInstance, "movie", 5,
		"Smierc", "", 1995, nil, nil)
	otherEpisode := seedTitleCacheRow(t, s, ctx, instance, "episode", 6,
		"Smierc", "", 1995, intPtr(1), intPtr(1))
	hiddenMovie := seedTitleCacheRow(t, s, ctx, disabled, "movie", 7,
		"Smierc", "", 1995, nil, nil)
	for _, id := range []int64{otherMovie, otherEpisode, hiddenMovie} {
		seedTitleVariant(t, s, ctx, id, "", "Smierc", LibraryTitlePrimary)
	}

	for _, tc := range []struct {
		name  string
		title string
		want  int64
	}{
		{"folded diacritics", "Smierc", diacritic},
		{"folded with surrounding blanks", "  smierc  ", diacritic},
		{"collapsed internal whitespace", "Multi Space", spaced},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := s.ExactTitleRows(ctx, instance, "movie", tc.title)
			if err != nil {
				t.Fatalf("ExactTitleRows: %v", err)
			}
			if len(got) != 1 || got[0].ID != tc.want {
				t.Fatalf("ExactTitleRows(%q) = %+v, want only row %d", tc.title, got, tc.want)
			}
		})
	}
	got, err := s.ExactTitleRows(ctx, instance, "movie", "Kraina Lodu")
	if err != nil {
		t.Fatalf("ExactTitleRows punctuation: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("punctuation-distinct title matched = %+v, want none", got)
	}
	if got, err := s.ExactTitleRows(ctx, instance, "movie", "Smerfy"); err != nil || len(got) != 0 {
		t.Errorf("translation-only match = %+v, err %v, want none", got, err)
	}

	// Unfiltered instance, movie only: the diacritic row and the other
	// instance's movie, never the disabled instance or the episode row.
	got, err = s.ExactTitleRows(ctx, 0, "movie", "Smierc")
	if err != nil {
		t.Fatalf("ExactTitleRows unfiltered: %v", err)
	}
	if len(got) != 2 || got[0].ID != diacritic || got[1].ID != otherMovie {
		t.Errorf("ExactTitleRows unfiltered = %+v, want rows %d and %d", got, diacritic, otherMovie)
	}
}
