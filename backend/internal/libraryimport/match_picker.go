package libraryimport

import (
	"net/http"
	"strconv"

	"github.com/Subject412/dubarr/backend/internal/store"
)

// matchSeasonItem is one season row of the mirror-only season picker.
type matchSeasonItem struct {
	SeasonNumber int `json:"season_number"`
	EpisodeCount int `json:"episode_count"`
}

type matchSeasonsResponse struct {
	Items []matchSeasonItem `json:"items"`
}

// matchEpisodeItem is one episode row of the mirror-only episode picker. AirDate
// is empty when the mirror has none; the UI renders that as a dash.
type matchEpisodeItem struct {
	LibraryCacheID int64  `json:"library_cache_id"`
	SeriesID       int64  `json:"series_id"`
	SeasonNumber   int    `json:"season_number"`
	EpisodeNumber  int    `json:"episode_number"`
	Title          string `json:"title"`
	AirDate        string `json:"air_date"`
}

type matchEpisodesResponse struct {
	Items []matchEpisodeItem `json:"items"`
}

// handleSearchMatchTitles serves the mirror-only title picker:
// GET /api/library-import/search-titles?q=<text>. A blank query lists the first
// page in the same deterministic order; disabled arr instances are excluded by
// the store read and no arr network call is made.
func (s *Service) handleSearchMatchTitles(w http.ResponseWriter, r *http.Request) {
	if s.store == nil || s.store.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "queue store is not configured")
		return
	}
	items, err := s.store.SearchMatchTitles(r.Context(), r.URL.Query().Get("q"), store.MatchTitleSearchLimit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not search the library")
		return
	}
	if items == nil {
		items = []store.MatchTitleItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleMatchSeriesSeasons serves the mirror-only season picker:
// GET /api/library-import/series/{series_id}/seasons. Every mirrored episode
// counts, unmonitored included, and seasons are ordered numerically ascending.
func (s *Service) handleMatchSeriesSeasons(w http.ResponseWriter, r *http.Request) {
	if s.store == nil || s.store.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "queue store is not configured")
		return
	}
	seriesID, err := strconv.ParseInt(r.PathValue("series_id"), 10, 64)
	if err != nil || seriesID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid series id")
		return
	}
	seasons, err := s.store.SeasonsForSeries(r.Context(), seriesID, store.HierarchyFilter{IncludeUnmonitored: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the series seasons")
		return
	}
	items := make([]matchSeasonItem, 0, len(seasons))
	for _, season := range seasons {
		items = append(items, matchSeasonItem{
			SeasonNumber: season.SeasonNumber,
			EpisodeCount: season.EpisodeCount,
		})
	}
	writeJSON(w, http.StatusOK, matchSeasonsResponse{Items: items})
}

// handleMatchSeasonEpisodes serves the mirror-only episode picker:
// GET /api/library-import/series/{series_id}/seasons/{season}/episodes.
// Unmonitored episodes are included and each row exposes its air date.
func (s *Service) handleMatchSeasonEpisodes(w http.ResponseWriter, r *http.Request) {
	if s.store == nil || s.store.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "queue store is not configured")
		return
	}
	seriesID, err := strconv.ParseInt(r.PathValue("series_id"), 10, 64)
	if err != nil || seriesID <= 0 {
		writeError(w, http.StatusBadRequest, "invalid series id")
		return
	}
	season, err := strconv.Atoi(r.PathValue("season"))
	if err != nil || season < 0 {
		writeError(w, http.StatusBadRequest, "invalid season number")
		return
	}
	episodes, err := s.store.EpisodesForSeason(r.Context(), seriesID, season, store.HierarchyFilter{IncludeUnmonitored: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read the season episodes")
		return
	}
	items := make([]matchEpisodeItem, 0, len(episodes))
	for _, episode := range episodes {
		items = append(items, matchEpisodeItem{
			LibraryCacheID: episode.ID,
			SeriesID:       episode.SeriesID,
			SeasonNumber:   episode.SeasonNumber,
			EpisodeNumber:  episode.EpisodeNumber,
			Title:          episode.EpisodeTitle,
			AirDate:        episode.AirDate,
		})
	}
	writeJSON(w, http.StatusOK, matchEpisodesResponse{Items: items})
}
