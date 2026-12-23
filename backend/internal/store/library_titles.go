package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Title variant sources, matching the CHECK constraint on arr_library_titles.
const (
	LibraryTitlePrimary           = "primary"
	LibraryTitleOriginal          = "original"
	LibraryTitleSonarrTranslation = "sonarr_translation"
	LibraryTitleRadarrAlternate   = "radarr_alternate"
)

// LibraryTitle is one mirrored translation or alternate title supplied by
// arrsync. Source is LibraryTitleSonarrTranslation or LibraryTitleRadarrAlternate.
type LibraryTitle struct {
	Language string // normalised ISO 639-1 for Sonarr; "" for Radarr
	Title    string
	Source   string
}

// LibraryTitleMatch is one cache row offered by a title match, plus the title
// variant that matched it.
type LibraryTitleMatch struct {
	LibraryCandidate
	MatchedTitle    string
	MatchedLanguage string
	MatchedSource   string
}

// latinFoldTable folds lowercased Latin diacritics to base-letter sequences.
// It is deliberately a closed pure-Go table: scripts outside it keep their
// lowercased spelling, and no dependency is added for transliteration.
var latinFoldTable = map[rune]string{
	// Latin-1 Supplement.
	'à': "a", 'á': "a", 'â': "a", 'ã': "a", 'ä': "a", 'å': "a",
	'æ': "ae",
	'ç': "c",
	'è': "e", 'é': "e", 'ê': "e", 'ë': "e",
	'ì': "i", 'í': "i", 'î': "i", 'ï': "i",
	'ð': "d",
	'ñ': "n",
	'ò': "o", 'ó': "o", 'ô': "o", 'õ': "o", 'ö': "o", 'ø': "o",
	'ù': "u", 'ú': "u", 'û': "u", 'ü': "u",
	'ý': "y", 'ÿ': "y",
	'þ': "th",
	'ß': "ss",
	// Latin Extended-A.
	'ā': "a", 'ă': "a", 'ą': "a",
	'ć': "c", 'ĉ': "c", 'ċ': "c", 'č': "c",
	'ď': "d", 'đ': "d",
	'ē': "e", 'ĕ': "e", 'ė': "e", 'ę': "e", 'ě': "e",
	'ĝ': "g", 'ğ': "g", 'ġ': "g", 'ģ': "g",
	'ĥ': "h", 'ħ': "h",
	'ĩ': "i", 'ī': "i", 'ĭ': "i", 'į': "i", 'ı': "i",
	'ĳ': "ij",
	'ĵ': "j",
	'ķ': "k", 'ĸ': "k",
	'ĺ': "l", 'ļ': "l", 'ľ': "l", 'ŀ': "l", 'ł': "l",
	'ń': "n", 'ņ': "n", 'ň': "n", 'ŉ': "n", 'ŋ': "n",
	'ō': "o", 'ŏ': "o", 'ő': "o",
	'œ': "oe",
	'ŕ': "r", 'ŗ': "r", 'ř': "r",
	'ś': "s", 'ŝ': "s", 'ş': "s", 'š': "s", 'ſ': "s",
	'ţ': "t", 'ť': "t", 'ŧ': "t",
	'ũ': "u", 'ū': "u", 'ŭ': "u", 'ů': "u", 'ű': "u", 'ų': "u",
	'ŵ': "w",
	'ŷ': "y",
	'ź': "z", 'ż': "z", 'ž': "z",
	// Latin Extended-B: common Central/Eastern European letters.
	'ș': "s", 'ț': "t",
	'ǎ': "a", 'ǐ': "i", 'ǒ': "o", 'ǔ': "u",
	'ǫ': "o",
}

