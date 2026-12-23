package arr_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr"
	"github.com/Subject412/dubarr/backend/internal/arr/arrmock"
	"github.com/Subject412/dubarr/backend/internal/arrgate"
)

func historyFixtures() arrmock.Fixtures {
	return arrmock.Fixtures{
		History: []arrmock.HistoryRecord{
			{ID: 10, Date: "2026-12-20T10:00:00Z", EventType: "episodeFileImported", SeriesID: 3, EpisodeID: 42},
			{ID: 12, Date: "2026-12-22T10:00:00Z", EventType: "episodeFileDeleted", SeriesID: 5, EpisodeID: 77},
			{ID: 11, Date: "2026-12-21T10:00:00Z", EventType: "episodeFileRenamed", SeriesID: 4, EpisodeID: 55},
		},
	}
}

// TestSonarrHistoryReadsPageAndSendsExactQuery pins the history route: exact
// /api/v5 path, all four query parameters, X-Api-Key, newest-first ordering,
// and decoded record fields.
func TestSonarrHistoryReadsPageAndSendsExactQuery(t *testing.T) {
	ctx := context.Background()
	srv := arrmock.New(arrmock.Sonarr, "", historyFixtures())
	defer srv.Close()

	c, err := arr.NewSonarrClient(srv.URL, srv.APIKey(), 2*time.Second)
	if err != nil {
		t.Fatalf("NewSonarrClient: %v", err)
	}
	page, err := c.History(ctx, 1, 2)
	if err != nil {
		t.Fatalf("History page 1: %v", err)
	}
	if page.Page != 1 || page.PageSize != 2 || page.TotalRecords != 3 {
		t.Errorf("page metadata = %+v, want page=1 pageSize=2 totalRecords=3", page)
	}
	if len(page.Records) != 2 {
		t.Fatalf("page 1 records = %+v, want 2", page.Records)
	}
	want := arr.HistoryRecord{
		ID: 12, Date: "2026-12-22T10:00:00Z", EventType: "episodeFileDeleted", SeriesID: 5, EpisodeID: 77,
	}
	if page.Records[0] != want {
		t.Errorf("record[0] = %+v, want %+v", page.Records[0], want)
	}
	if page.Records[1].ID != 11 || page.Records[1].SeriesID != 4 || page.Records[1].EpisodeID != 55 {
		t.Errorf("record[1] = %+v, want id 11 series 4 episode 55", page.Records[1])
	}

	page2, err := c.History(ctx, 2, 2)
	if err != nil {
		t.Fatalf("History page 2: %v", err)
	}
	if len(page2.Records) != 1 || page2.Records[0].ID != 10 {
		t.Fatalf("page 2 records = %+v, want only id 10", page2.Records)
	}
	if page2.Records[0].ID == page.Records[0].ID || page2.Records[0].ID == page.Records[1].ID {
		t.Errorf("page 1 and page 2 overlap: %+v vs %+v", page.Records, page2.Records)
	}

	reqs := srv.Requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %+v, want 2", reqs)
	}
	wantURLs := []string{
		"/api/v5/history?page=1&pageSize=2&sortKey=date&sortDirection=descending",
		"/api/v5/history?page=2&pageSize=2&sortKey=date&sortDirection=descending",
	}
	for i, wantReq := range wantURLs {
		r := reqs[i]
		if r.Method != http.MethodGet {
			t.Errorf("request[%d] method = %q, want GET", i, r.Method)
		}
		if r.Path != "/api/v5/history" {
			t.Errorf("request[%d] path = %q, want /api/v5/history", i, r.Path)
		}
		if r.URL() != wantReq {
			t.Errorf("request[%d] URL = %q, want %q", i, r.URL(), wantReq)
		}
		if r.APIKey != srv.APIKey() {
			t.Errorf("request[%d] X-Api-Key = %q, want %q", i, r.APIKey, srv.APIKey())
		}
	}

	page4, err := c.History(ctx, 4, 2)
	if err != nil {
		t.Fatalf("History page beyond end: %v", err)
	}
	if page4.Records == nil || len(page4.Records) != 0 {
		t.Errorf("page beyond end records = %#v, want non-nil empty", page4.Records)
	}
	if page4.TotalRecords != 3 {
		t.Errorf("page beyond end totalRecords = %d, want 3", page4.TotalRecords)
	}
}

