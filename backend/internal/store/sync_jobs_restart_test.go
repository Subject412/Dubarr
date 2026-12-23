package store

import (
	"context"
	"slices"
	"testing"
)

// TestCountActiveSyncJobsMatchesTransitionTable pins the restart guard's count:
// an empty table is zero, every active status derived from the transition
// table counts, and terminal rows are excluded.
func TestCountActiveSyncJobsMatchesTransitionTable(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()
	ctx := context.Background()
	dir := t.TempDir()

	if got, err := st.CountActiveSyncJobs(ctx); err != nil || got != 0 {
		t.Fatalf("empty CountActiveSyncJobs = %d/%v, want 0/nil", got, err)
	}

	active := SyncJobActiveStatuses()
	for i, status := range active {
		seedQueueJob(t, st, dir, "active-"+string(status), "Active", nil, nil, "pl", status)
		if got, err := st.CountActiveSyncJobs(ctx); err != nil || got != int64(i+1) {
			t.Fatalf("CountActiveSyncJobs after %s = %d/%v, want %d/nil", status, got, err, i+1)
		}
	}

	before := int64(len(active))
	for _, status := range SyncJobTerminalStatuses() {
		seedQueueJob(t, st, dir, "terminal-"+string(status), "Terminal", nil, nil, "pl", status)
		if got, err := st.CountActiveSyncJobs(ctx); err != nil || got != before {
			t.Fatalf("CountActiveSyncJobs after terminal %s = %d/%v, want %d/nil", status, got, err, before)
		}
	}

	// The active derivation itself must still cover queued, held, analyzing,
	// needs_review, ready_for_review and muxing; a table edit changing that is
	// a reviewed change, not a silent drift.
	want := []SyncJobStatus{
		SyncJobQueued, SyncJobHeld, SyncJobAnalyzing, SyncJobNeedsReview,
		SyncJobReadyForReview, SyncJobMuxing,
	}
	if !slices.Equal(active, want) {
		t.Fatalf("SyncJobActiveStatuses() = %v, want %v", active, want)
	}
}
