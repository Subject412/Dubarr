package vaultapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
	"github.com/Subject412/dubarr/backend/internal/vaultpath"
)

// seedLibraryRoot records a library root on an arr mirror row: the vault
// projection reads its roots from arr_library_cache.root_folder_path now that
// storage.paths.media_roots has retired (ADR-0025). A fixture that configured a
// root but wrote no cache row would project outside_media_roots. The fixture
// instance created when no instance of that kind exists is disabled, so no test
// reaches the arr through it.
func seedLibraryRoot(t *testing.T, st *store.Store, mediaType, root string) {
	t.Helper()
	ctx := context.Background()
	kind := "radarr"
	if mediaType == "episode" {
		kind = "sonarr"
	}
	var instanceID int64
	err := st.DB.QueryRowContext(ctx,
		`SELECT id FROM arr_instances WHERE type = ? ORDER BY id LIMIT 1`, kind).Scan(&instanceID)
	if errors.Is(err, sql.ErrNoRows) {
		res, ierr := st.DB.ExecContext(ctx,
			`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
			 VALUES ('fixture-roots', ?, 'http://fixture.invalid', X'00', '0000', 0)`, kind)
		if ierr != nil {
			t.Fatalf("insert fixture arr instance: %v", ierr)
		}
		if instanceID, ierr = res.LastInsertId(); ierr != nil {
			t.Fatalf("fixture arr instance id: %v", ierr)
		}
	} else if err != nil {
		t.Fatalf("read arr instance: %v", err)
	}
	// 0006 makes (instance, media type, external_item_id) unique. Arr ids are
	// positive, so one below the current minimum is a free fixture id.
	if _, err := st.DB.ExecContext(ctx,
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, title, media_folder_path,
		  root_folder_path, eligibility_status)
		 VALUES (?, ?,
		         (SELECT COALESCE(MIN(external_item_id), 0) - 1
		            FROM arr_library_cache WHERE arr_instance_id = ? AND media_type = ?),
		         'fixture root', ?, ?, 'missing_target')`,
		instanceID, mediaType, instanceID, mediaType, root, root); err != nil {
		t.Fatalf("seed library root %s: %v", root, err)
	}
}

// layoutFixture is a vault with a configured vault_dir and the library roots the
// arr mirror recorded, plus the arr mirror rows the listing projects from.
type layoutFixture struct {
	t          *testing.T
	st         *store.Store
	mux        *http.ServeMux
	vault      string
	moviesRoot string
	tvRoot     string
	instanceID int64
	seq        int
}

func newLayoutFixture(t *testing.T) *layoutFixture {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	ctx := context.Background()
	f := &layoutFixture{t: t, st: st}
	f.vault = filepath.Join(t.TempDir(), "vault")
	f.moviesRoot = filepath.Join(t.TempDir(), "movies")
	f.tvRoot = filepath.Join(t.TempDir(), "tvseries")
	for _, dir := range []string{f.vault, f.moviesRoot, f.tvRoot} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}

	ss := settings.New(st.DB)
	if err := ss.Seed(ctx, t.TempDir()); err != nil {
		t.Fatalf("settings.Seed: %v", err)
	}
	paths, err := json.Marshal(settings.StoragePaths{VaultDir: f.vault})
	if err != nil {
		t.Fatalf("marshal storage paths: %v", err)
	}
	if err := ss.Set(ctx, settings.KeyStoragePaths, paths); err != nil {
		t.Fatalf("set storage.paths: %v", err)
	}

	res, err := st.DB.ExecContext(ctx,
		`INSERT INTO arr_instances (name, type, base_url, api_key_enc, api_key_last4, enabled)
		 VALUES ('arr', 'radarr', 'http://radarr:7878', 'enc', '0000', 1)`)
	if err != nil {
		t.Fatalf("insert arr instance: %v", err)
	}
	f.instanceID, err = res.LastInsertId()
	if err != nil {
		t.Fatalf("arr instance id: %v", err)
	}
	seedLibraryRoot(t, st, "movie", f.moviesRoot)
	seedLibraryRoot(t, st, "episode", f.tvRoot)

	f.mux = http.NewServeMux()
	RegisterRoutes(f.mux, Dependencies{
		DB:           st.DB,
		RequireAdmin: func(next http.Handler) http.Handler { return next },
	})
	return f
}

// write creates a file at vault/rel and returns its size.
func (f *layoutFixture) write(rel string) int64 {
	f.t.Helper()
	path := filepath.Join(f.vault, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	payload := []byte("vault payload:" + rel)
	if err := os.WriteFile(path, payload, 0o444); err != nil {
		f.t.Fatalf("write %s: %v", path, err)
	}
	return int64(len(payload))
}

// media seeds one vault_media row and returns its id.
func (f *layoutFixture) media(kind, title string, year int, externalID int64) int64 {
	f.t.Helper()
	id, err := f.st.EnsureVaultMedia(context.Background(), store.VaultMediaRecord{
		MediaType: kind, Title: title, Year: year,
		TMDBID: func() int64 {
			if kind == "movie" {
				return externalID
			}
			return 0
		}(),
		TVDBID: func() int64 {
			if kind == "series" {
				return externalID
			}
			return 0
		}(),
		FolderPath: filepath.Join(f.vault, "movies", fmt.Sprintf("%s (%d)", title, year)),
	})
	if err != nil {
		f.t.Fatalf("EnsureVaultMedia(%s): %v", title, err)
	}
	return id
}

// track records one archived track with the exact stored path shape the test
// wants (relative or legacy absolute). The file is written separately by write.
func (f *layoutFixture) track(mediaID int64, stored string, variant, codec, channels string) int64 {
	f.t.Helper()
	f.seq++
	id, err := f.st.RecordVaultTrack(context.Background(), store.VaultTrackRecord{
		VaultMediaID: mediaID,
		GroupUUID:    fmt.Sprintf("g-%d", f.seq),
		LangISO2:     "pl",
		Variant:      variant,
		FilePath:     stored,
		SHA256:       "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Codec:        codec,
		Channels:     channels,
		ChannelCount: 6,
	})
	if err != nil {
		f.t.Fatalf("RecordVaultTrack(%s): %v", stored, err)
	}
	return id
}

// target inserts the arr mirror row a movie's projection reads.
func (f *layoutFixture) target(title string, year, tmdb int64, mediaFolder, targetPath string) {
	f.t.Helper()
	f.seq++
	if _, err := f.st.DB.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, tmdb_id, title, year,
		  media_folder_path, target_file_path, eligibility_status, last_seen_at)
		 VALUES (?, 'movie', ?, ?, ?, ?, ?, ?, 'eligible', CURRENT_TIMESTAMP)`,
		f.instanceID, f.seq, tmdb, title, year, mediaFolder, targetPath); err != nil {
		f.t.Fatalf("insert arr row: %v", err)
	}
}