// TestSonarrHistoryEmptyAndMissingFields pins the empty-history shape and that
// a record missing fields still decodes into zero values.
func TestSonarrHistoryEmptyAndMissingFields(t *testing.T) {
	t.Run("empty fixture returns non-nil records", func(t *testing.T) {
		srv := arrmock.New(arrmock.Sonarr, "", arrmock.Fixtures{})
		defer srv.Close()
		c, err := arr.NewSonarrClient(srv.URL, srv.APIKey(), 2*time.Second)
		if err != nil {
			t.Fatalf("NewSonarrClient: %v", err)
		}
		page, err := c.History(context.Background(), 1, 100)
		if err != nil {
			t.Fatalf("History: %v", err)
		}
		if page.TotalRecords != 0 {
			t.Errorf("totalRecords = %d, want 0", page.TotalRecords)
		}
		if page.Records == nil || len(page.Records) != 0 {
			t.Errorf("records = %#v, want non-nil empty slice", page.Records)
		}
	})

	t.Run("absent records field normalises to empty slice", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"page":1,"pageSize":10,"totalRecords":0}`)
		}))
		defer srv.Close()
		c, err := arr.NewSonarrClient(srv.URL, "k", 2*time.Second)
		if err != nil {
			t.Fatalf("NewSonarrClient: %v", err)
		}
		page, err := c.History(context.Background(), 1, 10)
		if err != nil {
			t.Fatalf("History: %v", err)
		}
		if page.Records == nil || len(page.Records) != 0 {
			t.Errorf("records = %#v, want non-nil empty slice", page.Records)
		}
	})

	t.Run("record with missing fields decodes", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"page":1,"pageSize":1,"totalRecords":1,"records":[{"id":7}]}`)
		}))
		defer srv.Close()
		c, err := arr.NewSonarrClient(srv.URL, "k", 2*time.Second)
		if err != nil {
			t.Fatalf("NewSonarrClient: %v", err)
		}
		page, err := c.History(context.Background(), 1, 1)
		if err != nil {
			t.Fatalf("History: %v", err)
		}
		if len(page.Records) != 1 {
			t.Fatalf("records = %+v, want 1", page.Records)
		}
		got := page.Records[0]
		if got.ID != 7 || got.Date != "" || got.EventType != "" || got.SeriesID != 0 || got.EpisodeID != 0 {
			t.Errorf("record = %+v, want only id 7 set", got)
		}
	})
}

// TestSonarrHistoryRejectsInvalidPaginationWithoutRequest proves argument
// validation happens before any HTTP request and the error never leaks the key.
func TestSonarrHistoryRejectsInvalidPaginationWithoutRequest(t *testing.T) {
	const apiKey = "history-secret-key-do-not-leak"
	srv := arrmock.New(arrmock.Sonarr, apiKey, historyFixtures())
	defer srv.Close()
	c, err := arr.NewSonarrClient(srv.URL, apiKey, 2*time.Second)
	if err != nil {
		t.Fatalf("NewSonarrClient: %v", err)
	}

	cases := []struct {
		name     string
		page     int
		pageSize int
	}{
		{name: "zero page", page: 0, pageSize: 10},
		{name: "negative page", page: -1, pageSize: 10},
		{name: "zero pageSize", page: 1, pageSize: 0},
		{name: "negative pageSize", page: 1, pageSize: -5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			page, err := c.History(context.Background(), tc.page, tc.pageSize)
			if err == nil {
				t.Fatalf("History(%d, %d) succeeded with %+v, want error", tc.page, tc.pageSize, page)
			}
			if strings.Contains(err.Error(), apiKey) {
				t.Errorf("error %q leaks the API key", err)
			}
			if page.Records == nil || len(page.Records) != 0 {
				t.Errorf("records on error = %#v, want non-nil empty", page.Records)
			}
		})
	}
	if reqs := srv.Requests(); len(reqs) != 0 {
		t.Fatalf("invalid arguments sent %d requests: %+v", len(reqs), reqs)
	}
}