// NormaliseTitle lowercases, collapses whitespace runs to one space, strips
// Unicode combining marks and folds Latin diacritics through a closed table.
// It deliberately does not strip punctuation: "Kraina Lodu: The Series" stays
// distinct from "Kraina Lodu". The ranking (queue.normaliseTitle), the stored
// arr_library_titles.normalised_title and the exact-match predicate all call
// this one implementation so they cannot disagree about equality.
func NormaliseTitle(title string) string {
	var b strings.Builder
	b.Grow(len(title))
	for _, r := range title {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		r = unicode.ToLower(r)
		if folded, ok := latinFoldTable[r]; ok {
			b.WriteString(folded)
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// libraryTitleSourceRank is the deterministic precedence of title variants:
// primary > original > sonarr_translation > radarr_alternate.
func libraryTitleSourceRank(source string) int {
	switch source {
	case LibraryTitlePrimary:
		return 0
	case LibraryTitleOriginal:
		return 1
	case LibraryTitleSonarrTranslation:
		return 2
	case LibraryTitleRadarrAlternate:
		return 3
	default:
		return 4
	}
}

// canonicalLibraryTitles trims and canonicalises the sync-supplied variants:
// title trimmed, language lowercased/trimmed, empty titles dropped, duplicates
// deduped, sorted deterministically by precedence then language and title.
func canonicalLibraryTitles(titles []LibraryTitle) []LibraryTitle {
	if len(titles) == 0 {
		return []LibraryTitle{}
	}
	seen := make(map[LibraryTitle]struct{}, len(titles))
	out := make([]LibraryTitle, 0, len(titles))
	for _, t := range titles {
		t.Title = strings.TrimSpace(t.Title)
		t.Language = strings.ToLower(strings.TrimSpace(t.Language))
		if t.Title == "" {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		ri, rj := libraryTitleSourceRank(out[i].Source), libraryTitleSourceRank(out[j].Source)
		if ri != rj {
			return ri < rj
		}
		if out[i].Language != out[j].Language {
			return out[i].Language < out[j].Language
		}
		return out[i].Title < out[j].Title
	})
	return out
}

// libraryTitleEntries derives the full stored entry set for one cache item:
// primary, original (when non-empty and normalised-different from primary), and
// the supplied translation/alternate variants.
func libraryTitleEntries(item LibraryCacheItem) []LibraryTitle {
	entries := make([]LibraryTitle, 0, len(item.Titles)+2)
	entries = append(entries, LibraryTitle{
		Language: "",
		Title:    item.Title,
		Source:   LibraryTitlePrimary,
	})
	if original := strings.TrimSpace(item.OriginalTitle); original != "" &&
		NormaliseTitle(original) != NormaliseTitle(item.Title) {
		entries = append(entries, LibraryTitle{
			Language: "",
			Title:    original,
			Source:   LibraryTitleOriginal,
		})
	}
	entries = append(entries, item.Titles...)
	return canonicalLibraryTitles(entries)
}

// replaceLibraryTitles rewrites all title rows of one cache row inside the
// caller's transaction. Unchanged cache rows never call it.
func replaceLibraryTitles(ctx context.Context, tx *sql.Tx, cacheID int64, entries []LibraryTitle) error {
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM arr_library_titles WHERE library_cache_id = ?`, cacheID); err != nil {
		return fmt.Errorf("store: replace library titles for cache row %d: %w", cacheID, err)
	}
	for _, entry := range entries {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO arr_library_titles
			 (library_cache_id, language, title, normalised_title, source)
			 VALUES (?, ?, ?, ?, ?)`,
			cacheID, entry.Language, entry.Title, NormaliseTitle(entry.Title), entry.Source); err != nil {
			return fmt.Errorf("store: insert library title %q for cache row %d: %w",
				entry.Title, cacheID, err)
		}
	}
	return nil
}

// storedLibraryTitle is one arr_library_titles row as stored, including the
// persisted normalised_title so a sync pass can detect the stale lower(trim)
// backfill migration 0025 wrote for pre-existing primary/original rows.
type storedLibraryTitle struct {
	LibraryTitle
	Normalised string
}

// syncTitlesFromStored projects the stored rows onto the arrsync-supplied
// LibraryCacheItem.Titles: only translations and alternate titles, canonical
// form. Primary/original children are judged against libraryTitleEntries.
func syncTitlesFromStored(stored []storedLibraryTitle) []LibraryTitle {
	titles := make([]LibraryTitle, 0, len(stored))
	for _, row := range stored {
		switch row.Source {
		case LibraryTitleSonarrTranslation, LibraryTitleRadarrAlternate:
			titles = append(titles, row.LibraryTitle)
		}
	}
	return canonicalLibraryTitles(titles)
}

// libraryTitlesEqual compares the sync-supplied variants and whether the stored
// arr_library_titles rows are already the canonical result of
// libraryTitleEntries: same (source, language, title) set and each
// normalised_title equal to NormaliseTitle(title). A row with no child rows is
// equal only when the item derives no entries at all, so a live sync/update
// repairs a childless cache row with the children the writer would create; a
// stale 0025 backfill or partial child set makes this false for the same
// rewrite.
func libraryTitlesEqual(row libraryCacheRow, item LibraryCacheItem) bool {
	if !slices.Equal(canonicalLibraryTitles(row.Titles), canonicalLibraryTitles(item.Titles)) {
		return false
	}
	if len(row.storedTitles) == 0 {
		return len(libraryTitleEntries(item)) == 0
	}
	return storedTitlesMatchEntries(row.storedTitles, libraryTitleEntries(item))
}

// storedTitlesMatchEntries reports whether the stored arr_library_titles rows
// are exactly the canonical "DELETE + INSERT" result of libraryTitleEntries.
func storedTitlesMatchEntries(stored []storedLibraryTitle, want []LibraryTitle) bool {
	if len(stored) != len(want) {
		return false
	}
	type titleKey struct {
		source   string
		language string
		title    string
	}
	seen := make(map[titleKey]string, len(stored))
	for _, row := range stored {
		key := titleKey{source: row.Source, language: row.Language, title: row.Title}
		if _, dup := seen[key]; dup {
			return false
		}
		seen[key] = row.Normalised
	}
	for _, entry := range want {
		key := titleKey{source: entry.Source, language: entry.Language, title: entry.Title}
		normalised, ok := seen[key]
		if !ok || normalised != NormaliseTitle(entry.Title) {
			return false
		}
		delete(seen, key)
	}
	return len(seen) == 0
}

// libraryTitlesByInstance loads every stored title row of one instance's cache
// rows, primary/original included so stale migration backfills can be detected.
func (s *Store) libraryTitlesByInstance(ctx context.Context, instanceID int64) (map[int64][]storedLibraryTitle, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT t.library_cache_id, t.language, t.title, t.normalised_title, t.source
		 FROM arr_library_titles t
		 JOIN arr_library_cache c ON c.id = t.library_cache_id
		 WHERE c.arr_instance_id = ?
		 ORDER BY t.library_cache_id, t.id`, instanceID)
	if err != nil {
		return nil, fmt.Errorf("store: read library titles for instance %d: %w", instanceID, err)
	}
	defer rows.Close()

	out := make(map[int64][]storedLibraryTitle)
	for rows.Next() {
		var (
			cacheID int64
			title   storedLibraryTitle
		)
		if err := rows.Scan(&cacheID, &title.Language, &title.Title, &title.Normalised, &title.Source); err != nil {
			return nil, fmt.Errorf("store: scan library title: %w", err)
		}
		out[cacheID] = append(out[cacheID], title)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate library titles: %w", err)
	}
	return out, nil
}

// libraryTitlesByCacheID loads every stored title row of one cache row.
func (s *Store) libraryTitlesByCacheID(ctx context.Context, cacheID int64) ([]storedLibraryTitle, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT language, title, normalised_title, source
		 FROM arr_library_titles
		 WHERE library_cache_id = ?
		 ORDER BY id`, cacheID)
	if err != nil {
		return nil, fmt.Errorf("store: read library titles for cache row %d: %w", cacheID, err)
	}
	defer rows.Close()

	titles := []storedLibraryTitle{}
	for rows.Next() {
		var title storedLibraryTitle
		if err := rows.Scan(&title.Language, &title.Title, &title.Normalised, &title.Source); err != nil {
			return nil, fmt.Errorf("store: scan library title for cache row %d: %w", cacheID, err)
		}
		titles = append(titles, title)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate library titles for cache row %d: %w", cacheID, err)
	}
	return titles, nil
}

