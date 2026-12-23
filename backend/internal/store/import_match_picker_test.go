package store

import (
	"context"
	"slices"
	"testing"
)

// pickerTitles extracts the titles in result order for order assertions.
func pickerTitles(items []MatchTitleItem) []string {
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.Title
	}
	return out
}

// pickerByTitle finds one result by title.
func pickerByTitle(t *testing.T, items []MatchTitleItem, title string) MatchTitleItem {
	t.Helper()
	for _, item := range items {
		if item.Title == title {
			return item
		}
	}
	t.Fatalf("title %q missing from results %+v", title, items)
	return MatchTitleItem{}
}

// disabledInstance seeds an arr_instances row that is not enabled.
func disabledInstance(t *testing.T, s *Store, ctx context.Context, name, kind string) int64 {
	t.Helper()
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES (?, ?, 'http://removed.invalid', x'00', '0000', 0)`, name, kind)
	if err != nil {
		t.Fatalf("insert disabled arr instance: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("disabled instance id: %v", err)
	}
	return id
}

// TestSearchMatchTitlesDistinctSeriesAndMovies pins the mirror-only title
// picker: one item per movie row, one item per distinct series using MIN(id)
// as the representative row, series-level metadata, merged ordering by
// lower(title)/year/media_type/id, original_title matching and the limit.
func TestSearchMatchTitlesDistinctSeriesAndMovies(t *testing.T) {
	s, ctx, sonarr := hierarchyStore(t)
	radarr := libraryInstance(t, s, ctx, "Radarr", "radarr")

	arrivalID := hierarchyMovie(t, s, ctx, radarr, 11, "Arrival", "Przybycie", 2016,
		"/media/movies/Arrival.mkv", "eligible")
	shrekID := hierarchyMovie(t, s, ctx, radarr, 12, "Shrek", "", 2001,
		"/media/movies/Shrek.mkv", "eligible")
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE arr_library_cache SET imdb_id = ' tt0000011 ' WHERE id = ?`, arrivalID); err != nil {
		t.Fatalf("set movie imdb id: %v", err)
	}

	smurfsFirst := hierarchyEpisode(t, s, ctx, sonarr, 3, 1, 1, "The Smurfs", 1981,
		hierarchyEpisodeOpts{OriginalTitle: "Smerfy"})
	hierarchyEpisode(t, s, ctx, sonarr, 3, 1, 2, "The Smurfs", 1981,
		hierarchyEpisodeOpts{OriginalTitle: "Smerfy"})
	hierarchyEpisode(t, s, ctx, sonarr, 3, 2, 1, "The Smurfs", 1981,
		hierarchyEpisodeOpts{OriginalTitle: "Smerfy"})
	if _, err := s.DB.ExecContext(ctx,
		`UPDATE arr_library_cache SET tvdb_id = 75719, imdb_id = ' tt1234567 '
		 WHERE series_id = 3 AND media_type = 'episode'`); err != nil {
		t.Fatalf("set series ids: %v", err)
	}
	darkFirst := hierarchyEpisode(t, s, ctx, sonarr, 4, 1, 1, "Dark", 2017,
		hierarchyEpisodeOpts{})
	hierarchyEpisode(t, s, ctx, sonarr, 4, 1, 2, "Dark", 2017,
		hierarchyEpisodeOpts{})

	items, err := s.SearchMatchTitles(ctx, "", MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles blank: %v", err)
	}
	if want := []string{"Arrival", "Dark", "Shrek", "The Smurfs"}; !slices.Equal(pickerTitles(items), want) {
		t.Fatalf("blank search titles = %v, want %v", pickerTitles(items), want)
	}

	arrival := pickerByTitle(t, items, "Arrival")
	if arrival.MediaType != "movie" || arrival.LibraryCacheID != arrivalID ||
		arrival.SeriesID != 0 || arrival.TVDBID != 0 || arrival.Year != 2016 ||
		arrival.IMDBID != "tt0000011" {
		t.Errorf("Arrival item = %+v, want movie row with trimmed imdb id", arrival)
	}
	shrek := pickerByTitle(t, items, "Shrek")
	if shrek.MediaType != "movie" || shrek.LibraryCacheID != shrekID || shrek.IMDBID != "" {
		t.Errorf("Shrek item = %+v", shrek)
	}

	smurfs := pickerByTitle(t, items, "The Smurfs")
	if smurfs.MediaType != "series" || smurfs.SeriesID != 3 ||
		smurfs.LibraryCacheID != smurfsFirst || smurfs.Year != 1981 ||
		smurfs.TVDBID != 75719 || smurfs.IMDBID != "tt1234567" {
		t.Errorf("The Smurfs item = %+v, want one series item with MIN(id) %d", smurfs, smurfsFirst)
	}
	dark := pickerByTitle(t, items, "Dark")
	if dark.MediaType != "series" || dark.SeriesID != 4 ||
		dark.LibraryCacheID != darkFirst || dark.Year != 2017 {
		t.Errorf("Dark item = %+v", dark)
	}

	// Filtering matches title and original_title case-insensitively.
	items, err = s.SearchMatchTitles(ctx, "SMURF", 10)
	if err != nil {
		t.Fatalf("SearchMatchTitles title filter: %v", err)
	}
	if len(items) != 1 || items[0].SeriesID != 3 || items[0].MediaType != "series" {
		t.Errorf("q=SMURF = %+v, want only series 3", items)
	}
	items, err = s.SearchMatchTitles(ctx, "przybycie", 10)
	if err != nil {
		t.Fatalf("SearchMatchTitles original title: %v", err)
	}
	if len(items) != 1 || items[0].LibraryCacheID != arrivalID {
		t.Errorf("q=przybycie = %+v, want Arrival", items)
	}
	items, err = s.SearchMatchTitles(ctx, "smerfy", 10)
	if err != nil {
		t.Fatalf("SearchMatchTitles series original title: %v", err)
	}
	if len(items) != 1 || items[0].SeriesID != 3 {
		t.Errorf("q=smerfy = %+v, want series 3 via original_title", items)
	}

	limited, err := s.SearchMatchTitles(ctx, "", 2)
	if err != nil {
		t.Fatalf("SearchMatchTitles limit: %v", err)
	}
	if want := []string{"Arrival", "Dark"}; !slices.Equal(pickerTitles(limited), want) {
		t.Errorf("limit 2 titles = %v, want %v", pickerTitles(limited), want)
	}
}

