package arrsync

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// readTitles loads the mirrored arr_library_titles rows for one cache item,
// ordered deterministically by source, language and title.
func readTitles(t *testing.T, st *store.Store, mediaType string, externalID int64) []store.LibraryTitle {
	t.Helper()
	rows, err := st.DB.Query(
		`SELECT t.language, t.title, t.source
		   FROM arr_library_titles t
		   JOIN arr_library_cache c ON c.id = t.library_cache_id
		  WHERE c.media_type = ? AND c.external_item_id = ?`,
		mediaType, externalID)
	if err != nil {
		t.Fatalf("query arr_library_titles: %v", err)
	}
	defer rows.Close()

	titles := []store.LibraryTitle{}
	for rows.Next() {
		var title store.LibraryTitle
		if err := rows.Scan(&title.Language, &title.Title, &title.Source); err != nil {
			t.Fatalf("scan arr_library_titles: %v", err)
		}
		titles = append(titles, title)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate arr_library_titles: %v", err)
	}
	slices.SortFunc(titles, func(a, b store.LibraryTitle) int {
		if c := strings.Compare(a.Source, b.Source); c != 0 {
			return c
		}
		if c := strings.Compare(a.Language, b.Language); c != 0 {
			return c
		}
		return strings.Compare(a.Title, b.Title)
	})
	return titles
}

// TestPollerMirrorsRadarrAlternateTitles pins the Radarr side: every non-empty
// alternate title reaches the mirror with empty language and the radarr_alternate
// source, without filtering by sourceType; blank and duplicate entries drop.
func TestPollerMirrorsRadarrAlternateTitles(t *testing.T) {
	r := languageRig(t, "radarr")
	src := &fakeRadarr{movies: []arr.Movie{{
		ID: 7, Title: "Shrek", Year: 2001, HasFile: true, Monitored: true,
		OriginalLanguage: arr.Language{ID: 1, Name: "English"},
		AlternateTitles: []arr.AlternateTitle{
			{SourceType: "tmdb", Title: " Shrek "},
			{SourceType: "user", Title: "Shrek"},
			{SourceType: "indexer", Title: ""},
			{SourceType: "mappings", Title: "   "},
			{SourceType: "unknown-source-type", Title: "Zielony Ogr"},
		},
		MovieFile: &arr.MediaFile{Path: "/media/movies/Shrek/Shrek.mkv"},
	}}}
	p := radarrLanguagePoller(t, r, src)
	if _, err := p.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	want := []store.LibraryTitle{
		{Language: "", Title: "Shrek", Source: store.LibraryTitlePrimary},
		{Language: "", Title: "Shrek", Source: store.LibraryTitleRadarrAlternate},
		{Language: "", Title: "Zielony Ogr", Source: store.LibraryTitleRadarrAlternate},
	}
	if got := readTitles(t, r.store, "movie", 7); !slices.Equal(got, want) {
		t.Errorf("movie titles = %+v, want %+v", got, want)
	}
}

// TestRadarrAlternateTitlesPayloadOrder pins the poller mapping itself: payload
// order is preserved and duplicates/blanks are dropped before the store's
// canonicalisation.
func TestRadarrAlternateTitlesPayloadOrder(t *testing.T) {
	got := radarrAlternateTitles([]arr.AlternateTitle{
		{SourceType: "tmdb", Title: "Zielony Ogr"},
		{SourceType: "user", Title: " "},
		{SourceType: "tmdb", Title: "Shrek"},
		{SourceType: "indexer", Title: "Zielony Ogr"},
	})
	want := []store.LibraryTitle{
		{Language: "", Title: "Zielony Ogr", Source: store.LibraryTitleRadarrAlternate},
		{Language: "", Title: "Shrek", Source: store.LibraryTitleRadarrAlternate},
	}
	if !slices.Equal(got, want) {
		t.Errorf("radarrAlternateTitles = %+v, want %+v", got, want)
	}
}