// exactCoordinatePredicate renders the coordinate, instance and enabled
// predicate shared by ExactTitleMatches' cache-row and variant queries. It
// refers to arr_library_cache without an alias so libraryInstanceEnabledSQL
// applies unchanged.
func exactCoordinatePredicate(instanceID int64, mediaType string, year, season, episode int) (string, []any) {
	if mediaType == "movie" {
		return `media_type = ? AND year = ?
		  AND (? = 0 OR arr_instance_id = ?) AND ` + libraryInstanceEnabledSQL,
			[]any{mediaType, year, instanceID, instanceID}
	}
	return `media_type = ? AND season_number = ? AND episode_number = ?
	  AND (? = 0 OR arr_instance_id = ?) AND ` + libraryInstanceEnabledSQL,
		[]any{mediaType, season, episode, instanceID, instanceID}
}

// exactTitleCandidateColumns is libraryCandidateColumns plus the cache row's
// original_title, needed to synthesize the original variant on legacy rows
// without child rows.
const exactTitleCandidateColumns = libraryCandidateColumns + `,
	       COALESCE(original_title, '')`

// exactTitleCandidate is one coordinate candidate plus its original title.
type exactTitleCandidate struct {
	item          libraryCandidateRow
	originalTitle string
}

func scanExactTitleCandidate(row rowScanner) (exactTitleCandidate, error) {
	var out exactTitleCandidate
	if err := row.Scan(&out.item.ID, &out.item.Title, &out.item.Year, &out.item.MediaType,
		&out.item.ExternalItemID, &out.item.TMDBID, &out.item.TVDBID, &out.item.IMDBID,
		&out.item.seasonNumber, &out.item.episodeNumber, &out.originalTitle); err != nil {
		return exactTitleCandidate{}, fmt.Errorf("store: scan exact title candidate: %w", err)
	}
	applyCandidateCoordinates(&out.item)
	return out, nil
}

