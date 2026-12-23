package libraryimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// setStoragePaths writes storage.paths through the settings store, the way the
// settings screen does, so missingReuseVaultFiles reads a real section.
func setStoragePaths(t *testing.T, h *harness, paths settings.StoragePaths) {
	t.Helper()
	raw, err := json.Marshal(paths)
	if err != nil {
		t.Fatalf("marshal storage paths: %v", err)
	}
	if err := h.settings.Set(context.Background(), settings.KeyStoragePaths, raw); err != nil {
		t.Fatalf("set storage paths: %v", err)
	}
}

// setTrackFilePath rewrites one seeded track's stored path, so a test can model
// a relative or legacy row without hand-inserting audio_tracks columns.
func setTrackFilePath(t *testing.T, h *harness, trackID int64, stored string) {
	t.Helper()
	if _, err := h.db.Exec(
		`UPDATE audio_tracks SET file_path = ? WHERE id = ?`, stored, trackID); err != nil {
		t.Fatalf("set audio_track %d file_path: %v", trackID, err)
	}
}

// hookVaultPathRead installs a counting seam over the batched path read for the
// duration of the test.
func hookVaultPathRead(t *testing.T, calls *int, captured *[]int64) {
	t.Helper()
	real := vaultTrackFilePathsByIDs
	t.Cleanup(func() { vaultTrackFilePathsByIDs = real })
	vaultTrackFilePathsByIDs = func(st *store.Store, ctx context.Context, ids []int64) (map[int64]string, error) {
		*calls++
		if captured != nil {
			*captured = append([]int64(nil), ids...)
		}
		return real(st, ctx, ids)
	}
}

// TestMissingReuseVaultFilesBatchesAndPreservesSemantics pins one batched read
// for every distinct reuse track id and the same per-id Lstat verdicts as
// vaultFileMissing: missing file, symlink and directory are flagged; present
// and resolvable relative tracks are not; unknown ids and non-positive entries
// are skipped; stored paths are resolved against vault_dir.
func TestMissingReuseVaultFilesBatchesAndPreservesSemantics(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	vaultDir := t.TempDir()
	setStoragePaths(t, h, settings.StoragePaths{VaultDir: vaultDir})

	present := h.seedVaultMovie(t, "Present", 2026, "pl")["pl"]

	missing := h.seedVaultMovie(t, "Missing", 2026, "pl")["pl"]
	if err := os.Remove(h.vaultTrackPath(t, missing)); err != nil {
		t.Fatalf("remove missing track file: %v", err)
	}

	symlinked := h.seedVaultMovie(t, "Symlink", 2026, "pl")["pl"]
	linkPath := h.vaultTrackPath(t, symlinked)
	target := filepath.Join(t.TempDir(), "elsewhere.mka")
	if err := os.WriteFile(target, []byte("vault"), 0o600); err != nil {
		t.Fatalf("write symlink target: %v", err)
	}
	if err := os.Remove(linkPath); err != nil {
		t.Fatalf("remove symlink track file: %v", err)
	}
	if err := os.Symlink(target, linkPath); err != nil {
		t.Fatalf("symlink track file: %v", err)
	}

	directory := h.seedVaultMovie(t, "Directory", 2026, "pl")["pl"]
	dirPath := h.vaultTrackPath(t, directory)
	if err := os.Remove(dirPath); err != nil {
		t.Fatalf("remove directory track file: %v", err)
	}
	if err := os.Mkdir(dirPath, 0o700); err != nil {
		t.Fatalf("mkdir track path: %v", err)
	}

	relPresent := h.seedVaultMovie(t, "Relative Present", 2026, "pl")["pl"]
	relPresentStored := "tracks/rel-present.pl.mka"
	relPresentAbs := filepath.Join(vaultDir, filepath.FromSlash(relPresentStored))
	if err := os.MkdirAll(filepath.Dir(relPresentAbs), 0o700); err != nil {
		t.Fatalf("mkdir relative track dir: %v", err)
	}
	if err := os.WriteFile(relPresentAbs, []byte("vault"), 0o600); err != nil {
		t.Fatalf("write relative track: %v", err)
	}
	setTrackFilePath(t, h, relPresent, relPresentStored)

	relMissing := h.seedVaultMovie(t, "Relative Missing", 2026, "pl")["pl"]
	setTrackFilePath(t, h, relMissing, "tracks/rel-missing.pl.mka")

	calls := 0
	var gotIDs []int64
	hookVaultPathRead(t, &calls, &gotIDs)

	vault := map[int64]map[string]int64{
		1: {"pl": present},
		2: {"pl": missing, "dup": missing},
		3: {"pl": symlinked},
		4: {"pl": directory},
		5: {"pl": relPresent},
		6: {"pl": relMissing},
		7: {"pl": 999999, "zero": 0, "neg": -5},
	}
	got := h.svc.missingReuseVaultFiles(ctx, vault)

	if calls != 1 {
		t.Errorf("batch read calls = %d, want exactly 1", calls)
	}
	if len(gotIDs) != 7 {
		t.Errorf("captured ids = %v, want 7 distinct positive ids", gotIDs)
	}
	seen := make(map[int64]bool, len(gotIDs))
	for _, id := range gotIDs {
		if id <= 0 || seen[id] {
			t.Errorf("captured ids %v contain duplicate or non-positive %d", gotIDs, id)
		}
		seen[id] = true
	}
	for _, want := range []int64{present, missing, symlinked, directory, relPresent, relMissing, 999999} {
		if !seen[want] {
			t.Errorf("captured ids %v missing track %d", gotIDs, want)
		}
	}

	wantMissing := map[int64]bool{missing: true, symlinked: true, directory: true, relMissing: true}
	if len(got) != len(wantMissing) {
		t.Fatalf("missing = %+v, want exactly %+v", got, wantMissing)
	}
	for id, want := range wantMissing {
		if got[id] != want {
			t.Errorf("missing[%d] = %v, want %v", id, got[id], want)
		}
	}
	for _, id := range []int64{present, relPresent, 999999} {
		if got[id] {
			t.Errorf("missing[%d] = true, want unflagged", id)
		}
	}
}