// TestPollerMirrorsSonarrTranslationsToEveryEpisode pins the Sonarr side: each
// series translation is copied onto every episode row of that series, normalised
// to ISO 639-1 (unknown language keeps the title with empty language), with
// blank titles and duplicates dropped.
func TestPollerMirrorsSonarrTranslationsToEveryEpisode(t *testing.T) {
	r := languageRig(t, "sonarr")
	src := &fakeSonarrLang{
		series: []arr.Series{{
			ID: 3, Title: "The Expanse", Year: 2015,
			OriginalLanguage: arr.Language{ID: 2, Name: "English"},
			Translations: []arr.Translation{
				{Language: arr.Language{ID: 1, Name: "Polish"}, Title: "Ekspansja"},
				{Language: arr.Language{ID: 2, Name: "German"}, Title: "Die Ausdehnung"},
				{Language: arr.Language{ID: 9, Name: "Klingon"}, Title: "Klingon Title"},
				{Language: arr.Language{ID: 3, Name: "Polish"}, Title: "  "},
				{Language: arr.Language{ID: 1, Name: "Polish"}, Title: "Ekspansja"},
			},
		}},
		episodes: map[int][]arr.Episode{3: {
			{ID: 42, SeriesID: 3, SeasonNumber: 1, EpisodeNumber: 1, Title: "Dulcinea", HasFile: true,
				EpisodeFile: &arr.MediaFile{Path: "/media/tv/The Expanse/S01E01.mkv"}},
			{ID: 44, SeriesID: 3, SeasonNumber: 1, EpisodeNumber: 2, Title: "The Big Empty", HasFile: true,
				EpisodeFile: &arr.MediaFile{Path: "/media/tv/The Expanse/S01E02.mkv"}},
		}},
	}
	p := sonarrLanguagePoller(t, r, src)
	if _, err := p.Sync(context.Background()); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	want := []store.LibraryTitle{
		{Language: "", Title: "The Expanse", Source: store.LibraryTitlePrimary},
		{Language: "", Title: "Klingon Title", Source: store.LibraryTitleSonarrTranslation},
		{Language: "de", Title: "Die Ausdehnung", Source: store.LibraryTitleSonarrTranslation},
		{Language: "pl", Title: "Ekspansja", Source: store.LibraryTitleSonarrTranslation},
	}
	for _, episodeID := range []int64{42, 44} {
		if got := readTitles(t, r.store, "episode", episodeID); !slices.Equal(got, want) {
			t.Errorf("episode %d titles = %+v, want %+v", episodeID, got, want)
		}
	}
}

// TestSonarrSeriesTranslationsMapping pins the poller mapping directly: payload
// order, ISO 639-1 language normalisation and blank/duplicate dropping.
func TestSonarrSeriesTranslationsMapping(t *testing.T) {
	got := sonarrSeriesTranslations([]arr.Translation{
		{Language: arr.Language{ID: 2, Name: "German"}, Title: "Die Ausdehnung"},
		{Language: arr.Language{ID: 1, Name: "Polish"}, Title: "Ekspansja"},
		{Language: arr.Language{ID: 3, Name: "Unknown"}, Title: " "},
		{Language: arr.Language{ID: 4, Name: "Klingon"}, Title: "Ohne Sprache"},
		{Language: arr.Language{ID: 1, Name: "Polish"}, Title: "Ekspansja"},
	})
	want := []store.LibraryTitle{
		{Language: "de", Title: "Die Ausdehnung", Source: store.LibraryTitleSonarrTranslation},
		{Language: "pl", Title: "Ekspansja", Source: store.LibraryTitleSonarrTranslation},
		{Language: "", Title: "Ohne Sprache", Source: store.LibraryTitleSonarrTranslation},
	}
	if !slices.Equal(got, want) {
		t.Errorf("sonarrSeriesTranslations = %+v, want %+v", got, want)
	}
}

// TestPollerReplacesChangedTranslationsOnResync pins that a changed translation
// set replaces the previous titles rather than merging with them.
func TestPollerReplacesChangedTranslationsOnResync(t *testing.T) {
	r := languageRig(t, "radarr")
	src := &fakeRadarr{movies: []arr.Movie{{
		ID: 7, Title: "Shrek", Year: 2001, HasFile: true,
		OriginalLanguage: arr.Language{ID: 1, Name: "English"},
		AlternateTitles: []arr.AlternateTitle{
			{SourceType: "tmdb", Title: "Shrek"},
			{SourceType: "user", Title: "Zielony Ogr"},
		},
		MovieFile: &arr.MediaFile{Path: "/media/movies/Shrek/Shrek.mkv"},
	}}}
	p := radarrLanguagePoller(t, r, src)
	if _, err := p.Sync(context.Background()); err != nil {
		t.Fatalf("first Sync: %v", err)
	}

	src.movies = []arr.Movie{{
		ID: 7, Title: "Shrek", Year: 2001, HasFile: true,
		OriginalLanguage: arr.Language{ID: 1, Name: "English"},
		AlternateTitles: []arr.AlternateTitle{
			{SourceType: "tmdb", Title: "Leśny Ogr"},
		},
		MovieFile: &arr.MediaFile{Path: "/media/movies/Shrek/Shrek.mkv"},
	}}
	stats, err := p.Sync(context.Background())
	if err != nil {
		t.Fatalf("second Sync: %v", err)
	}
	if stats.Updated != 1 {
		t.Errorf("re-sync stats = %+v, want the movie row updated", stats)
	}
	want := []store.LibraryTitle{
		{Language: "", Title: "Shrek", Source: store.LibraryTitlePrimary},
		{Language: "", Title: "Leśny Ogr", Source: store.LibraryTitleRadarrAlternate},
	}
	if got := readTitles(t, r.store, "movie", 7); !slices.Equal(got, want) {
		t.Errorf("movie titles after re-sync = %+v, want %+v", got, want)
	}
}
