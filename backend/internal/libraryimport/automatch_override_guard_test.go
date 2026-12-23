package libraryimport

import (
	"context"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/arr/arrmock"
)

// TestAutoMatchAndRetrySkipOverridePinnedRow pins the P2 review guard: a row
// with a pinned override (even with no matched cache id and parse_confidence
// 'unmatched') is a manual assignment, so AutoMatch no-ops before asking arr and
// the continuous worker never selects it. The fake arr's parse-request count is the
// observable "did not parse" fact; the persisted document is the "did not
// write" fact.
func TestAutoMatchAndRetrySkipOverridePinnedRow(t *testing.T) {
	h := newIdentifyHarness(t, arrmock.Fixtures{
		Parse: arrmock.ParseResponse{Title: "Shrek", Year: 2001},
	}, time.Second)
	h.enableKind(t, "radarr")
	h.seedCacheRow(t, "movie", "Shrek", 2001, 1)
	queueID := h.seedUnmatchedCandidate(t, "Shrek.2001.PL.DUB.mkv")
	if _, err := h.db.ExecContext(context.Background(), `
		UPDATE import_queue
		SET override_series_id = 7,
		    override_season_number = 1,
		    override_episode_numbers_json = '[2]',
		    parse_confidence = 'unmatched',
		    parsed_raw_json = '{"identity":{"outcome":"not_in_library","title":"Show"}}'
		WHERE id = ?`, queueID); err != nil {
		t.Fatalf("seed pinned override row: %v", err)
	}

	var before string
	if err := h.db.QueryRowContext(context.Background(),
		`SELECT parsed_raw_json FROM import_queue WHERE id = ?`, queueID).Scan(&before); err != nil {
		t.Fatalf("read parsed_raw_json before: %v", err)
	}

	if err := h.svc.AutoMatch(context.Background(), queueID); err != nil {
		t.Fatalf("AutoMatch: %v", err)
	}
	if got := len(h.srv.ParseRequests()); got != 0 {
		t.Fatalf("AutoMatch parse requests = %d, want 0 for a pinned override row", got)
	}
	// Start the continuous worker with one eligible row so the scan actually
	// runs; the pinned row must never be selected or attempted.
	other := h.seedUnmatchedCandidate(t, "Other.Release.2002.PL.DUB.mkv")
	h.useTestClock(t)
	stop := h.startWorker(t)
	defer stop()
	waitForCondition(t, "worker attempted the eligible row", func() bool {
		attempts, _ := autoMatchAttemptsFor(t, h.db, other)
		return attempts == 1
	})
	waitForCondition(t, "worker idle", func() bool {
		return h.svc.currentAutoMatchStatus() == (AutoMatchStatus{})
	})
	if got := h.srv.ParseRequests(); len(got) != 1 {
		t.Fatalf("worker parse requests = %v, want 1 for the eligible row only (pinned row skipped)", got)
	}
	if attempts, last := autoMatchAttemptsFor(t, h.db, queueID); attempts != 0 || last != "" {
		t.Fatalf("pinned row attempts/last = %d/%q, want 0/empty", attempts, last)
	}

	summary := h.queueSummary(t, queueID)
	if summary.Matched || summary.MatchedLibraryCacheID != 0 ||
		summary.ParseConfidence != "unmatched" ||
		summary.OverrideSeriesID != 7 ||
		summary.OverrideSeasonNumber == nil || *summary.OverrideSeasonNumber != 1 ||
		len(summary.OverrideEpisodeNumbers) != 1 || summary.OverrideEpisodeNumbers[0] != 2 {
		t.Fatalf("pinned row changed after AutoMatch/worker: %+v", summary)
	}
	var after string
	if err := h.db.QueryRowContext(context.Background(),
		`SELECT parsed_raw_json FROM import_queue WHERE id = ?`, queueID).Scan(&after); err != nil {
		t.Fatalf("read parsed_raw_json after: %v", err)
	}
	if after != before {
		t.Fatalf("AutoMatch/worker rewrote parsed_raw_json:\nbefore=%s\nafter=%s", before, after)
	}
}