type layoutItem struct {
	ID            int64  `json:"id"`
	Filename      string `json:"filename"`
	FileSize      *int64 `json:"file_size"`
	Folder        string `json:"folder"`
	Path          string `json:"path"`
	ExpectedPath  string `json:"expected_path"`
	LocationState string `json:"location_state"`
	PathShape     string `json:"path_shape"`
}

type layoutResponse struct {
	Items             []layoutItem `json:"items"`
	NeedsOrganise     int          `json:"needs_organise"`
	NoArrTarget       int          `json:"no_arr_target"`
	OutsideMediaRoots int          `json:"outside_media_roots"`
}

func (f *layoutFixture) list() layoutResponse {
	f.t.Helper()
	rec := httptest.NewRecorder()
	f.mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/vault", nil))
	if rec.Code != http.StatusOK {
		f.t.Fatalf("GET /api/vault = %d %s", rec.Code, rec.Body.String())
	}
	var body layoutResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		f.t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return body
}

// TestListVaultProjectsTheArrLayout pins the P4 listing contract over a vault
// that mixes relative and legacy absolute rows: every row resolves to the same
// file, the expected path is projected from arr, and the four location states
// plus their counts are exact.
// TestProjectRowRendersTheFixedCanonicalName pins the projection the listing
// and Organise share: the stem is the fixed contract with the primary id,
// optional persisted IMDb id, variant and role, and codec/channels never appear.
func TestProjectRowRendersTheFixedCanonicalName(t *testing.T) {
	cfg := projectionConfig{
		vaultDir: "/vault",
		roots:    []string{"/media/movies"},
	}
	row := store.VaultTrackPlanRow{
		MediaType:          "movie",
		Title:              "Movie",
		Year:               2020,
		TMDBID:             42,
		IMDBID:             "tt0133093",
		Variant:            "standard",
		LangISO2:           "pl",
		FilePath:           "movies/Movie (2020)/Movie (2020) [Standard TRUEHD 7.1].pl.mka",
		ArrTargetPath:      "/media/movies/Movie (2020)/Movie (2020).mkv",
		ArrMediaFolderPath: "/media/movies/Movie (2020)",
	}

	_, got, failure, err := projectRow(cfg, row)
	if err != nil || failure != vaultpath.FailureNone {
		t.Fatalf("projectRow = %q/%v/%v", got, failure, err)
	}
	want := "movies/Movie (2020)/Movie (2020) [tmdb-42] [imdb-tt0133093] [Standard] [Archival].pl.mka"
	if got != want {
		t.Fatalf("projection = %q, want %q", got, want)
	}

	row.TrackRole = store.TrackRoleReference
	_, got, failure, err = projectRow(cfg, row)
	if err != nil || failure != vaultpath.FailureNone {
		t.Fatalf("projectRow(reference) = %q/%v/%v", got, failure, err)
	}
	wantReference := "movies/Movie (2020)/Movie (2020) [tmdb-42] [imdb-tt0133093] [Standard] [Reference].pl.mka"
	if got != wantReference {
		t.Fatalf("reference projection = %q, want %q", got, wantReference)
	}

	// A missing primary id is a render error, not a fallback name.
	row.TMDBID = 0
	if _, _, _, err := projectRow(cfg, row); err == nil {
		t.Fatal("projectRow without a primary id succeeded, want a render error")
	}
}

