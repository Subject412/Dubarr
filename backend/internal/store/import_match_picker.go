package store

import (
	"context"
	"fmt"
	"strings"
)

// MatchTitleSearchLimit caps the mirror-only title picker
// (GET /api/library-import/search-titles).
const MatchTitleSearchLimit = 50

// MatchTitleItem is one picker result read from the arr mirror: a movie cache
// row or a distinct Sonarr series aggregated from its episode rows. A series
// carries the representative episode cache row's id (MIN(id)); it is transport
// only, never stored as the match target.
type MatchTitleItem struct {
	LibraryCacheID int64  `json:"library_cache_id"`
	MediaType      string `json:"media_type"`
	SeriesID       int64  `json:"series_id"`
	Title          string `json:"title"`
	Year           int    `json:"year"`
	TVDBID         int64  `json:"tvdb_id"`
	IMDBID         string `json:"imdb_id"`
}

// SearchMatchTitles returns up to limit picker titles whose title or
// original_title contains q, case-insensitively. A blank q is allowed and
// lists the first limit items in the same order. Movies contribute one item
// per movie row; series contribute one item per distinct series_id over
// episode rows, using MIN(id) as the representative library_cache_id. Rows of
// disabled arr instances are excluded, like every other library read. The
// merged result is ordered by lower(title), year, media_type and id, and the
// limit is applied once over that single order.
func (s *Store) SearchMatchTitles(ctx context.Context, q string, limit int) ([]MatchTitleItem, error) {
	if limit <= 0 || limit > MatchTitleSearchLimit {
		limit = MatchTitleSearchLimit
	}
	term := strings.TrimSpace(q)
	likeClause := ""
	var likeArgs []any
	if term != "" {
		pattern := likeContainsPattern(term)
		likeClause = ` AND (title LIKE ?` + likeEscapeSQL +
			` OR COALESCE(original_title, '') LIKE ?` + likeEscapeSQL + `)`
		likeArgs = append(likeArgs, pattern, pattern)
	}

	args := make([]any, 0, len(likeArgs)*2+1)
	args = append(args, likeArgs...)
	args = append(args, likeArgs...)
	args = append(args, limit)

	rows, err := s.DB.QueryContext(ctx, `
		SELECT library_cache_id, media_type, series_id, title, year, tvdb_id, imdb_id
		FROM (
			SELECT id AS library_cache_id, 'movie' AS media_type, 0 AS series_id,
			       title AS title, COALESCE(year, 0) AS year, 0 AS tvdb_id,
			       COALESCE(imdb_id, '') AS imdb_id
			FROM arr_library_cache
			WHERE media_type = 'movie'
			  AND `+libraryInstanceEnabledSQL+likeClause+`
			UNION ALL
			SELECT MIN(id), 'series', series_id, MIN(title), COALESCE(MIN(year), 0),
			       COALESCE(MIN(tvdb_id), 0), COALESCE(MIN(imdb_id), '')
			FROM arr_library_cache
			WHERE media_type = 'episode'
			  AND series_id IS NOT NULL AND series_id > 0
			  AND `+libraryInstanceEnabledSQL+likeClause+`
			GROUP BY series_id
		)
		ORDER BY title COLLATE `+unicodeNoCaseCollation+`, year, media_type, library_cache_id
		LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: search match titles: %w", err)
	}
	defer rows.Close()

	out := []MatchTitleItem{}
	for rows.Next() {
		var item MatchTitleItem
		if err := rows.Scan(&item.LibraryCacheID, &item.MediaType, &item.SeriesID,
			&item.Title, &item.Year, &item.TVDBID, &item.IMDBID); err != nil {
			return nil, fmt.Errorf("store: scan match title: %w", err)
		}
		item.IMDBID = strings.TrimSpace(item.IMDBID)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate match titles: %w", err)
	}
	return out, nil
}

// SeriesMeta is the mirror's display metadata for one Sonarr series, read by
// SeriesMetaByIDs to hydrate a pinned manual series assignment.
type SeriesMeta struct {
	Title string `json:"title"`
	Year  int    `json:"year"`
}

// SeriesMetaByIDs returns title/year for the given Sonarr series ids in one
// batched read over enabled instances only. Unknown or disabled series are
// absent from the map; the caller falls back to other display fields.
func (s *Store) SeriesMetaByIDs(ctx context.Context, ids []int64) (map[int64]SeriesMeta, error) {
	out := map[int64]SeriesMeta{}
	unique := uniqueIDs(ids)
	args := make([]any, 0, len(unique))
	for _, id := range unique {
		if id > 0 {
			args = append(args, id)
		}
	}
	if len(args) == 0 {
		return out, nil
	}
	rows, err := s.DB.QueryContext(ctx, `
		SELECT series_id, MIN(title), COALESCE(MIN(year), 0)
		FROM arr_library_cache
		WHERE media_type = 'episode'
		  AND series_id IS NOT NULL
		  AND series_id IN (`+placeholders(len(args))+`)
		  AND `+libraryInstanceEnabledSQL+`
		GROUP BY series_id`, args...)
	if err != nil {
		return nil, fmt.Errorf("store: read series metadata: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			seriesID int64
			meta     SeriesMeta
		)
		if err := rows.Scan(&seriesID, &meta.Title, &meta.Year); err != nil {
			return nil, fmt.Errorf("store: scan series metadata: %w", err)
		}
		out[seriesID] = meta
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate series metadata: %w", err)
	}
	return out, nil
}
