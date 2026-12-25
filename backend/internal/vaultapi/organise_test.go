package vaultapi

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Subject412/dubarr/backend/internal/store"
	"net/http"
	"testing"
)

// TestOrganisePreviewRendersIDs is U07's end-to-end path over HTTP: a movie
// whose vault_media row carries tmdb 129 previews the fixed canonical
// destination with role and language, and the arr target decides the folder.
func TestOrganisePreviewRendersIDs(t *testing.T) {
	h := newOrganiseHarness(t)
	movieID, movieFolder := h.media("movie", "Spirited Away", 2001, 129)
	h.arrTarget(movieID, nil, nil)
	h.track(movieID, movieFolder, "legacy name.pl.mka", "dubbing", "eac3", "5.1", "pl", nil, nil)

	status, plan, body := h.previewAll()
	if status != http.StatusOK {
		t.Fatalf("preview = %d %s", status, body)
	}
	if len(plan.Files) != 1 {
		t.Fatalf("files = %d, want 1: %s", len(plan.Files), body)
	}
	// No mirror row or persisted media row carries an IMDb id, so the
	// [imdb-...] group is omitted. The folder comes from the arr target.
	want := "movies/Spirited Away (2001)/Spirited Away (2001) [tmdb-129] [Dubbing] [Archival].pl.mka"
	if got := plan.Files[0].Destination; got != want {
		t.Fatalf("destination = %q, want %q", got, want)
	}
}

// TestOrganisePreviewUsesRoleAndPersistedIMDb pins the fixed destination: the
// persisted vault_media.imdb_id is rendered and the plan row's role becomes
// [Reference] instead of [Archival].
func TestOrganisePreviewUsesRoleAndPersistedIMDb(t *testing.T) {
	h := newOrganiseHarness(t)
	movieID, err := h.st.EnsureVaultMedia(context.Background(), store.VaultMediaRecord{
		MediaType: "movie", Title: "Persisted", Year: 2001, TMDBID: 129,
		IMDBID: "tt0245429", FolderPath: filepath.Join(h.vault, "movies", "Persisted (2001)"),
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia: %v", err)
	}
	h.arrTarget(movieID, nil, nil)
	folder := filepath.Join(h.vault, "movies", "Persisted (2001)")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("mkdir media folder: %v", err)
	}
	trackID, _ := h.track(movieID, folder,
		"old name.pl.mka", "standard", "eac3", "5.1", "pl", nil, nil)
	if _, err := h.st.DB.Exec(`UPDATE audio_tracks SET track_role = 'reference' WHERE id = ?`, trackID); err != nil {
		t.Fatalf("set reference role: %v", err)
	}

	status, plan, body := h.previewAll()
	if status != http.StatusOK {
		t.Fatalf("preview = %d %s", status, body)
	}
	if len(plan.Files) != 1 {
		t.Fatalf("files = %d, want 1: %s", len(plan.Files), body)
	}
	want := "movies/Persisted (2001)/Persisted (2001) [tmdb-129] [imdb-tt0245429] [Standard] [Reference].pl.mka"
	if got := plan.Files[0].Destination; got != want {
		t.Fatalf("destination = %q, want %q", got, want)
	}
}

// TestOrganisePreviewRefusesAMissingPrimaryID pins the render refusal: a row
// whose media lacks the required primary id returns 409 name_invalid naming the
// track, and nothing is written.
func TestOrganisePreviewRefusesAMissingPrimaryID(t *testing.T) {
	h := newOrganiseHarness(t)
	folder := filepath.Join(h.vault, "tvseries", "NoID (2008)")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("mkdir media folder: %v", err)
	}
	mediaID, err := h.st.EnsureVaultMedia(context.Background(), store.VaultMediaRecord{
		MediaType: "series", Title: "NoID", Year: 2008, TMDBID: 777,
		FolderPath: folder,
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia: %v", err)
	}
	season, episode := 1, 2
	showFolder := filepath.Join(h.tvRoot, "NoID (2008)")
	if _, err := h.st.DB.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, tmdb_id, title, year,
		  season_number, episode_number, media_folder_path, target_file_path,
		  eligibility_status, last_seen_at)
		 VALUES (?, 'episode', ?, 777, 'NoID', 2008, 1, 2, ?, ?, 'eligible', CURRENT_TIMESTAMP)`,
		h.instanceID, h.seq+1,
		showFolder, filepath.Join(showFolder, "Season 01", "S01E02.mkv")); err != nil {
		t.Fatalf("insert arr row: %v", err)
	}
	h.seq++
	trackID, source := h.track(mediaID, folder, "old name.pl.mka", "dubbing", "eac3", "5.1", "pl", &season, &episode)
	before := h.paths()

	status, _, body := h.previewAll()
	if status != http.StatusConflict {
		t.Fatalf("preview = %d %s, want 409 name_invalid", status, body)
	}
	failure := decodeFailure(t, body)
	if failure.Code != codeNameInvalid {
		t.Fatalf("failure code = %q, want %q (%s)", failure.Code, codeNameInvalid, body)
	}
	if !strings.Contains(failure.Message, "track "+strconv.FormatInt(trackID, 10)) {
		t.Errorf("message = %q, want it to name track %d", failure.Message, trackID)
	}
	if _, err := os.Stat(source); err != nil {
		t.Fatalf("failed preview moved the source: %v", err)
	}
	if !equalPaths(before, h.paths()) {
		t.Fatal("failed preview rewrote a track path")
	}
	if runs := h.runs(); len(runs) != 0 {
		t.Fatalf("failed preview wrote an audit run: %+v", runs)
	}
}