// TestSonarrHistory404IsAPIVersionError proves a missing /api/v5/history maps
// to the loud APIVersionError and carries no credential.
func TestSonarrHistory404IsAPIVersionError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"message":"not found"}`, http.StatusNotFound)
	}))
	defer srv.Close()

	const apiKey = "history-404-key-do-not-leak"
	c, err := arr.NewSonarrClient(srv.URL, apiKey, time.Second)
	if err != nil {
		t.Fatalf("NewSonarrClient: %v", err)
	}
	_, err = c.History(context.Background(), 1, 10)
	if err == nil {
		t.Fatal("History succeeded against a 404 route")
	}
	var versionErr *arr.APIVersionError
	if !errors.As(err, &versionErr) {
		t.Fatalf("History error = %v, want *arr.APIVersionError", err)
	}
	if versionErr.Kind != arr.KindSonarr || versionErr.APIBase != "/api/v5" || versionErr.Code != http.StatusNotFound {
		t.Errorf("APIVersionError = %+v, want sonarr /api/v5 404", versionErr)
	}
	if !errors.Is(err, arr.ErrUnexpectedStatus) {
		t.Errorf("error %v does not classify as ErrUnexpectedStatus", err)
	}
	if strings.Contains(err.Error(), apiKey) {
		t.Errorf("error %q leaks the API key", err)
	}
}

// TestSonarrHistoryUsesGate proves History goes through core.get's normal-class
// pacing instead of issuing a direct HTTP call.
func TestSonarrHistoryUsesGate(t *testing.T) {
	srv := arrmock.New(arrmock.Sonarr, "", arrmock.Fixtures{
		History: []arrmock.HistoryRecord{{ID: 1, SeriesID: 3}},
	})
	defer srv.Close()
	gate, clk := newClientTestGate(t, func(cfg *arrgate.Config) {
		cfg.NormalBurst = 1
		cfg.NormalRate = 0.001
	})
	c, err := arr.NewSonarrClient(srv.URL, srv.APIKey(), time.Second, arr.WithGate(gate))
	if err != nil {
		t.Fatalf("NewSonarrClient: %v", err)
	}
	if _, err := c.History(context.Background(), 1, 10); err != nil {
		t.Fatalf("first History: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := c.History(ctx, 1, 10)
		done <- err
	}()
	waitForClientGate(t, "second History request queued in the gate", func() bool {
		return clk.pending() > 0
	})
	if got := len(srv.Requests()); got != 1 {
		t.Fatalf("requests = %d, want 1 while the second is paced by the gate", got)
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, arr.ErrNetwork) {
			t.Fatalf("cancelled History error = %v, want ErrNetwork", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for cancelled History")
	}
	if got := len(srv.Requests()); got != 1 {
		t.Fatalf("cancelled request still reached the server: %d requests", got)
	}
}

// TestSonarrHistoryMockRouteContract pins the fake itself: paging, descending
// id order, non-null empty records, 400 on bad paging, 405 on POST and strict
// API-prefix rejection.
func TestSonarrHistoryMockRouteContract(t *testing.T) {
	rawGet := func(t *testing.T, base, apiKey, path string) (int, string) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, base+path, nil)
		if err != nil {
			t.Fatalf("build request: %v", err)
		}
		req.Header.Set("X-Api-Key", apiKey)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("read GET %s body: %v", path, err)
		}
		return resp.StatusCode, string(body)
	}

	srv := arrmock.New(arrmock.Sonarr, "", historyFixtures())
	defer srv.Close()

	t.Run("pageSize one returns highest id", func(t *testing.T) {
		code, body := rawGet(t, srv.URL, srv.APIKey(), "/api/v5/history?page=1&pageSize=1")
		if code != http.StatusOK {
			t.Fatalf("status = %d: %s", code, body)
		}
		var page struct {
			Page         int                     `json:"page"`
			PageSize     int                     `json:"pageSize"`
			TotalRecords int                     `json:"totalRecords"`
			Records      []arrmock.HistoryRecord `json:"records"`
		}
		if err := json.Unmarshal([]byte(body), &page); err != nil {
			t.Fatalf("decode: %v (%s)", err, body)
		}
		if page.TotalRecords != 3 || len(page.Records) != 1 || page.Records[0].ID != 12 {
			t.Fatalf("page = %+v, want total 3 with only id 12", page)
		}
	})

	t.Run("page beyond end returns empty array not null", func(t *testing.T) {
		code, body := rawGet(t, srv.URL, srv.APIKey(), "/api/v5/history?page=9&pageSize=2")
		if code != http.StatusOK {
			t.Fatalf("status = %d: %s", code, body)
		}
		if !strings.Contains(body, `"records":[]`) {
			t.Errorf("body = %s, want an empty records array", body)
		}
		var page struct {
			Page         int                     `json:"page"`
			PageSize     int                     `json:"pageSize"`
			TotalRecords int                     `json:"totalRecords"`
			Records      []arrmock.HistoryRecord `json:"records"`
		}
		if err := json.Unmarshal([]byte(body), &page); err != nil {
			t.Fatalf("decode: %v (%s)", err, body)
		}
		if page.Records == nil || len(page.Records) != 0 || page.TotalRecords != 3 {
			t.Errorf("page = %+v, want empty non-nil records with total 3", page)
		}
	})

	t.Run("huge page number does not overflow slice bounds", func(t *testing.T) {
		code, body := rawGet(t, srv.URL, srv.APIKey(), "/api/v5/history?page=4611686018427387905&pageSize=2")
		if code != http.StatusOK {
			t.Fatalf("status = %d: %s", code, body)
		}
		var page struct {
			Page         int                     `json:"page"`
			PageSize     int                     `json:"pageSize"`
			TotalRecords int                     `json:"totalRecords"`
			Records      []arrmock.HistoryRecord `json:"records"`
		}
		if err := json.Unmarshal([]byte(body), &page); err != nil {
			t.Fatalf("decode: %v (%s)", err, body)
		}
		if page.Records == nil || len(page.Records) != 0 || page.TotalRecords != 3 {
			t.Errorf("page = %+v, want empty non-nil records with total 3", page)
		}
	})

	for _, query := range []string{"page=0&pageSize=10", "page=1&pageSize=0", "page=x&pageSize=10", "page=1&pageSize=y"} {
		t.Run("invalid "+query, func(t *testing.T) {
			code, body := rawGet(t, srv.URL, srv.APIKey(), "/api/v5/history?"+query)
			if code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", code, body)
			}
		})
	}

	t.Run("POST is rejected", func(t *testing.T) {
		req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/v5/history?page=1&pageSize=1", nil)
		if err != nil {
			t.Fatalf("build POST: %v", err)
		}
		req.Header.Set("X-Api-Key", srv.APIKey())
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("POST status = %d, want 405", resp.StatusCode)
		}
	})

	t.Run("wrong prefix stays 404", func(t *testing.T) {
		code, body := rawGet(t, srv.URL, srv.APIKey(), "/api/v3/history?page=1&pageSize=1")
		if code != http.StatusNotFound {
			t.Fatalf("Sonarr fake /api/v3/history = %d, want 404: %s", code, body)
		}
		radarr := arrmock.New(arrmock.Radarr, "", arrmock.Fixtures{})
		defer radarr.Close()
		code, body = rawGet(t, radarr.URL, radarr.APIKey(), "/api/v3/history?page=1&pageSize=1")
		if code != http.StatusNotFound {
			t.Fatalf("Radarr fake /api/v3/history = %d, want 404: %s", code, body)
		}
	})
}