func TestListVaultProjectsTheArrLayout(t *testing.T) {
	f := newLayoutFixture(t)

	// 1. A relative row already at its projected path.
	shrekRel := "movies/Shrek (2001)/Shrek (2001) [tmdb-129] [Dubbing] [Archival].pl.mka"
	shrekSize := f.write(shrekRel)
	shrekID := f.media("movie", "Shrek", 2001, 129)
	f.target("Shrek", 2001, 129,
		filepath.Join(f.moviesRoot, "Shrek (2001)"),
		filepath.Join(f.moviesRoot, "Shrek (2001)", "f.mkv"))
	shrekTrack := f.track(shrekID, shrekRel, "dubbing", "eac3", "5.1")

	// 2. A legacy absolute row that needs organising: the file still sits in
	// the pre-arr folder, and its size must still resolve.
	akiraRel := "Akira (1988)/old.pl.mka"
	akiraSize := f.write(akiraRel)
	akiraAbs := filepath.Join(f.vault, akiraRel)
	akiraID := f.media("movie", "Akira", 1988, 301)
	f.target("Akira", 1988, 301,
		filepath.Join(f.moviesRoot, "Akira (1988)"),
		filepath.Join(f.moviesRoot, "Akira (1988)", "f.mkv"))
	akiraTrack := f.track(akiraID, akiraAbs, "dubbing", "eac3", "5.1")

	// 3. A relative row with no arr mirror row.
	untargetedRel := "movies/Untargeted (1999)/x.pl.mka"
	f.write(untargetedRel)
	untargetedID := f.media("movie", "Untargeted", 1999, 302)
	untargetedTrack := f.track(untargetedID, untargetedRel, "lektor", "ac3", "2.0")

	// 4. An arr target outside every configured media root.
	elsewhereRel := "Elsewhere (2020)/x.pl.mka"
	f.write(elsewhereRel)
	elsewhereID := f.media("movie", "Elsewhere", 2020, 303)
	f.target("Elsewhere", 2020, 303,
		"/elsewhere/Elsewhere (2020)",
		"/elsewhere/Elsewhere (2020)/f.mkv")
	elsewhereTrack := f.track(elsewhereID, elsewhereRel, "dubbing", "eac3", "5.1")

	// 5. A legacy absolute row already where it belongs: in place, but the
	// stored shape is still legacy_absolute.
	bothRel := "movies/Both (1999)/Both (1999) [tmdb-304] [Dubbing] [Archival].pl.mka"
	bothSize := f.write(bothRel)
	bothID := f.media("movie", "Both", 1999, 304)
	f.target("Both", 1999, 304,
		filepath.Join(f.moviesRoot, "Both (1999)"),
		filepath.Join(f.moviesRoot, "Both (1999)", "f.mkv"))
	bothTrack := f.track(bothID, filepath.Join(f.vault, bothRel), "dubbing", "eac3", "5.1")

	body := f.list()
	if len(body.Items) != 5 {
		t.Fatalf("items = %d, want 5", len(body.Items))
	}
	byID := make(map[int64]layoutItem, len(body.Items))
	for _, item := range body.Items {
		byID[item.ID] = item
	}

	// Every served path is vault-relative: a consumer must never receive an
	// absolute path for a relative row, and a legacy absolute row inside the
	// vault is shown relative to it.
	for _, item := range body.Items {
		if filepath.IsAbs(item.Path) {
			t.Errorf("track %d path = %q, want vault-relative", item.ID, item.Path)
		}
	}

	shrek := byID[shrekTrack]
	wantShrek := "movies/Shrek (2001)/Shrek (2001) [tmdb-129] [Dubbing] [Archival].pl.mka"
	if shrek.Path != shrekRel || shrek.ExpectedPath != wantShrek {
		t.Errorf("shrek paths = %q / %q, want %q", shrek.Path, shrek.ExpectedPath, wantShrek)
	}
	if shrek.LocationState != "in_place" || shrek.PathShape != "relative" {
		t.Errorf("shrek state = %q/%q", shrek.LocationState, shrek.PathShape)
	}
	if shrek.Folder != "movies/Shrek (2001)" || shrek.Filename != filepath.Base(shrekRel) {
		t.Errorf("shrek folder/filename = %q/%q", shrek.Folder, shrek.Filename)
	}
	if shrek.FileSize == nil || *shrek.FileSize != shrekSize {
		t.Errorf("shrek size = %v, want %d", shrek.FileSize, shrekSize)
	}

	akira := byID[akiraTrack]
	wantAkira := "movies/Akira (1988)/Akira (1988) [tmdb-301] [Dubbing] [Archival].pl.mka"
	if akira.Path != akiraRel || akira.ExpectedPath != wantAkira {
		t.Errorf("akira paths = %q / %q, want %q", akira.Path, akira.ExpectedPath, wantAkira)
	}
	if akira.LocationState != "needs_organise" || akira.PathShape != "legacy_absolute" {
		t.Errorf("akira state = %q/%q", akira.LocationState, akira.PathShape)
	}
	if akira.Folder != "Akira (1988)" {
		t.Errorf("akira folder = %q", akira.Folder)
	}
	if akira.FileSize == nil || *akira.FileSize != akiraSize {
		t.Errorf("akira size = %v, want %d (a legacy absolute row must still stat)", akira.FileSize, akiraSize)
	}

	untargeted := byID[untargetedTrack]
	if untargeted.LocationState != "no_arr_target" || untargeted.ExpectedPath != "" {
		t.Errorf("untargeted = %+v, want no_arr_target with no expected path", untargeted)
	}
	if untargeted.PathShape != "relative" {
		t.Errorf("untargeted path shape = %q", untargeted.PathShape)
	}

	elsewhere := byID[elsewhereTrack]
	if elsewhere.LocationState != "outside_media_roots" || elsewhere.ExpectedPath != "" {
		t.Errorf("elsewhere = %+v, want outside_media_roots with no expected path", elsewhere)
	}

	both := byID[bothTrack]
	if both.LocationState != "in_place" || both.PathShape != "legacy_absolute" {
		t.Errorf("both state = %q/%q, want in_place/legacy_absolute", both.LocationState, both.PathShape)
	}
	if both.Path != bothRel || both.ExpectedPath != bothRel || both.FileSize == nil || *both.FileSize != bothSize {
		t.Errorf("both = %+v, want path %q and size %d", both, bothRel, bothSize)
	}

	if body.NeedsOrganise != 1 || body.NoArrTarget != 1 || body.OutsideMediaRoots != 1 {
		t.Errorf("counts = needs %d, no target %d, outside %d; want 1/1/1",
			body.NeedsOrganise, body.NoArrTarget, body.OutsideMediaRoots)
	}
}