// TestMissingReuseVaultFilesManyIDsOneCall proves a large reuse set (more than
// one store chunk) still makes one batched call and applies the same verdicts
// across the chunk boundary.
func TestMissingReuseVaultFilesManyIDsOneCall(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	setStoragePaths(t, h, settings.StoragePaths{})

	const total = 305
	vault := make(map[int64]map[string]int64, total)
	ids := make([]int64, 0, total)
	for i := 0; i < total; i++ {
		trackID := h.seedVaultMovie(t, fmt.Sprintf("Bulk %d", i), 2026, "pl")["pl"]
		ids = append(ids, trackID)
		vault[int64(i)] = map[string]int64{"pl": trackID}
	}
	// Remove one track past the first chunk boundary so the missing flag is
	// proven to come from the later chunk.
	const goneIndex = 302
	if err := os.Remove(h.vaultTrackPath(t, ids[goneIndex])); err != nil {
		t.Fatalf("remove chunk track file: %v", err)
	}

	calls := 0
	var gotIDs []int64
	hookVaultPathRead(t, &calls, &gotIDs)

	got := h.svc.missingReuseVaultFiles(ctx, vault)
	if calls != 1 {
		t.Errorf("batch read calls = %d, want exactly 1", calls)
	}
	if len(gotIDs) != total {
		t.Errorf("captured ids = %d, want %d", len(gotIDs), total)
	}
	if len(got) != 1 || !got[ids[goneIndex]] {
		t.Errorf("missing = %+v, want only track %d flagged", got, ids[goneIndex])
	}
}

// TestMissingReuseVaultFilesRelativeWithoutVaultDirNotMissing proves a relative
// stored path with no configured vault_dir is not stat'ed against the process
// working directory, while an absolute missing path is still flagged.
func TestMissingReuseVaultFilesRelativeWithoutVaultDirNotMissing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	setStoragePaths(t, h, settings.StoragePaths{})

	relative := h.seedVaultMovie(t, "Relative Unset", 2026, "pl")["pl"]
	setTrackFilePath(t, h, relative, "relative/definitely-not-under-cwd.pl.mka")

	absoluteMissing := h.seedVaultMovie(t, "Absolute Missing", 2026, "pl")["pl"]
	if err := os.Remove(h.vaultTrackPath(t, absoluteMissing)); err != nil {
		t.Fatalf("remove absolute track file: %v", err)
	}

	got := h.svc.missingReuseVaultFiles(ctx, map[int64]map[string]int64{
		1: {"pl": relative},
		2: {"pl": absoluteMissing},
	})
	if got[relative] {
		t.Errorf("relative path with empty vault_dir flagged missing: %+v", got)
	}
	if !got[absoluteMissing] {
		t.Errorf("absolute missing path not flagged: %+v", got)
	}
}

// TestMissingReuseVaultFilesEmptyMapSkipsRead proves an empty vault map and
// non-positive-only ids skip the settings and store reads entirely.
func TestMissingReuseVaultFilesEmptyMapSkipsRead(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	calls := 0
	hookVaultPathRead(t, &calls, nil)

	for _, vault := range []map[int64]map[string]int64{
		nil,
		{},
		{1: {}},
		{1: {"pl": 0, "en": -3}},
	} {
		if got := h.svc.missingReuseVaultFiles(ctx, vault); got != nil {
			t.Errorf("missingReuseVaultFiles(%v) = %+v, want nil", vault, got)
		}
	}
	if calls != 0 {
		t.Errorf("batch read calls = %d, want 0 for empty reuse set", calls)
	}
}

// TestMissingReuseVaultFilesReadErrorLeavesTracksUnflagged proves a batched
// store read failure degrades to advice (no track flagged), matching the old
// per-track read-error behavior.
func TestMissingReuseVaultFilesReadErrorLeavesTracksUnflagged(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	trackID := h.seedVaultMovie(t, "Read Error", 2026, "pl")["pl"]

	real := vaultTrackFilePathsByIDs
	t.Cleanup(func() { vaultTrackFilePathsByIDs = real })
	calls := 0
	vaultTrackFilePathsByIDs = func(*store.Store, context.Context, []int64) (map[int64]string, error) {
		calls++
		return nil, errors.New("boom")
	}

	got := h.svc.missingReuseVaultFiles(ctx, map[int64]map[string]int64{1: {"pl": trackID}})
	if calls != 1 {
		t.Errorf("batch read calls = %d, want 1", calls)
	}
	if len(got) != 0 {
		t.Errorf("missing on read error = %+v, want none flagged", got)
	}
}
