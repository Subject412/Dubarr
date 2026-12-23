package dashboard

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/settings"
)

func (h *dashboardHarness) setVaultDir(dir string) {
	h.t.Helper()
	h.setJSON(settings.KeyStoragePaths, settings.StoragePaths{VaultDir: dir})
}

func createVaultTestMedia(t *testing.T, h *dashboardHarness, title string) int64 {
	t.Helper()
	res, err := h.db.DB.Exec(
		`INSERT INTO vault_media (media_type, title, vault_folder_path) VALUES ('movie', ?, '/vault')`, title)
	if err != nil {
		t.Fatalf("insert vault media %s: %v", title, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("vault media id: %v", err)
	}
	return id
}

func insertVaultTestSet(t *testing.T, h *dashboardHarness, group string, mediaID int64,
	state string, season, episode *int64) int64 {
	t.Helper()
	var seasonArg, episodeArg any
	if season != nil {
		seasonArg = *season
	}
	if episode != nil {
		episodeArg = *episode
	}
	res, err := h.db.DB.Exec(
		`INSERT INTO vault_sets
		   (group_uuid, vault_media_id, season_number, episode_number, state, source_label)
		 VALUES (?, ?, ?, ?, ?, 'source')`,
		group, mediaID, seasonArg, episodeArg, state)
	if err != nil {
		t.Fatalf("insert vault set %s: %v", group, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("vault set id: %v", err)
	}
	return id
}

func insertVaultTestTrack(t *testing.T, h *dashboardHarness, mediaID int64, group, lang, variant, filePath string,
	setID *int64, season, episode *int64) int64 {
	t.Helper()
	var setArg, seasonArg, episodeArg any
	if setID != nil {
		setArg = *setID
	}
	if season != nil {
		seasonArg = *season
	}
	if episode != nil {
		episodeArg = *episode
	}
	res, err := h.db.DB.Exec(
		`INSERT INTO audio_tracks
		   (vault_media_id, season_number, episode_number, group_uuid, lang_iso2,
		    variant, file_path, sha256, codec, channels, channel_count, set_id)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'eac3', '5.1', 6, ?)`,
		mediaID, seasonArg, episodeArg, group, lang, variant, filePath,
		fmt.Sprintf("sha-%s", filePath), setArg)
	if err != nil {
		t.Fatalf("insert audio track %s: %v", filePath, err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		t.Fatalf("audio track id: %v", err)
	}
	return id
}

func writeVaultTestFile(t *testing.T, root, rel string, size int) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir for %s: %v", rel, err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), size), 0o600); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
	return path
}

func TestDashboardVaultSetCompletenessStates(t *testing.T) {
	h := newDashboardHarness(t)
	vaultDir := t.TempDir()
	h.setVaultDir(vaultDir)

	fileFor := func(name string) string {
		writeVaultTestFile(t, vaultDir, name, 4)
		return name
	}

	// Complete: active, one member, regular file exists.
	completeMedia := createVaultTestMedia(t, h, "Complete")
	completeSet := insertVaultTestSet(t, h, "complete", completeMedia, "active", nil, nil)
	insertVaultTestTrack(t, h, completeMedia, "complete", "pl", "dubbing", fileFor("complete/pl.mka"), &completeSet, nil, nil)

	// Active with a missing member file.
	missingMedia := createVaultTestMedia(t, h, "Missing")
	missingSet := insertVaultTestSet(t, h, "missing", missingMedia, "active", nil, nil)
	insertVaultTestTrack(t, h, missingMedia, "missing", "pl", "dubbing", "missing/pl.mka", &missingSet, nil, nil)

	// Active with no members.
	emptyMedia := createVaultTestMedia(t, h, "Empty set")
	insertVaultTestSet(t, h, "empty-set", emptyMedia, "active", nil, nil)

	// Installing / retiring / needs_attention are incomplete even with files.
	for _, state := range []string{"installing", "retiring", "needs_attention"} {
		media := createVaultTestMedia(t, h, "State "+state)
		set := insertVaultTestSet(t, h, "state-"+state, media, state, nil, nil)
		insertVaultTestTrack(t, h, media, "state-"+state, "pl", "dubbing",
			fileFor("state-"+state+"/pl.mka"), &set, nil, nil)
	}

	// Mixed dimensions: two members disagree on season_number.
	mixedMedia := createVaultTestMedia(t, h, "Mixed dims")
	mixedSet := insertVaultTestSet(t, h, "mixed-dims", mixedMedia, "active", nil, nil)
	s1, s2 := int64(1), int64(2)
	insertVaultTestTrack(t, h, mixedMedia, "mixed-dims", "pl", "dubbing",
		fileFor("mixed-dims/pl.mka"), &mixedSet, &s1, nil)
	insertVaultTestTrack(t, h, mixedMedia, "mixed-dims", "en", "dubbing",
		fileFor("mixed-dims/en.mka"), &mixedSet, &s2, nil)

	// Unresolved mixed_group conflict makes an otherwise clean set incomplete.
	conflictMedia := createVaultTestMedia(t, h, "Mixed conflict")
	conflictSet := insertVaultTestSet(t, h, "mixed-conflict", conflictMedia, "active", nil, nil)
	insertVaultTestTrack(t, h, conflictMedia, "mixed-conflict", "pl", "dubbing",
		fileFor("mixed-conflict/pl.mka"), &conflictSet, nil, nil)
	if _, err := h.db.DB.Exec(
		`INSERT INTO vault_set_conflicts (kind, vault_media_id, group_uuid, detail)
		 VALUES ('mixed_group', ?, ?, 'crosses a title')`, conflictMedia, "mixed-conflict"); err != nil {
		t.Fatalf("insert mixed group conflict: %v", err)
	}

	// Superseded sets are retired history: excluded from both counts.
	supersededMedia := createVaultTestMedia(t, h, "Superseded")
	insertVaultTestSet(t, h, "superseded", supersededMedia, "superseded", nil, nil)

	// A legacy row (no set) counts in tracks, never as a set.
	legacyMedia := createVaultTestMedia(t, h, "Legacy")
	insertVaultTestTrack(t, h, legacyMedia, "legacy-group", "pl", "dubbing",
		fileFor("legacy/pl.mka"), nil, nil, nil)

	code, body, raw := h.dashboard()
	if code != 200 {
		t.Fatalf("GET /api/dashboard = %d, body %s", code, raw)
	}
	if body.Vault.CompleteSets != 1 {
		t.Errorf("complete_sets = %d, want 1", body.Vault.CompleteSets)
	}
	if body.Vault.IncompleteSets != 7 {
		t.Errorf("incomplete_sets = %d, want 7", body.Vault.IncompleteSets)
	}
	if body.Vault.Tracks != 9 {
		t.Errorf("tracks = %d, want 9", body.Vault.Tracks)
	}
}

func TestDashboardVaultSizeAndMissingFiles(t *testing.T) {
	h := newDashboardHarness(t)
	vaultDir := t.TempDir()
	h.setVaultDir(vaultDir)

	// One relative regular file (10 bytes).
	writeVaultTestFile(t, vaultDir, "movies/A/a.pl.mka", 10)
	// One legacy absolute regular file outside the vault (25 bytes).
	outside := t.TempDir()
	abs := filepath.Join(outside, "legacy.en.mka")
	if err := os.WriteFile(abs, bytes.Repeat([]byte("y"), 25), 0o600); err != nil {
		t.Fatalf("write legacy file: %v", err)
	}
	// One non-regular path (directory) and one missing path.
	if err := os.MkdirAll(filepath.Join(vaultDir, "dir.mka"), 0o700); err != nil {
		t.Fatalf("mkdir dir.mka: %v", err)
	}

	media := createVaultTestMedia(t, h, "Sized")
	insertVaultTestTrack(t, h, media, "g1", "pl", "dubbing", "movies/A/a.pl.mka", nil, nil, nil)
	insertVaultTestTrack(t, h, media, "g2", "en", "dubbing", abs, nil, nil, nil)
	insertVaultTestTrack(t, h, media, "g3", "de", "dubbing", "dir.mka", nil, nil, nil)
	insertVaultTestTrack(t, h, media, "g4", "fr", "dubbing", "gone.mka", nil, nil, nil)
	// An unresolvable relative escape is not proven missing.
	insertVaultTestTrack(t, h, media, "g5", "es", "dubbing", "../escape.mka", nil, nil, nil)

	code, body, raw := h.dashboard()
	if code != 200 {
		t.Fatalf("GET /api/dashboard = %d, body %s", code, raw)
	}
	if body.Vault.Tracks != 5 {
		t.Errorf("tracks = %d, want 5", body.Vault.Tracks)
	}
	if body.Vault.SizeBytes == nil || *body.Vault.SizeBytes != 35 {
		t.Errorf("size_bytes = %v, want 35", body.Vault.SizeBytes)
	}
	if body.Vault.MissingFiles != 2 {
		t.Errorf("missing_files = %d, want 2 (missing + non-regular, not the unresolvable path)", body.Vault.MissingFiles)
	}
	if !body.Health.VaultRoot.Configured || !body.Health.VaultRoot.Available {
		t.Errorf("vault root = %+v, want configured+available on temp dir", body.Health.VaultRoot)
	}
}

func TestDashboardVaultUnconfiguredSizeNull(t *testing.T) {
	statCalled := false
	h := newDashboardHarnessWith(t, func(deps *Dependencies) {
		deps.StatFS = func(path string) (StatFSResult, error) {
			statCalled = true
			return StatFSResult{FreeBytes: 1, TotalBytes: 2}, nil
		}
	})
	media := createVaultTestMedia(t, h, "Unconfigured")
	insertVaultTestTrack(t, h, media, "g1", "pl", "dubbing", "relative.pl.mka", nil, nil, nil)

	code, body, raw := h.dashboard()
	if code != 200 {
		t.Fatalf("GET /api/dashboard = %d, body %s", code, raw)
	}
	if body.Vault.Tracks != 1 {
		t.Errorf("tracks = %d, want 1", body.Vault.Tracks)
	}
	if body.Vault.SizeBytes != nil {
		t.Errorf("size_bytes = %d, want null when vault_dir is blank", *body.Vault.SizeBytes)
	}
	if body.Health.VaultRoot.Configured || body.Health.VaultRoot.Available ||
		body.Health.VaultRoot.Error != "" {
		t.Errorf("vault_root = %+v, want blank unconfigured state", body.Health.VaultRoot)
	}
	if statCalled {
		t.Error("StatFS called for an unconfigured vault root, want no call")
	}
}

func TestDashboardVaultRootStatFSSeamAndFreeSpace(t *testing.T) {
	vaultDir := t.TempDir()
	var gotPath string
	h := newDashboardHarnessWith(t, func(deps *Dependencies) {
		deps.StatFS = func(path string) (StatFSResult, error) {
			gotPath = path
			return StatFSResult{FreeBytes: 123456, TotalBytes: 987654}, nil
		}
	})
	h.setVaultDir(vaultDir)

	code, body, raw := h.dashboard()
	if code != 200 {
		t.Fatalf("GET /api/dashboard = %d, body %s", code, raw)
	}
	if gotPath != vaultDir {
		t.Errorf("StatFS path = %q, want %q", gotPath, vaultDir)
	}
	root := body.Health.VaultRoot
	if !root.Configured || !root.Available || root.FreeBytes != 123456 || root.TotalBytes != 987654 ||
		root.Error != "" {
		t.Errorf("vault_root = %+v", root)
	}
	// A configured vault with no tracks reports a numeric zero, not null.
	if body.Vault.SizeBytes == nil || *body.Vault.SizeBytes != 0 {
		t.Errorf("size_bytes = %v, want 0 for a configured empty vault", body.Vault.SizeBytes)
	}
}

func TestDashboardVaultRootUnavailableUsesFixedError(t *testing.T) {
	secret := errors.New("permission denied: /secret/vault/path")
	h := newDashboardHarnessWith(t, func(deps *Dependencies) {
		deps.StatFS = func(path string) (StatFSResult, error) {
			return StatFSResult{}, secret
		}
	})
	h.setVaultDir("/secret/vault/path")
	// Even with a readable absolute track file, size_bytes is null while the
	// vault root is unavailable.
	outside := t.TempDir()
	existing := filepath.Join(outside, "track.pl.mka")
	if err := os.WriteFile(existing, bytes.Repeat([]byte("z"), 7), 0o600); err != nil {
		t.Fatalf("write track: %v", err)
	}
	media := createVaultTestMedia(t, h, "Unavailable")
	insertVaultTestTrack(t, h, media, "g1", "pl", "dubbing", existing, nil, nil, nil)

	code, body, raw := h.dashboard()
	if code != 200 {
		t.Fatalf("GET /api/dashboard = %d, body %s", code, raw)
	}
	root := body.Health.VaultRoot
	if !root.Configured || root.Available || root.FreeBytes != 0 || root.TotalBytes != 0 {
		t.Errorf("vault_root = %+v, want configured+unavailable zeros", root)
	}
	if root.Error != vaultRootUnavailableError {
		t.Errorf("error = %q, want fixed sentence %q", root.Error, vaultRootUnavailableError)
	}
	if strings.Contains(root.Error, "secret") || strings.Contains(raw, "permission denied") {
		t.Errorf("raw statfs error leaked into response: %s", raw)
	}
	if body.Vault.SizeBytes != nil {
		t.Errorf("size_bytes = %d, want null when vault root is unavailable", *body.Vault.SizeBytes)
	}
}