// TestListVaultReportsNullSizeForAFileGoneFromDisk pins the second "unknown"
// size: a resolvable row whose file was deleted still lists (HTTP 200) with a
// null size rather than a fabricated 0.
func TestListVaultReportsNullSizeForAFileGoneFromDisk(t *testing.T) {
	f := newLayoutFixture(t)

	goneRel := "movies/Gone (2020)/gone.pl.mka"
	f.write(goneRel)
	goneID := f.media("movie", "Gone", 2020, 405)
	goneTrack := f.track(goneID, goneRel, "dubbing", "eac3", "5.1")
	if err := os.Remove(filepath.Join(f.vault, goneRel)); err != nil {
		t.Fatalf("remove %s: %v", goneRel, err)
	}

	body := f.list()
	if len(body.Items) != 1 {
		t.Fatalf("items = %d, want 1", len(body.Items))
	}
	item := body.Items[0]
	if item.ID != goneTrack {
		t.Fatalf("item id = %d, want %d", item.ID, goneTrack)
	}
	if item.FileSize != nil {
		t.Errorf("file_size = %d, want null for a deleted file", *item.FileSize)
	}
	if item.Filename != filepath.Base(goneRel) {
		t.Errorf("filename = %q, want %q", item.Filename, filepath.Base(goneRel))
	}
}

