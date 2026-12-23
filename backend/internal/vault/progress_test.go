package vault

import (
	"bytes"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/Subject412/dubarr/backend/internal/progress"
)

func vaultStepRegistry() *progress.Registry {
	var mu sync.Mutex
	now := time.Date(2026, 12, 23, 17, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(time.Second)
		return now
	}
	return progress.New(
		progress.WithClock(clock),
		progress.WithMinInterval(time.Second),
		progress.WithStaleAfter(24*time.Hour),
	)
}

func useProgressWriter(t *testing.T, h *harness, reg *progress.Registry) *Writer {
	t.Helper()
	w, err := New(Dependencies{
		Store:    h.db,
		Settings: h.settings,
		DataDir:  h.data,
		Progress: reg,
	})
	if err != nil {
		t.Fatalf("vault.New with progress: %v", err)
	}
	h.writer = w
	return w
}

type vaultProgress struct {
	phase      string
	label      string
	percent    float64
	hasPercent bool
	bytesDone  int64
	bytesTotal int64
	hasBytes   bool
}

func requireVaultProgress(t *testing.T, reg *progress.Registry, queueID int64) vaultProgress {
	t.Helper()
	snap, ok := reg.Snapshot(progress.KindExtract, queueID, 0)
	if !ok {
		t.Fatalf("vault progress for queue %d missing", queueID)
	}
	got := vaultProgress{
		phase: snap.Phase,
		label: snap.Label,
	}
	if snap.Percent != nil {
		got.percent = *snap.Percent
		got.hasPercent = true
	}
	if snap.BytesDone != nil && snap.BytesTotal != nil {
		got.bytesDone = *snap.BytesDone
		got.bytesTotal = *snap.BytesTotal
		got.hasBytes = true
	}
	return got
}

func insertProgressQueueRow(t *testing.T, h *harness) int64 {
	t.Helper()
	res, err := h.db.DB.ExecContext(h.ctx,
		`INSERT INTO import_queue (source_file_path, filename, file_size, status)
		 VALUES (?, ?, ?, ?)`,
		"/watch/progress.mkv", "progress.mkv", 1, "extracting")
	if err != nil {
		t.Fatalf("insert import_queue row: %v", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("import_queue id: %v", err)
	}
	return id
}

func TestWriteNewReportsCopiedBytesToExtractProgress(t *testing.T) {
	h := newHarness(t)
	reg := vaultStepRegistry()
	w := useProgressWriter(t, h, reg)

	content := bytes.Repeat([]byte("dubarr-vault-progress\x00"), 250)
	staged := h.stage(1, "Movie PL.mkv", content)
	req := baseRequest(staged)
	req.SetID = h.newArchiveSet(req.Media)
	queueID := insertProgressQueueRow(t, h)
	req.ImportQueueID = queueID

	handle := reg.Begin(progress.KindExtract, queueID, 0)
	handle.Phase("writing_vault", "Writing to vault")
	handle.Bytes(0, int64(len(content)))

	entry, err := w.Write(h.ctx, req)
	if err != nil {
		t.Fatalf("Write: %v", err)
	}
	if entry.Size != int64(len(content)) {
		t.Fatalf("entry.Size = %d, want %d", entry.Size, len(content))
	}

	got := requireVaultProgress(t, reg, queueID)
	if got.phase != "writing_vault" || got.label != "Writing to vault" {
		t.Errorf("phase/label = (%q, %q), want (writing_vault, Writing to vault)", got.phase, got.label)
	}
	if !got.hasBytes {
		t.Fatalf("progress has no byte fields: %+v", got)
	}
	if got.bytesDone != int64(len(content)) || got.bytesTotal != int64(len(content)) {
		t.Errorf("bytes = %d of %d, want %d of %d",
			got.bytesDone, got.bytesTotal, len(content), len(content))
	}
	if !got.hasPercent || math.Abs(got.percent-99) > 1e-9 {
		t.Errorf("percent = %.2f/%v, want capped 99", got.percent, got.hasPercent)
	}
}

func TestWriteReplacementReportsCopiedBytesToExtractProgress(t *testing.T) {
	h := newHarness(t)
	reg := vaultStepRegistry()
	w := useProgressWriter(t, h, reg)

	old := h.archiveOldTrack(t, []byte("old ac3 polish dub"))
	newContent := bytes.Repeat([]byte("new eac3 replacement"), 180)
	staged := h.stage(2, "new-source.pl.1.mka", newContent)
	req := h.replacementRequest(staged, old.ID)
	queueID := insertProgressQueueRow(t, h)
	req.ImportQueueID = queueID

	handle := reg.Begin(progress.KindExtract, queueID, 0)
	handle.Phase("writing_vault", "Writing to vault")
	handle.Bytes(0, int64(len(newContent)))

	entry, err := w.Write(h.ctx, req)
	if err != nil {
		t.Fatalf("Write replacement: %v", err)
	}
	if entry.ID != old.ID {
		t.Fatalf("entry.ID = %d, want kept identity %d", entry.ID, old.ID)
	}

	got := requireVaultProgress(t, reg, queueID)
	if !got.hasBytes {
		t.Fatalf("replacement progress has no byte fields: %+v", got)
	}
	if got.bytesDone != int64(len(newContent)) || got.bytesTotal != int64(len(newContent)) {
		t.Errorf("replacement bytes = %d of %d, want %d of %d",
			got.bytesDone, got.bytesTotal, len(newContent), len(newContent))
	}
	if !got.hasPercent || math.Abs(got.percent-99) > 1e-9 {
		t.Errorf("replacement percent = %.2f/%v, want capped 99", got.percent, got.hasPercent)
	}
}

func TestVaultProgressBytesAccumulateAcrossStagedFiles(t *testing.T) {
	h := newHarness(t)
	reg := vaultStepRegistry()
	w := useProgressWriter(t, h, reg)

	firstContent := bytes.Repeat([]byte("a"), 3000)
	secondContent := bytes.Repeat([]byte("b"), 2000)
	total := int64(len(firstContent) + len(secondContent))
	firstStaged := h.stage(1, "first.pl.1.mka", firstContent)
	secondStaged := h.stage(2, "second.en.2.mka", secondContent)

	first := baseRequest(firstStaged)
	first.SetID = h.newArchiveSet(first.Media)
	queueID := insertProgressQueueRow(t, h)
	first.ImportQueueID = queueID

	second := baseRequest(secondStaged)
	second.SetID = first.SetID
	second.Language = "eng"
	second.ImportQueueID = queueID

	handle := reg.Begin(progress.KindExtract, queueID, 0)
	handle.Phase("writing_vault", "Writing to vault")
	handle.Bytes(0, total)

	if _, err := w.Write(h.ctx, first); err != nil {
		t.Fatalf("first Write: %v", err)
	}
	got := requireVaultProgress(t, reg, queueID)
	if got.bytesDone != int64(len(firstContent)) || got.bytesTotal != total {
		t.Fatalf("after first file bytes = %d of %d, want %d of %d",
			got.bytesDone, got.bytesTotal, len(firstContent), total)
	}

	if _, err := w.Write(h.ctx, second); err != nil {
		t.Fatalf("second Write: %v", err)
	}
	got = requireVaultProgress(t, reg, queueID)
	if got.bytesDone != total || got.bytesTotal != total {
		t.Errorf("after second file bytes = %d of %d, want accumulated %d",
			got.bytesDone, got.bytesTotal, total)
	}
	if !got.hasPercent || got.percent != 99 {
		t.Errorf("after second file percent = %.2f/%v, want 99", got.percent, got.hasPercent)
	}
}
