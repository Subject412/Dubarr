// Sonarr history: the event log incremental library sync reads to learn which
// series changed since the last pass.
//
// Sonarr v5 does not support a `since` filter on /api/v5/history: a since value
// is ignored and the full history is returned. Incremental sync therefore pages
// newest-first by record id and stops at the last applied cursor.
package arr

import (
	"context"
	"fmt"
	"strconv"
)

// HistoryRecord is the subset of a Sonarr /api/v5/history record Dubarr needs
// to detect changed series. Unknown fields on the wire are ignored, and a
// record missing any of these fields decodes with zero values.
type HistoryRecord struct {
	ID        int64  `json:"id"`
	Date      string `json:"date"`
	EventType string `json:"eventType"`
	SeriesID  int    `json:"seriesId"`
	EpisodeID int    `json:"episodeId"`
}

// HistoryPage is one page of Sonarr history. Records is always non-nil, even
// when the instance returned an empty or absent records array.
type HistoryPage struct {
	Page         int             `json:"page"`
	PageSize     int             `json:"pageSize"`
	TotalRecords int             `json:"totalRecords"`
	Records      []HistoryRecord `json:"records"`
}

// History lists one page of Sonarr history newest-first
// (GET {apiBase}/history?page=N&pageSize=M&sortKey=date&sortDirection=descending).
//
// page and pageSize must be positive; invalid arguments are rejected before
// any request is sent. The request goes through core.get, so it shares the
// normal-class gate pacing, 429/5xx retry and error scrubbing of every other
// read. A 404 on this route maps to *APIVersionError because the route always
// exists on a working Sonarr 5 instance.
func (c *SonarrClient) History(ctx context.Context, page, pageSize int) (HistoryPage, error) {
	if page < 1 || pageSize < 1 {
		return HistoryPage{Records: []HistoryRecord{}}, fmt.Errorf(
			"arr: history requires positive page and pageSize (page=%d pageSize=%d)", page, pageSize)
	}
	out := HistoryPage{Records: []HistoryRecord{}}
	path := c.apiBase + "/history?page=" + strconv.Itoa(page) +
		"&pageSize=" + strconv.Itoa(pageSize) +
		"&sortKey=date&sortDirection=descending"
	if err := c.get(ctx, path, &out); err != nil {
		return HistoryPage{Records: []HistoryRecord{}}, c.apiVersionError(err)
	}
	if out.Records == nil {
		out.Records = []HistoryRecord{}
	}
	return out, nil
}