// TestListVaultUsesFixedNamingRoleAndPersistedIMDb pins the fixed contract in
// the listing: canonical names are in_place with the tmdb/tvdb, variant, role
// and language groups; an old template name is needs_organise and untouched;
// a missing primary id is a render error reported as needs_organise; and a
// persisted vault_media.imdb_id keeps its [imdb-...] bracket.
func TestListVaultUsesFixedNamingRoleAndPersistedIMDb(t *testing.T) {
	f := newLayoutFixture(t)

	// 1. Movie with a persisted IMDb id and a reference role, at its canonical name.
	movieID, err := f.st.EnsureVaultMedia(context.Background(), store.VaultMediaRecord{
		MediaType: "movie", Title: "Persisted", Year: 2001, TMDBID: 500,
		IMDBID: "tt0000500", FolderPath: filepath.Join(f.vault, "movies", "Persisted (2001)"),
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia(movie): %v", err)
	}
	f.target("Persisted", 2001, 500,
		filepath.Join(f.moviesRoot, "Persisted (2001)"),
		filepath.Join(f.moviesRoot, "Persisted (2001)", "f.mkv"))
	movieRel := "movies/Persisted (2001)/Persisted (2001) [tmdb-500] [imdb-tt0000500] [Dubbing] [Reference].pl.mka"
	f.write(movieRel)
	movieTrack := f.track(movieID, movieRel, "dubbing", "eac3", "5.1")
	if _, err := f.st.DB.Exec(`UPDATE audio_tracks SET track_role = 'reference' WHERE id = ?`, movieTrack); err != nil {
		t.Fatalf("set reference role: %v", err)
	}

	// 2. Episode at its canonical name with the tvdb id.
	episodeID, err := f.st.EnsureVaultMedia(context.Background(), store.VaultMediaRecord{
		MediaType: "series", Title: "Show", Year: 2005, TVDBID: 600,
		FolderPath: filepath.Join(f.vault, "tvseries", "Show (2005)"),
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia(series): %v", err)
	}
	episodeFolder := filepath.Join(f.tvRoot, "Show (2005)")
	if _, err := f.st.DB.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, tvdb_id, title, year,
		  season_number, episode_number, media_folder_path, target_file_path,
		  eligibility_status, last_seen_at)
		 VALUES (?, 'episode', ?, 600, 'Show', 2005, 1, 2, ?, ?, 'eligible', CURRENT_TIMESTAMP)`,
		f.instanceID, f.seq+1,
		episodeFolder, filepath.Join(episodeFolder, "Season 01", "S01E02.mkv")); err != nil {
		t.Fatalf("insert episode arr row: %v", err)
	}
	f.seq++
	season, episode := 1, 2
	episodeRel := "tvseries/Show (2005)/Season 01/Show - S01E02 [tvdb-600] [Lektor] [Archival].pl.mka"
	f.write(episodeRel)
	episodeTrack, err := f.st.RecordVaultTrack(context.Background(), store.VaultTrackRecord{
		VaultMediaID: episodeID, SeasonNumber: &season, EpisodeNumber: &episode,
		GroupUUID: fmt.Sprintf("g-%d", f.seq), LangISO2: "pl", Variant: "lektor",
		FilePath: episodeRel, SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Codec: "eac3", Channels: "2.0", ChannelCount: 2,
	})
	if err != nil {
		t.Fatalf("RecordVaultTrack(episode): %v", err)
	}

	// 3. An old template-named row is needs_organise without any disk change.
	oldID := f.media("movie", "OldFilm", 1999, 700)
	f.target("OldFilm", 1999, 700,
		filepath.Join(f.moviesRoot, "OldFilm (1999)"),
		filepath.Join(f.moviesRoot, "OldFilm (1999)", "f.mkv"))
	oldRel := "movies/OldFilm (1999)/OldFilm (1999) [Dubbing EAC3 5.1].pl.mka"
	f.write(oldRel)
	oldTrack := f.track(oldID, oldRel, "dubbing", "eac3", "5.1")

	// 4. A row whose media lacks the required primary id cannot render a name.
	noID, err := f.st.EnsureVaultMedia(context.Background(), store.VaultMediaRecord{
		MediaType: "series", Title: "NoID", Year: 2008, TMDBID: 800,
		FolderPath: filepath.Join(f.vault, "tvseries", "NoID (2008)"),
	})
	if err != nil {
		t.Fatalf("EnsureVaultMedia(no id): %v", err)
	}
	noIDFolder := filepath.Join(f.tvRoot, "NoID (2008)")
	if _, err := f.st.DB.Exec(
		`INSERT INTO arr_library_cache
		 (arr_instance_id, media_type, external_item_id, tmdb_id, title, year,
		  season_number, episode_number, media_folder_path, target_file_path,
		  eligibility_status, last_seen_at)
		 VALUES (?, 'episode', ?, 800, 'NoID', 2008, 3, 4, ?, ?, 'eligible', CURRENT_TIMESTAMP)`,
		f.instanceID, f.seq+1,
		noIDFolder, filepath.Join(noIDFolder, "Season 03", "S03E04.mkv")); err != nil {
		t.Fatalf("insert no-id arr row: %v", err)
	}
	f.seq++
	noSeason, noEpisode := 3, 4
	noIDRel := "tvseries/NoID (2008)/old.pl.mka"
	f.write(noIDRel)
	if _, err := f.st.RecordVaultTrack(context.Background(), store.VaultTrackRecord{
		VaultMediaID: noID, SeasonNumber: &noSeason, EpisodeNumber: &noEpisode,
		GroupUUID: fmt.Sprintf("g-%d", f.seq), LangISO2: "pl", Variant: "dubbing",
		FilePath: noIDRel, SHA256: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
		Codec: "eac3", Channels: "5.1", ChannelCount: 6,
	}); err != nil {
		t.Fatalf("RecordVaultTrack(no id): %v", err)
	}

	body := f.list()
	if len(body.Items) != 4 {
		t.Fatalf("items = %d, want 4", len(body.Items))
	}
	byID := make(map[int64]layoutItem, len(body.Items))
	for _, item := range body.Items {
		byID[item.ID] = item
	}

	movie := byID[movieTrack]
	wantMovie := "movies/Persisted (2001)/Persisted (2001) [tmdb-500] [imdb-tt0000500] [Dubbing] [Reference].pl.mka"
	if movie.ExpectedPath != wantMovie || movie.LocationState != "in_place" {
		t.Errorf("persisted movie = expected %q state %q, want %q/in_place",
			movie.ExpectedPath, movie.LocationState, wantMovie)
	}

	ep := byID[episodeTrack]
	wantEpisode := "tvseries/Show (2005)/Season 01/Show - S01E02 [tvdb-600] [Lektor] [Archival].pl.mka"
	if ep.ExpectedPath != wantEpisode || ep.LocationState != "in_place" {
		t.Errorf("episode = expected %q state %q, want %q/in_place",
			ep.ExpectedPath, ep.LocationState, wantEpisode)
	}

	old := byID[oldTrack]
	wantOld := "movies/OldFilm (1999)/OldFilm (1999) [tmdb-700] [Dubbing] [Archival].pl.mka"
	if old.ExpectedPath != wantOld || old.LocationState != "needs_organise" {
		t.Errorf("old template row = expected %q state %q, want %q/needs_organise",
			old.ExpectedPath, old.LocationState, wantOld)
	}
	if _, err := os.Stat(filepath.Join(f.vault, oldRel)); err != nil {
		t.Errorf("listing moved the old template file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(f.vault, wantOld)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("listing created the canonical path: %v", err)
	}

	var noIDItem *layoutItem
	for i := range body.Items {
		if body.Items[i].Path == noIDRel {
			noIDItem = &body.Items[i]
		}
	}
	if noIDItem == nil {
		t.Fatalf("missing-primary-id row absent from %+v", body.Items)
	}
	if noIDItem.ExpectedPath != "" || noIDItem.LocationState != "needs_organise" {
		t.Errorf("missing primary id = expected %q state %q, want empty/needs_organise",
			noIDItem.ExpectedPath, noIDItem.LocationState)
	}
	if body.NeedsOrganise != 2 || body.NoArrTarget != 0 || body.OutsideMediaRoots != 0 {
		t.Errorf("counts = needs %d no-target %d outside %d, want 2/0/0",
			body.NeedsOrganise, body.NoArrTarget, body.OutsideMediaRoots)
	}
}
