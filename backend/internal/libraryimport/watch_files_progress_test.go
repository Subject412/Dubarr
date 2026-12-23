package libraryimport

import (
	"encoding/json"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/progress"
)

func TestWatchFilesAttachesProgressOnlyWhileExtracting(t *testing.T) {
	h := newHarness(t)
	watchDir := t.TempDir()
	h.setWatchDir(t, watchDir)

	extractingPath := writeWatchFile(t, watchDir, "Extracting.mkv", 100)
	extractingID := h.insertCandidate(t, extractingPath, "extracting", 100)
	if _, err := h.db.ExecContext(t.Context(),
		`UPDATE import_queue SET stage = 'extracting', started_at = '2026-12-23 17:00:00' WHERE id = ?`,
		extractingID); err != nil {
		t.Fatalf("set extracting stage: %v", err)
	}

	pendingPath := writeWatchFile(t, watchDir, "Pending.mkv", 100)
	pendingID := h.insertCandidate(t, pendingPath, "pending_approval", 100)

	absentPath := writeWatchFile(t, watchDir, "Absent.mkv", 100)
	absentID := h.insertCandidate(t, absentPath, "extracting", 100)

	reg := progress.Default()
	t.Cleanup(func() {
		reg.Clear(progress.KindExtract, extractingID, 0)
		reg.Clear(progress.KindExtract, pendingID, 0)
		reg.Clear(progress.KindExtract, absentID, 0)
	})

	// Publish an active snapshot for the extracting row: Phase publishes
	// immediately, Percent queues, and the label change flushes both.
	active := reg.Begin(progress.KindExtract, extractingID, 0)
	active.Phase("extracting", "preparing")
	active.Percent(42)
	active.Label("Extracting audio")

	// A fresh entry for a non-extracting row must never be attached.
	other := reg.Begin(progress.KindExtract, pendingID, 0)
	other.Phase("extracting", "preparing")
	other.Percent(77)
	other.Label("Extracting audio")

	rec := h.request(http.MethodGet, "/api/watch/files")
	body := decodeWatchFiles(t, rec)

	byPath := map[string]*WatchFileCandidate{}
	for _, item := range body.Items {
		if item.Path == extractingPath || item.Path == pendingPath || item.Path == absentPath {
			byPath[item.Path] = item.Candidate
		}
	}

	// Raw JSON view proves omitempty and the exact wire field name.
	var raw struct {
		Items []struct {
			Path      string                     `json:"path"`
			Candidate map[string]json.RawMessage `json:"candidate"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw watch files: %v", err)
	}
	rawCandidates := map[string]map[string]json.RawMessage{}
	for _, item := range raw.Items {
		if item.Path == extractingPath || item.Path == pendingPath || item.Path == absentPath {
			rawCandidates[item.Path] = item.Candidate
		}
	}

	candidate := byPath[extractingPath]
	if candidate == nil {
		t.Fatal("extracting row missing from listing")
	}
	if candidate.Progress == nil {
		t.Fatal("extracting row did not attach live progress")
	}
	if candidate.Progress.Phase != "extracting" || candidate.Progress.Label != "Extracting audio" {
		t.Errorf("progress phase/label = (%q, %q), want (extracting, Extracting audio)",
			candidate.Progress.Phase, candidate.Progress.Label)
	}
	if candidate.Progress.Percent == nil || math.Abs(*candidate.Progress.Percent-42) > 1e-9 {
		t.Errorf("progress percent = %v, want 42", candidate.Progress.Percent)
	}
	if candidate.Progress.UpdatedAt == "" {
		t.Error("progress updated_at is empty")
	}
	if candidate.Stage != "extracting" || candidate.StartedAt != "2026-12-23T17:00:00Z" {
		t.Errorf("stage/started_at = (%q, %q), want preserved extracting + RFC3339",
			candidate.Stage, candidate.StartedAt)
	}
	if _, ok := rawCandidates[extractingPath]["progress"]; !ok {
		t.Error("extracting row JSON has no progress field")
	}
	if _, ok := rawCandidates[extractingPath]["stage"]; !ok {
		t.Error("extracting row JSON lost stage")
	}
	if _, ok := rawCandidates[extractingPath]["started_at"]; !ok {
		t.Error("extracting row JSON lost started_at")
	}

	if candidate := byPath[pendingPath]; candidate == nil || candidate.Progress != nil {
		t.Errorf("pending row candidate = %+v, want non-extracting progress omitted", candidate)
	}
	if _, ok := rawCandidates[pendingPath]["progress"]; ok {
		t.Error("non-extracting row JSON carries progress")
	}

	if candidate := byPath[absentPath]; candidate == nil || candidate.Progress != nil {
		t.Errorf("extracting row without progress entry = %+v, want progress omitted", candidate)
	}
	if _, ok := rawCandidates[absentPath]["progress"]; ok {
		t.Error("extracting row without a fresh entry carries progress JSON")
	}

	// Sanity: the snapshot carries updated_at in RFC3339 UTC and the listing
	// does not mutate the stored stage/started_at columns.
	var stage, started string
	if err := h.db.QueryRowContext(t.Context(),
		`SELECT stage, COALESCE(CAST(started_at AS TEXT), '') FROM import_queue WHERE id = ?`,
		extractingID).Scan(&stage, &started); err != nil {
		t.Fatalf("read stored stage: %v", err)
	}
	if stage != "extracting" || started == "" {
		t.Errorf("stored stage/started_at = (%q, %q), want unchanged", stage, started)
	}
	if _, err := time.Parse(time.RFC3339, candidate.Progress.UpdatedAt); err != nil {
		t.Errorf("progress updated_at %q is not RFC3339: %v", candidate.Progress.UpdatedAt, err)
	}
}
