// Sonarr history fixtures and the {base}/history route. Kept beside arrmock.go
// so the base fake stays readable; both files build the same package.
package arrmock

import (
	"net/http"
	"sort"
	"strconv"
)

// HistoryRecord is a Sonarr /api/v5/history record element. Zero-valued
// optional fields are omitted so tests can exercise a sparse wire record.
type HistoryRecord struct {
	ID        int64  `json:"id"`
	Date      string `json:"date,omitempty"`
	EventType string `json:"eventType,omitempty"`
	SeriesID  int    `json:"seriesId,omitempty"`
	EpisodeID int    `json:"episodeId,omitempty"`
}

type historyPage struct {
	Page         int             `json:"page"`
	PageSize     int             `json:"pageSize"`
	TotalRecords int             `json:"totalRecords"`
	Records      []HistoryRecord `json:"records"`
}

// serveHistory answers GET {base}/history with paged fixture records sorted by
// id descending, matching Sonarr's newest-first date order. page/pageSize
// default to 1/10 when absent and answer 400 when non-integer or non-positive.
// records is always a JSON array, never null. Sonarr v5 has no since filter,
// so none is modelled.
func (s *Server) serveHistory(records []HistoryRecord) http.HandlerFunc {
	return s.handle(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"message": "method not allowed"})
			return
		}
		query := r.URL.Query()
		page, ok := historyPositiveParam(query.Get("page"), 1)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "page must be a positive integer"})
			return
		}
		pageSize, ok := historyPositiveParam(query.Get("pageSize"), 10)
		if !ok {
			writeJSON(w, http.StatusBadRequest, map[string]string{"message": "pageSize must be a positive integer"})
			return
		}

		sorted := append([]HistoryRecord(nil), records...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID > sorted[j].ID })
		total := int64(len(sorted))
		out := []HistoryRecord{}
		pageIndex := int64(page) - 1
		size := int64(pageSize)
		// Guard the multiplication against overflow: a page whose start
		// exceeds total-1 cannot land inside the fixture, so reject it before
		// multiplying rather than wrapping into a negative slice bound.
		if total > 0 && pageIndex <= (total-1)/size {
			start := pageIndex * size
			end := start + size
			if end > total {
				end = total
			}
			out = sorted[int(start):int(end)]
		}
		writeJSON(w, http.StatusOK, historyPage{
			Page:         page,
			PageSize:     pageSize,
			TotalRecords: int(total),
			Records:      out,
		})
	})
}

// historyPositiveParam parses an optional positive integer query parameter.
// An absent value returns fallback; anything non-integer or < 1 is invalid.
func historyPositiveParam(raw string, fallback int) (int, bool) {
	if raw == "" {
		return fallback, true
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 1 {
		return 0, false
	}
	return value, true
}