// TestSearchMatchTitlesEscapesLikeAndSkipsDisabledInstance pins that LIKE
// metacharacters in the query are literal, and that rows belonging to a
// disabled arr connection never appear in the picker.
func TestSearchMatchTitlesEscapesLikeAndSkipsDisabledInstance(t *testing.T) {
	s, ctx, _ := hierarchyStore(t)
	radarr := libraryInstance(t, s, ctx, "Radarr", "radarr")
	removedSonarr := disabledInstance(t, s, ctx, "Removed Sonarr", "sonarr")
	removedRadarr := disabledInstance(t, s, ctx, "Removed Radarr", "radarr")

	percentID := hierarchyMovie(t, s, ctx, radarr, 1, "100% Wolf", "", 2006,
		"/media/movies/wolf.mkv", "eligible")
	hierarchyMovie(t, s, ctx, radarr, 2, "1000 Wolves", "", 2006,
		"/media/movies/wolves.mkv", "eligible")
	underscoreID := hierarchyMovie(t, s, ctx, radarr, 3, "Show_A", "", 2020,
		"/media/movies/showa.mkv", "eligible")
	hierarchyMovie(t, s, ctx, radarr, 4, "ShowXA", "", 2020,
		"/media/movies/showxa.mkv", "eligible")
	backslashID := hierarchyMovie(t, s, ctx, radarr, 5, `Back\Slash`, "", 2021,
		"/media/movies/backslash.mkv", "eligible")
	hierarchyMovie(t, s, ctx, radarr, 6, "BackSlash", "", 2021,
		"/media/movies/backslash-plain.mkv", "eligible")
	hierarchyMovie(t, s, ctx, removedRadarr, 90, "Hidden Film", "", 2000,
		"/media/movies/hidden.mkv", "eligible")
	hierarchyEpisode(t, s, ctx, removedSonarr, 90, 1, 1, "Hidden Show", 2000,
		hierarchyEpisodeOpts{})

	items, err := s.SearchMatchTitles(ctx, "100%", MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles q=100%%: %v", err)
	}
	if len(items) != 1 || items[0].LibraryCacheID != percentID {
		t.Errorf("q=100%% = %+v, want only literal 100%% Wolf", items)
	}

	items, err = s.SearchMatchTitles(ctx, "Show_A", MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles q=Show_A: %v", err)
	}
	if len(items) != 1 || items[0].LibraryCacheID != underscoreID {
		t.Errorf("q=Show_A = %+v, want only literal Show_A", items)
	}

	items, err = s.SearchMatchTitles(ctx, `Back\Slash`, MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles q=Back\\Slash: %v", err)
	}
	if len(items) != 1 || items[0].LibraryCacheID != backslashID {
		t.Errorf("q=Back\\Slash = %+v, want only the literal backslash row %d", items, backslashID)
	}
	items, err = s.SearchMatchTitles(ctx, `Back\`, MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles q=Back\\: %v", err)
	}
	if len(items) != 1 || items[0].LibraryCacheID != backslashID {
		t.Errorf("q=Back\\ = %+v, want the literal backslash row %d without a LIKE/ESCAPE error", items, backslashID)
	}

	// The enabled Sonarr instance has no matching series; the disabled rows
	// must not leak into any query, including a blank browse.
	items, err = s.SearchMatchTitles(ctx, "Hidden", MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles q=Hidden: %v", err)
	}
	if len(items) != 0 {
		t.Errorf("q=Hidden = %+v, want empty (disabled instances excluded)", items)
	}
	items, err = s.SearchMatchTitles(ctx, "", MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles blank: %v", err)
	}
	if want := []string{"100% Wolf", "1000 Wolves", `Back\Slash`, "BackSlash", "Show_A", "ShowXA"}; !slices.Equal(pickerTitles(items), want) {
		t.Errorf("blank titles = %v, want %v (disabled rows excluded)", pickerTitles(items), want)
	}
	for _, item := range items {
		if item.SeriesID == 90 {
			t.Errorf("disabled series leaked into picker: %+v", item)
		}
	}
}

// TestSearchMatchTitlesUnicodeOrderAndLimit pins that the picker's single
// ORDER BY ... LIMIT uses Go strings.ToLower ordering rather than SQLite NOCASE
// (which folds ASCII only): Go lowercase orders alpha < äad < äbc, so limit 2
// keeps Alpha and äad, where NOCASE would truncate to Alpha and Äbc.
func TestSearchMatchTitlesUnicodeOrderAndLimit(t *testing.T) {
	s, ctx, _ := hierarchyStore(t)
	radarr := libraryInstance(t, s, ctx, "Radarr", "radarr")
	hierarchyMovie(t, s, ctx, radarr, 1, "Alpha", "", 2001, "/media/movies/alpha.mkv", "eligible")
	hierarchyMovie(t, s, ctx, radarr, 2, "Äbc", "", 2001, "/media/movies/abc.mkv", "eligible")
	hierarchyMovie(t, s, ctx, radarr, 3, "äad", "", 2001, "/media/movies/aad.mkv", "eligible")

	all, err := s.SearchMatchTitles(ctx, "", MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles: %v", err)
	}
	if want := []string{"Alpha", "äad", "Äbc"}; !slices.Equal(pickerTitles(all), want) {
		t.Errorf("titles = %v, want Go-lowercase order %v", pickerTitles(all), want)
	}
	limited, err := s.SearchMatchTitles(ctx, "", 2)
	if err != nil {
		t.Fatalf("SearchMatchTitles limit 2: %v", err)
	}
	if want := []string{"Alpha", "äad"}; !slices.Equal(pickerTitles(limited), want) {
		t.Errorf("limit 2 titles = %v, want %v", pickerTitles(limited), want)
	}
}

// TestSearchMatchTitlesMixedKindTieBreak pins the merged ordering: equal titles
// break by year, then media type (movie before series), then representative id.
func TestSearchMatchTitlesMixedKindTieBreak(t *testing.T) {
	s, ctx, sonarr := hierarchyStore(t)
	radarr := libraryInstance(t, s, ctx, "Radarr", "radarr")
	hierarchyMovie(t, s, ctx, radarr, 1, "Twin", "", 2000, "/media/movies/twin.mkv", "eligible")
	hierarchyMovie(t, s, ctx, radarr, 2, "Twin", "", 2010, "/media/movies/twin2.mkv", "eligible")
	hierarchyEpisode(t, s, ctx, sonarr, 5, 1, 1, "Twin", 2000, hierarchyEpisodeOpts{})
	hierarchyEpisode(t, s, ctx, sonarr, 5, 1, 2, "Twin", 2000, hierarchyEpisodeOpts{})

	items, err := s.SearchMatchTitles(ctx, "Twin", MatchTitleSearchLimit)
	if err != nil {
		t.Fatalf("SearchMatchTitles: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("items = %+v, want 3 (two movies and one series)", items)
	}
	if items[0].MediaType != "movie" || items[0].Year != 2000 {
		t.Errorf("item[0] = %+v, want movie 2000", items[0])
	}
	if items[1].MediaType != "series" || items[1].Year != 2000 || items[1].SeriesID != 5 {
		t.Errorf("item[1] = %+v, want series 2000", items[1])
	}
	if items[2].MediaType != "movie" || items[2].Year != 2010 {
		t.Errorf("item[2] = %+v, want movie 2010", items[2])
	}
}

// TestSearchMatchTitlesTieBreakOrder pins each merged ordering key in turn:
// lower(title) beats raw byte order, year beats insertion id, media_type beats
// id, and identical rows fall back to ascending LibraryCacheID.
func TestSearchMatchTitlesTieBreakOrder(t *testing.T) {
	t.Run("lower title", func(t *testing.T) {
		s, ctx, _ := hierarchyStore(t)
		radarr := libraryInstance(t, s, ctx, "Radarr", "radarr")
		hierarchyMovie(t, s, ctx, radarr, 1, "Banana", "", 2020,
			"/media/movies/banana.mkv", "eligible")
		hierarchyMovie(t, s, ctx, radarr, 2, "apple", "", 2020,
			"/media/movies/apple.mkv", "eligible")

		items, err := s.SearchMatchTitles(ctx, "", MatchTitleSearchLimit)
		if err != nil {
			t.Fatalf("SearchMatchTitles: %v", err)
		}
		if want := []string{"apple", "Banana"}; !slices.Equal(pickerTitles(items), want) {
			t.Errorf("titles = %v, want %v (lower(title), not byte order)", pickerTitles(items), want)
		}
	})

	t.Run("year beats later id", func(t *testing.T) {
		s, ctx, _ := hierarchyStore(t)
		radarr := libraryInstance(t, s, ctx, "Radarr", "radarr")
		newerID := hierarchyMovie(t, s, ctx, radarr, 1, "Same", "", 2010,
			"/media/movies/newer.mkv", "eligible")
		olderID := hierarchyMovie(t, s, ctx, radarr, 2, "Same", "", 2000,
			"/media/movies/older.mkv", "eligible")

		items, err := s.SearchMatchTitles(ctx, "", MatchTitleSearchLimit)
		if err != nil {
			t.Fatalf("SearchMatchTitles: %v", err)
		}
		if want := []string{"Same", "Same"}; !slices.Equal(pickerTitles(items), want) {
			t.Fatalf("titles = %v, want %v", pickerTitles(items), want)
		}
		if len(items) != 2 || items[0].LibraryCacheID != olderID || items[0].Year != 2000 ||
			items[1].LibraryCacheID != newerID || items[1].Year != 2010 {
			t.Errorf("items = %+v, want older year/id %d first, then %d", items, olderID, newerID)
		}
	})

	t.Run("media type beats id", func(t *testing.T) {
		s, ctx, sonarr := hierarchyStore(t)
		radarr := libraryInstance(t, s, ctx, "Radarr", "radarr")
		seriesID := hierarchyEpisode(t, s, ctx, sonarr, 7, 1, 1, "Same", 2020,
			hierarchyEpisodeOpts{})
		movieID := hierarchyMovie(t, s, ctx, radarr, 1, "Same", "", 2020,
			"/media/movies/same.mkv", "eligible")

		items, err := s.SearchMatchTitles(ctx, "", MatchTitleSearchLimit)
		if err != nil {
			t.Fatalf("SearchMatchTitles: %v", err)
		}
		if len(items) != 2 ||
			items[0].MediaType != "movie" || items[0].LibraryCacheID != movieID ||
			items[1].MediaType != "series" || items[1].LibraryCacheID != seriesID {
			t.Errorf("items = %+v, want movie %d before series %d by media_type", items, movieID, seriesID)
		}
	})

	t.Run("id tie-break", func(t *testing.T) {
		s, ctx, _ := hierarchyStore(t)
		radarr := libraryInstance(t, s, ctx, "Radarr", "radarr")
		firstID := hierarchyMovie(t, s, ctx, radarr, 1, "Twin", "", 2020,
			"/media/movies/twin-first.mkv", "eligible")
		secondID := hierarchyMovie(t, s, ctx, radarr, 2, "Twin", "", 2020,
			"/media/movies/twin-second.mkv", "eligible")
		if firstID >= secondID {
			t.Fatalf("fixture ids = %d, %d, want ascending insertion ids", firstID, secondID)
		}

		items, err := s.SearchMatchTitles(ctx, "", MatchTitleSearchLimit)
		if err != nil {
			t.Fatalf("SearchMatchTitles: %v", err)
		}
		if want := []string{"Twin", "Twin"}; !slices.Equal(pickerTitles(items), want) {
			t.Fatalf("titles = %v, want %v", pickerTitles(items), want)
		}
		if len(items) != 2 || items[0].LibraryCacheID != firstID ||
			items[1].LibraryCacheID != secondID {
			t.Errorf("items = %+v, want ascending ids [%d %d]", items, firstID, secondID)
		}
	})
}

// TestSeriesMetaByIDs pins the batched pinned-series metadata read: enabled
// series return title/year, unknown ids and disabled instances are absent, and
// duplicate/zero ids are harmless.
func TestSeriesMetaByIDs(t *testing.T) {
	s, ctx, sonarr := hierarchyStore(t)
	removed := disabledInstance(t, s, ctx, "Removed Sonarr", "sonarr")

	hierarchyEpisode(t, s, ctx, sonarr, 3, 1, 1, "The Smurfs", 1981, hierarchyEpisodeOpts{})
	hierarchyEpisode(t, s, ctx, sonarr, 3, 1, 2, "The Smurfs", 1981, hierarchyEpisodeOpts{})
	hierarchyEpisode(t, s, ctx, sonarr, 4, 1, 1, "Dark", 2017, hierarchyEpisodeOpts{})
	hierarchyEpisode(t, s, ctx, removed, 5, 1, 1, "Hidden Show", 2000, hierarchyEpisodeOpts{})

	meta, err := s.SeriesMetaByIDs(ctx, []int64{3, 4, 5, 999, 3, 0, -7})
	if err != nil {
		t.Fatalf("SeriesMetaByIDs: %v", err)
	}
	if len(meta) != 2 {
		t.Fatalf("meta = %+v, want only series 3 and 4", meta)
	}
	if got := meta[3]; got.Title != "The Smurfs" || got.Year != 1981 {
		t.Errorf("series 3 meta = %+v, want The Smurfs (1981)", got)
	}
	if got := meta[4]; got.Title != "Dark" || got.Year != 2017 {
		t.Errorf("series 4 meta = %+v, want Dark (2017)", got)
	}
	if _, ok := meta[5]; ok {
		t.Errorf("disabled series 5 present in meta: %+v", meta[5])
	}
	if _, ok := meta[999]; ok {
		t.Errorf("unknown series 999 present in meta: %+v", meta[999])
	}

	empty, err := s.SeriesMetaByIDs(ctx, nil)
	if err != nil {
		t.Fatalf("SeriesMetaByIDs nil: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Errorf("nil ids meta = %+v, want empty non-nil map", empty)
	}
}