// ExactTitleMatches returns the cache rows whose mirrored title variants match
// one parsed release at its coordinate — the translation-aware exact rung.
//
// mediaType must be "movie" or "episode"; movie requires a positive parsed year
// and matches only rows of that year, episode requires a usable coordinate
// (season > 0 || episode > 0) and matches the row's season/episode. Instance
// narrowing and enabled-instance filtering match the other library reads.
//
// A row's variants are its arr_library_titles children plus synthesized
// primary/original from the cache row itself, deduped to one match per row by
// precedence primary > original > sonarr_translation (language, title asc) >
// radarr_alternate. Primary/original matches keep the existing year rule; a
// translation-only match set is narrowed by the parsed year only when exactly
// one candidate has that year. Results are ordered by cache row id and are
// deliberately uncapped.
func (s *Store) ExactTitleMatches(ctx context.Context, instanceID int64,
	mediaType, title string, year, season, episode int) ([]LibraryTitleMatch, error) {
	want := NormaliseTitle(title)
	if want == "" {
		return []LibraryTitleMatch{}, nil
	}
	switch mediaType {
	case "movie":
		if year <= 0 {
			return []LibraryTitleMatch{}, nil
		}
	case "episode":
		if season <= 0 && episode <= 0 {
			return []LibraryTitleMatch{}, nil
		}
	default:
		return []LibraryTitleMatch{}, nil
	}

	predicate, args := exactCoordinatePredicate(instanceID, mediaType, year, season, episode)
	rows, err := s.DB.QueryContext(ctx,
		`SELECT `+exactTitleCandidateColumns+`
		 FROM arr_library_cache
		 WHERE `+predicate+`
		 ORDER BY id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: exact title matches: %w", err)
	}
	candidates := []exactTitleCandidate{}
	for rows.Next() {
		candidate, err := scanExactTitleCandidate(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return nil, fmt.Errorf("store: iterate exact title candidates: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("store: close exact title candidates: %w", err)
	}
	if len(candidates) == 0 {
		return []LibraryTitleMatch{}, nil
	}

	variants, err := s.libraryTitleVariantsForCoordinate(ctx, predicate, args)
	if err != nil {
		return nil, err
	}

	var (
		direct       []LibraryTitleMatch
		translations []struct {
			match LibraryTitleMatch
			year  int
		}
	)
	for _, candidate := range candidates {
		loaded := variants[candidate.item.ID]
		all := make([]LibraryTitle, 0, len(loaded)+2)
		all = append(all, loaded...)
		all = append(all, LibraryTitle{
			Language: "",
			Title:    candidate.item.Title,
			Source:   LibraryTitlePrimary,
		})
		if original := strings.TrimSpace(candidate.originalTitle); original != "" &&
			NormaliseTitle(original) != NormaliseTitle(candidate.item.Title) {
			all = append(all, LibraryTitle{
				Language: "",
				Title:    original,
				Source:   LibraryTitleOriginal,
			})
		}
		all = canonicalLibraryTitles(all)

		var chosen *LibraryTitle
		for i := range all {
			if NormaliseTitle(all[i].Title) == want {
				chosen = &all[i]
				break
			}
		}
		if chosen == nil {
			continue
		}
		match := LibraryTitleMatch{
			LibraryCandidate: candidate.item.LibraryCandidate,
			MatchedTitle:     chosen.Title,
			MatchedLanguage:  chosen.Language,
			MatchedSource:    chosen.Source,
		}
		switch chosen.Source {
		case LibraryTitlePrimary, LibraryTitleOriginal:
			if !exactIdentity(candidate.item.MediaType, candidate.item.Year,
				candidate.item.seasonNumber, candidate.item.episodeNumber,
				year, season, episode) {
				continue
			}
			direct = append(direct, match)
		case LibraryTitleSonarrTranslation, LibraryTitleRadarrAlternate:
			translations = append(translations, struct {
				match LibraryTitleMatch
				year  int
			}{match: match, year: candidate.item.Year})
		}
	}

	selected := direct
	translationMatches := make([]LibraryTitleMatch, 0, len(translations))
	if len(translations) == 1 {
		translationMatches = append(translationMatches, translations[0].match)
	} else if len(translations) > 1 {
		if year > 0 {
			var yearMatches []LibraryTitleMatch
			for _, candidate := range translations {
				if candidate.year == year {
					yearMatches = append(yearMatches, candidate.match)
				}
			}
			if len(yearMatches) == 1 {
				translationMatches = yearMatches
			} else {
				for _, candidate := range translations {
					translationMatches = append(translationMatches, candidate.match)
				}
			}
		} else {
			for _, candidate := range translations {
				translationMatches = append(translationMatches, candidate.match)
			}
		}
	}
	selected = append(selected, translationMatches...)
	sort.Slice(selected, func(i, j int) bool { return selected[i].ID < selected[j].ID })
	if selected == nil {
		selected = []LibraryTitleMatch{}
	}
	return selected, nil
}

// libraryTitleVariantsForCoordinate loads every arr_library_titles row of the
// cache rows selected by the exact-coordinate predicate. The query repeats the
// predicate so it needs no id list and uses the same enabled/instance scope.
func (s *Store) libraryTitleVariantsForCoordinate(ctx context.Context, predicate string, args []any) (map[int64][]LibraryTitle, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT arr_library_titles.library_cache_id, arr_library_titles.language,
		        arr_library_titles.title, arr_library_titles.source
		 FROM arr_library_titles
		 JOIN arr_library_cache ON arr_library_cache.id = arr_library_titles.library_cache_id
		 WHERE `+predicate+`
		 ORDER BY arr_library_titles.library_cache_id, arr_library_titles.id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: read exact title variants: %w", err)
	}
	defer rows.Close()

	out := make(map[int64][]LibraryTitle)
	for rows.Next() {
		var (
			cacheID int64
			title   LibraryTitle
		)
		if err := rows.Scan(&cacheID, &title.Language, &title.Title, &title.Source); err != nil {
			return nil, fmt.Errorf("store: scan exact title variant: %w", err)
		}
		out[cacheID] = append(out[cacheID], title)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate exact title variants: %w", err)
	}
	return out, nil
}

// IdentifyTitleMatches returns cache rows whose stored normalised title index
// matches a title, for the identify route. mediaType narrows to one kind when
// non-empty; instanceID narrows to one instance when nonzero; disabled
// instances are excluded. For episodes with a usable parse coordinate
// (season > 0 || episode > 0) the query narrows to that coordinate. Without one
// the read is capped at IdentifyPoolLimit distinct cache rows.
//
// Results are ordered by source precedence, title, year, cache id, and deduped
// to one match per cache row (the highest-precedence variant).
func (s *Store) IdentifyTitleMatches(ctx context.Context, instanceID int64,
	mediaType, title string, season, episode int) ([]LibraryTitleMatch, error) {
	want := NormaliseTitle(title)
	if want == "" {
		return []LibraryTitleMatch{}, nil
	}

	query := `SELECT c.id, c.title, COALESCE(c.year, 0), c.media_type, c.external_item_id,
	                 COALESCE(c.tmdb_id, 0), COALESCE(c.tvdb_id, 0), COALESCE(c.imdb_id, ''),
	                 c.season_number, c.episode_number,
	                 t.language, t.title, t.source
	          FROM arr_library_titles t
	          JOIN arr_library_cache c ON c.id = t.library_cache_id
	          WHERE t.normalised_title = ?
	            AND (? = '' OR c.media_type = ?)
	            AND (? = 0 OR c.arr_instance_id = ?)
	            AND EXISTS (SELECT 1 FROM arr_instances ie
	                        WHERE ie.id = c.arr_instance_id AND ie.enabled = 1)`
	args := []any{want, mediaType, mediaType, instanceID, instanceID}
	useCoordinate := mediaType == "episode" && (season > 0 || episode > 0)
	if useCoordinate {
		query += ` AND c.season_number = ? AND c.episode_number = ?`
		args = append(args, season, episode)
	}
	query += ` ORDER BY CASE t.source
	                     WHEN 'primary' THEN 0
	                     WHEN 'original' THEN 1
	                     WHEN 'sonarr_translation' THEN 2
	                     WHEN 'radarr_alternate' THEN 3
	                     ELSE 4 END,
	                   t.title, COALESCE(c.year, 0), c.id, t.language, t.id`

	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("store: identify title matches: %w", err)
	}
	defer rows.Close()

	out := []LibraryTitleMatch{}
	seen := make(map[int64]struct{})
	for rows.Next() {
		var (
			match                          LibraryTitleMatch
			seasonNumber, episodeNumber    sql.NullInt64
			language, matchedTitle, source string
		)
		if err := rows.Scan(&match.ID, &match.Title, &match.Year, &match.MediaType,
			&match.ExternalItemID, &match.TMDBID, &match.TVDBID, &match.IMDBID,
			&seasonNumber, &episodeNumber,
			&language, &matchedTitle, &source); err != nil {
			return nil, fmt.Errorf("store: scan identify title match: %w", err)
		}
		if seasonNumber.Valid {
			v := int(seasonNumber.Int64)
			match.SeasonNumber = &v
		}
		if episodeNumber.Valid {
			v := int(episodeNumber.Int64)
			match.EpisodeNumber = &v
		}
		if _, dup := seen[match.ID]; dup {
			continue
		}
		if !useCoordinate && len(seen) >= IdentifyPoolLimit {
			break
		}
		seen[match.ID] = struct{}{}
		match.MatchedTitle = matchedTitle
		match.MatchedLanguage = language
		match.MatchedSource = source
		out = append(out, match)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate identify title matches: %w", err)
	}
	return out, nil
}
