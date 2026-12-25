// Vault Import HTTP API (Part B, B2).
//
// Vault Import scans the one configured vault root read-only, matches canonical
// .mka files against the arr mirror, previews selectable rows with optional
// mirror-only manual matches, and rebuilds vault_media / vault_sets /
// audio_tracks per selected file in its own transaction. It never renames,
// moves or writes a vault file; apply only hashes and probes it read-only.
package vaultapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Subject412/dubarr/backend/internal/extract"
	"github.com/Subject412/dubarr/backend/internal/naming"
	"github.com/Subject412/dubarr/backend/internal/settings"
	"github.com/Subject412/dubarr/backend/internal/store"
	"github.com/Subject412/dubarr/backend/internal/vaultpath"
)

// Precondition reason codes. These are a closed vocabulary the UI translates.
const (
	importReasonArrNotConfigured   = "arr_not_configured"
	importReasonLibraryNotSynced   = "library_not_synced"
	importReasonVaultNotConfigured = "vault_not_configured"
)

// Link hints for the setup reasons.
const (
	importLinkConnections = "settings-connections"
	importLinkLibrary     = "library-refresh"
	importLinkStorage     = "settings-storage"
)

// Scan row statuses.
const (
	importRowMatched           = "matched"
	importRowNotInMirror       = "not_in_mirror"
	importRowManual            = "manual"
	importRowAlreadyInVault    = "already_in_vault"
	importRowDuplicateConflict = "duplicate_conflict"
	importRowUnimportable      = "unimportable"
)

// Scan/apply reason and warning codes.
const (
	importReasonPathExists         = "path_exists"
	importReasonMemberExists       = "member_exists"
	importReasonMatchNotFound      = "match_not_in_mirror"
	importReasonMediaTypeMismatch  = "match_media_type_mismatch"
	importReasonDuplicateConflict  = "duplicate_conflict"
	importWarningFilenameDisagrees = "filename_disagrees"
)

// Apply per-row failure codes.
const (
	importCodeChangedSincePreview = "changed_since_preview"
	importCodeUnimportable        = "unimportable"
	importCodeProbeFailed         = "probe_failed"
	importCodeAmbiguousAudio      = "ambiguous_audio"
	importCodeReadFailed          = "read_failed"
	importCodeImportFailed        = "import_failed"
)

// Apply result statuses.
const (
	importResultImported = "imported"
	importResultFailed   = "failed"
)

type importReason struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Link    string `json:"link,omitempty"`
}

type importStatusResponse struct {
	Ready     bool           `json:"ready"`
	VaultRoot string         `json:"vault_root"`
	Reasons   []importReason `json:"reasons"`
}

type importOverride struct {
	Path      string `json:"path"`
	MediaType string `json:"media_type"`
	TMDBID    int64  `json:"tmdb_id,omitempty"`
	TVDBID    int64  `json:"tvdb_id,omitempty"`
}

type importScanRequest struct {
	Overrides []importOverride `json:"overrides"`
}

type importParsed struct {
	MediaType string `json:"media_type"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	Season    *int   `json:"season"`
	Episode   *int   `json:"episode"`
	TMDBID    int64  `json:"tmdb_id"`
	TVDBID    int64  `json:"tvdb_id"`
	IMDBID    string `json:"imdb_id"`
	Variant   string `json:"variant"`
	Role      string `json:"role"`
	LangISO2  string `json:"lang_iso2"`
}

type importMediaPreview struct {
	MediaType            string `json:"media_type"`
	Title                string `json:"title"`
	Year                 int    `json:"year"`
	TMDBID               int64  `json:"tmdb_id"`
	TVDBID               int64  `json:"tvdb_id"`
	IMDBID               string `json:"imdb_id"`
	OriginalLanguageISO2 string `json:"original_language_iso2"`
	VaultFolderPath      string `json:"vault_folder_path"`
}

type importRow struct {
	Path            string              `json:"path"`
	Size            int64               `json:"size"`
	MtimeNS         int64               `json:"mtime_ns"`
	Status          string              `json:"status"`
	Reason          string              `json:"reason"`
	Selectable      bool                `json:"selectable"`
	Recommended     bool                `json:"recommended"`
	Warning         string              `json:"warning"`
	Parsed          *importParsed       `json:"parsed"`
	VaultMedia      *importMediaPreview `json:"vault_media"`
	ExistingTrackID *int64              `json:"existing_track_id"`
}

type importScanResponse struct {
	VaultRoot string      `json:"vault_root"`
	Rows      []importRow `json:"rows"`
}

type importApplyMatch struct {
	MediaType string `json:"media_type"`
	TMDBID    int64  `json:"tmdb_id,omitempty"`
	TVDBID    int64  `json:"tvdb_id,omitempty"`
}

type importApplyRow struct {
	Path    string            `json:"path"`
	Size    int64             `json:"size"`
	MtimeNS int64             `json:"mtime_ns"`
	Match   *importApplyMatch `json:"match"`
}

type importApplyRequest struct {
	Rows []importApplyRow `json:"rows"`
}

type importApplyResult struct {
	Path         string `json:"path"`
	Status       string `json:"status"`
	Code         string `json:"code,omitempty"`
	Message      string `json:"message,omitempty"`
	TrackID      int64  `json:"track_id,omitempty"`
	VaultMediaID int64  `json:"vault_media_id,omitempty"`
	SetID        int64  `json:"set_id,omitempty"`
}

type importApplyResponse struct {
	Results  []importApplyResult `json:"results"`
	Imported int                 `json:"imported"`
	Failed   int                 `json:"failed"`
}

type importConflictBody struct {
	Code  string `json:"code"`
	Error string `json:"error"`
	Link  string `json:"link,omitempty"`
}

type importPreconditions struct {
	// vaultDir is the configured storage.paths.vault_dir (the projection's
	// lexical spelling); vaultRoot is its EvalSymlinks-resolved absolute path.
	vaultDir  string
	vaultRoot string
	// displayRoot is path shown to the client: resolved when usable, otherwise
	// the configured value (or empty when unset).
	displayRoot string
	reasons     []importReason
}

// importPreconditions evaluates the one precondition set shared by status,
// scan and apply: enabled arr connection + cached library row (B1 readiness)
// and a configured, existing, resolvable vault root. It deliberately ignores
// arr_instances.last_sync_ok/last_sync_error.
func (s *Service) importPreconditions(ctx context.Context) (importPreconditions, error) {
	pc := importPreconditions{reasons: []importReason{}}
	readiness, err := s.store.VaultImportReadiness(ctx)
	if err != nil {
		return pc, err
	}

	var vaultReason string
	raw, ok, err := s.settings.Get(ctx, settings.KeyStoragePaths)
	if err != nil {
		return pc, err
	}
	if !ok {
		vaultReason = "storage.paths.vault_dir is not configured"
	} else {
		var paths settings.StoragePaths
		if err := json.Unmarshal(raw, &paths); err != nil {
			vaultReason = fmt.Sprintf("%s is not readable: %v", settings.KeyStoragePaths, err)
		} else {
			dir := strings.TrimSpace(paths.VaultDir)
			if dir == "" {
				vaultReason = "storage.paths.vault_dir is not configured"
			} else {
				pc.vaultDir = dir
				pc.displayRoot = dir
				root, resolveErr := filepath.EvalSymlinks(dir)
				if resolveErr != nil {
					vaultReason = fmt.Sprintf("the vault folder %s is not usable: %v", dir, resolveErr)
				} else if info, statErr := os.Stat(root); statErr != nil || !info.IsDir() {
					vaultReason = fmt.Sprintf("the vault folder %s is not usable: not a directory", dir)
				} else {
					pc.vaultRoot = root
					pc.displayRoot = root
				}
			}
		}
	}

	if !readiness.ArrConfigured {
		pc.reasons = append(pc.reasons, importReason{
			Code:    importReasonArrNotConfigured,
			Message: "Configure an enabled Radarr or Sonarr connection before importing into the vault",
			Link:    importLinkConnections,
		})
	}
	if !readiness.LibrarySynced {
		pc.reasons = append(pc.reasons, importReason{
			Code:    importReasonLibraryNotSynced,
			Message: "Sync the library from Radarr or Sonarr so titles can be matched",
			Link:    importLinkLibrary,
		})
	}
	if vaultReason != "" {
		pc.reasons = append(pc.reasons, importReason{
			Code:    importReasonVaultNotConfigured,
			Message: vaultReason,
			Link:    importLinkStorage,
		})
	}
	return pc, nil
}

// requireImportStore and requireImportSettings keep each handler's 503
// behaviour identical to the rest of vaultapi.
func (s *Service) requireImportStore(w http.ResponseWriter) bool {
	if s.store == nil || s.store.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "vault store is not configured")
		return false
	}
	return true
}

func (s *Service) requireImportSettings(w http.ResponseWriter) bool {
	if s.settings == nil {
		writeError(w, http.StatusServiceUnavailable, "settings are not configured")
		return false
	}
	return true
}

// importReady guards scan/apply: it returns the preconditions only when every
// reason is clear, otherwise it writes the 409 carrying the same first reason
// and message as GET status.
func (s *Service) importReady(w http.ResponseWriter, r *http.Request) (importPreconditions, bool) {
	pc, err := s.importPreconditions(r.Context())
	if err != nil {
		slog.Error("vault import: precondition check failed", "component", "vault-import", "error", err)
		writeError(w, http.StatusInternalServerError, "could not check vault import readiness")
		return pc, false
	}
	if len(pc.reasons) > 0 {
		first := pc.reasons[0]
		writeJSON(w, http.StatusConflict, importConflictBody{
			Code:  first.Code,
			Error: first.Message,
			Link:  first.Link,
		})
		return pc, false
	}
	return pc, true
}

// handleImportStatus reports readiness plus the configured vault root. It never
// fails on an unready precondition: it answers 200 with the reasons.
func (s *Service) handleImportStatus(w http.ResponseWriter, r *http.Request) {
	if !s.requireImportStore(w) || !s.requireImportSettings(w) {
		return
	}
	pc, err := s.importPreconditions(r.Context())
	if err != nil {
		slog.Error("vault import: status check failed", "component", "vault-import", "error", err)
		writeError(w, http.StatusInternalServerError, "could not check vault import readiness")
		return
	}
	writeJSON(w, http.StatusOK, importStatusResponse{
		Ready:     len(pc.reasons) == 0,
		VaultRoot: pc.displayRoot,
		Reasons:   pc.reasons,
	})
}

// handleImportSearchTitles serves the mirror-only manual-match picker. It makes
// no arr network call.
func (s *Service) handleImportSearchTitles(w http.ResponseWriter, r *http.Request) {
	if !s.requireImportStore(w) {
		return
	}
	items, err := s.store.SearchVaultImportTitles(r.Context(), r.URL.Query().Get("q"), store.MatchTitleSearchLimit)
	if err != nil {
		slog.Error("vault import: title search failed", "component", "vault-import", "error", err)
		writeError(w, http.StatusInternalServerError, "could not search the library mirror")
		return
	}
	if items == nil {
		items = []store.VaultImportSearchItem{}
	}
	writeJSON(w, http.StatusOK, struct {
		Items []store.VaultImportSearchItem `json:"items"`
	}{Items: items})
}

// importIdentity is the resolved media identity for one scanned file.
type importIdentity struct {
	status       string
	resolved     bool
	hasMirror    bool
	warning      string
	reason       string
	media        store.VaultMediaRecord
	mediaPreview importMediaPreview
	origLang     string
	season       *int
	episode      *int
	lang         string
	variant      string
}

type importCandidate struct {
	row       importRow
	abs       string
	memberKey string
}

// handleImportScan walks the configured vault root read-only and returns one
// preview row for every regular .mka file found.
func (s *Service) handleImportScan(w http.ResponseWriter, r *http.Request) {
	if !s.requireImportStore(w) || !s.requireImportSettings(w) {
		return
	}
	var req importScanRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pc, ok := s.importReady(w, r)
	if !ok {
		return
	}
	roots, err := s.store.DistinctLibraryRoots(r.Context())
	if err != nil {
		slog.Error("vault import: library roots read failed", "component", "vault-import", "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the library roots")
		return
	}
	rows, err := s.scanImportVault(r.Context(), pc, roots, req.Overrides)
	if err != nil {
		slog.Error("vault import: scan failed", "component", "vault-import", "error", err)
		writeError(w, http.StatusInternalServerError, "could not scan the vault")
		return
	}
	writeJSON(w, http.StatusOK, importScanResponse{
		VaultRoot: pc.displayRoot,
		Rows:      rows,
	})
}

type importFoundFile struct {
	rel   string
	abs   string
	size  int64
	mtime int64
}

func importWithinRoot(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func (s *Service) scanImportVault(ctx context.Context, pc importPreconditions, roots []string, overrides []importOverride) ([]importRow, error) {
	overrideByPath := make(map[string]importOverride, len(overrides))
	for _, o := range overrides {
		p := filepath.Clean(strings.TrimSpace(o.Path))
		if p == "" || p == "." || filepath.IsAbs(p) {
			continue
		}
		overrideByPath[p] = o
	}

	var files []importFoundFile
	walkErr := filepath.WalkDir(pc.vaultRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == pc.vaultRoot {
				return err
			}
			return nil
		}
		if d.IsDir() {
			if path == pc.vaultRoot {
				return nil
			}
			name := d.Name()
			if name == ".trash" || strings.HasPrefix(name, ".") {
				return fs.SkipDir
			}
			return nil
		}
		name := d.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, naming.VaultSuffix) {
			return nil
		}
		info, statErr := os.Lstat(path)
		if statErr != nil {
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return nil
		}
		resolved, resolveErr := filepath.EvalSymlinks(path)
		if resolveErr != nil || !importWithinRoot(pc.vaultRoot, resolved) {
			return nil
		}
		rel, relErr := filepath.Rel(pc.vaultRoot, path)
		if relErr != nil {
			return nil
		}
		rel = filepath.Clean(rel)
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil
		}
		files = append(files, importFoundFile{
			rel: rel, abs: path, size: info.Size(), mtime: info.ModTime().UnixNano(),
		})
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })

	candidates := make([]importCandidate, 0, len(files))
	for _, f := range files {
		row := importRow{
			Path:    f.rel,
			Size:    f.size,
			MtimeNS: f.mtime,
		}
		parsed, parseErr := naming.Parse(filepath.Base(f.rel))
		if parseErr != nil {
			row.Status = importRowUnimportable
			row.Reason = parseErr.Error()
			candidates = append(candidates, importCandidate{row: row, abs: f.abs})
			continue
		}
		row.Parsed = importParsedPayload(parsed)
		var override *importOverride
		if o, ok := overrideByPath[f.rel]; ok {
			oCopy := o
			override = &oCopy
		}
		ident, err := s.resolveImportIdentity(ctx, parsed, override, pc, roots, f.rel)
		if err != nil {
			return nil, err
		}
		if ident.resolved {
			preview := ident.mediaPreview
			row.VaultMedia = &preview
		}
		row.Status = ident.status
		row.Warning = ident.warning
		if !ident.resolved {
			row.Reason = ident.reason
			candidates = append(candidates, importCandidate{row: row, abs: f.abs})
			continue
		}
		switch ident.status {
		case importRowMatched:
			row.Selectable = true
			row.Recommended = true
		case importRowNotInMirror, importRowManual:
			row.Selectable = true
			row.Recommended = false
		}

		// Collision with the catalogue: path first, then member key.
		owner, found, err := s.importPathOwner(ctx, pc, f.rel, f.abs)
		if err != nil {
			return nil, err
		}
		if found {
			row.Status = importRowAlreadyInVault
			row.Reason = importReasonPathExists
			row.Selectable = false
			row.Recommended = false
			if owner.TrackID > 0 {
				trackID := owner.TrackID
				row.ExistingTrackID = &trackID
			}
			candidates = append(candidates, importCandidate{row: row, abs: f.abs})
			continue
		}
		if memberFound, err := s.importMemberCollision(ctx, ident); err != nil {
			return nil, err
		} else if memberFound != nil {
			row.Status = importRowAlreadyInVault
			row.Reason = importReasonMemberExists
			row.Selectable = false
			row.Recommended = false
			if memberFound.TrackID > 0 {
				trackID := memberFound.TrackID
				row.ExistingTrackID = &trackID
			}
			candidates = append(candidates, importCandidate{row: row, abs: f.abs})
			continue
		}

		key := importMemberKeyString(ident.media.MediaType, ident.media.TMDBID, ident.media.TVDBID,
			ident.season, ident.episode, ident.lang, ident.variant)
		candidates = append(candidates, importCandidate{row: row, abs: f.abs, memberKey: key})
	}

	// Duplicate conflicts among the scanned files themselves.
	byMember := make(map[string][]int)
	byPath := make(map[string][]int)
	for i := range candidates {
		byPath[candidates[i].row.Path] = append(byPath[candidates[i].row.Path], i)
		if candidates[i].row.Selectable && candidates[i].memberKey != "" {
			byMember[candidates[i].memberKey] = append(byMember[candidates[i].memberKey], i)
		}
	}
	markDuplicate := func(idxs []int) {
		if len(idxs) < 2 {
			return
		}
		for _, idx := range idxs {
			row := &candidates[idx].row
			row.Status = importRowDuplicateConflict
			row.Reason = importReasonDuplicateConflict
			row.Selectable = false
			row.Recommended = false
		}
	}
	for _, idxs := range byMember {
		markDuplicate(idxs)
	}
	for _, idxs := range byPath {
		markDuplicate(idxs)
	}

	rows := make([]importRow, 0, len(candidates))
	for _, c := range candidates {
		rows = append(rows, c.row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Path < rows[j].Path })
	return rows, nil
}

func importParsedPayload(p naming.Parsed) *importParsed {
	out := &importParsed{
		MediaType: p.MediaType,
		Title:     p.Title,
		Year:      p.Year,
		TMDBID:    int64(p.TMDBID),
		TVDBID:    int64(p.TVDBID),
		IMDBID:    p.IMDBID,
		Variant:   p.Variant,
		Role:      p.Role,
		LangISO2:  p.LangISO2,
	}
	if p.MediaType == "series" {
		season := p.Season
		episode := p.Episode
		out.Season = &season
		out.Episode = &episode
	}
	return out
}

func importSeasonEpisode(parsed naming.Parsed) (*int, *int) {
	if parsed.MediaType != "series" {
		return nil, nil
	}
	season := parsed.Season
	episode := parsed.Episode
	return &season, &episode
}

func importPreviewFromMedia(m store.VaultMediaRecord) importMediaPreview {
	return importMediaPreview{
		MediaType:            m.MediaType,
		Title:                m.Title,
		Year:                 m.Year,
		TMDBID:               m.TMDBID,
		TVDBID:               m.TVDBID,
		IMDBID:               m.IMDBID,
		OriginalLanguageISO2: m.OriginalLanguageISO2,
		VaultFolderPath:      m.FolderPath,
	}
}

// importMediaFromMirror builds the catalogue media record from a mirror row,
// projecting vault_folder_path from the arr layout and falling back to the
// scanned file's relative folder when projection fails or roots are absent.
func importMediaFromMirror(m store.VaultImportMirrorRow, vaultDir string, roots []string, rel string) store.VaultMediaRecord {
	folder := vaultFolder(filepath.Clean(rel))
	if proj, failure := vaultpath.Folder(vaultDir, m.TargetFilePath, m.MediaFolderPath, roots); failure == vaultpath.FailureNone && proj.TitleFolder != "" {
		folder = proj.TitleFolder
	}
	media := store.VaultMediaRecord{
		MediaType:            m.MediaType,
		Title:                m.Title,
		Year:                 m.Year,
		IMDBID:               m.IMDBID,
		OriginalLanguageISO2: m.OriginalLanguageISO2,
		FolderPath:           folder,
	}
	if m.MediaType == "movie" {
		media.TMDBID = m.TMDBID
	} else {
		media.TVDBID = m.TVDBID
	}
	return media
}

// importOrphanMedia builds the media record from canonical filename fields: a
// movie keeps its year and tmdb id, a series its tvdb id, and both keep the
// parsed IMDb id and the file's relative folder.
func importOrphanMedia(p naming.Parsed, rel string) store.VaultMediaRecord {
	media := store.VaultMediaRecord{
		MediaType:  p.MediaType,
		Title:      p.Title,
		IMDBID:     p.IMDBID,
		FolderPath: vaultFolder(filepath.Clean(rel)),
	}
	if p.MediaType == "movie" {
		media.Year = p.Year
		media.TMDBID = int64(p.TMDBID)
	} else {
		media.TVDBID = int64(p.TVDBID)
	}
	return media
}

// resolveImportIdentity resolves one parsed filename to a mirror media row (auto
// or manual override) or to an orphan from filename fields. An override that
// does not resolve keeps status "manual" with selectable=false.
func (s *Service) resolveImportIdentity(ctx context.Context, parsed naming.Parsed, override *importOverride, pc importPreconditions, roots []string, rel string) (importIdentity, error) {
	season, episode := importSeasonEpisode(parsed)
	id := importIdentity{
		season:  season,
		episode: episode,
		lang:    parsed.LangISO2,
		variant: parsed.Variant,
	}
	if override != nil {
		id.status = importRowManual
		mt := override.MediaType
		if mt != parsed.MediaType || (mt != "movie" && mt != "series") {
			id.reason = importReasonMediaTypeMismatch
			id.warning = importWarningFilenameDisagrees
			return id, nil
		}
		var (
			mirror store.VaultImportMirrorRow
			found  bool
			err    error
		)
		if mt == "movie" {
			mirror, found, err = s.store.VaultImportMovieByTMDB(ctx, override.TMDBID)
		} else {
			mirror, found, err = s.store.VaultImportSeriesByTVDB(ctx, override.TVDBID)
		}
		if err != nil {
			return id, err
		}
		if !found {
			id.reason = importReasonMatchNotFound
			id.warning = importWarningFilenameDisagrees
			return id, nil
		}
		id.resolved = true
		id.hasMirror = true
		id.origLang = mirror.OriginalLanguageISO2
		id.media = importMediaFromMirror(mirror, pc.vaultDir, roots, rel)
		id.mediaPreview = importPreviewFromMedia(id.media)
		differs := false
		if parsed.MediaType == "movie" {
			differs = int64(parsed.TMDBID) != mirror.TMDBID
		} else {
			differs = int64(parsed.TVDBID) != mirror.TVDBID
		}
		if differs {
			id.warning = importWarningFilenameDisagrees
		}
		return id, nil
	}

	var (
		mirror store.VaultImportMirrorRow
		found  bool
		err    error
	)
	if parsed.MediaType == "movie" {
		mirror, found, err = s.store.VaultImportMovieByTMDB(ctx, int64(parsed.TMDBID))
	} else {
		mirror, found, err = s.store.VaultImportEpisodeByTVDB(ctx, int64(parsed.TVDBID), parsed.Season, parsed.Episode)
	}
	if err != nil {
		return id, err
	}
	if found {
		id.status = importRowMatched
		id.resolved = true
		id.hasMirror = true
		id.origLang = mirror.OriginalLanguageISO2
		id.media = importMediaFromMirror(mirror, pc.vaultDir, roots, rel)
		id.mediaPreview = importPreviewFromMedia(id.media)
		return id, nil
	}
	id.status = importRowNotInMirror
	id.resolved = true
	id.media = importOrphanMedia(parsed, rel)
	id.mediaPreview = importPreviewFromMedia(id.media)
	return id, nil
}

func importConfiguredAbsolute(vaultDir, rel string) string {
	if strings.TrimSpace(vaultDir) == "" {
		return ""
	}
	return filepath.Join(vaultDir, rel)
}

// importPathOwner checks the vault-relative path and both the resolved and
// configured absolute spellings a legacy row may have stored.
func (s *Service) importPathOwner(ctx context.Context, pc importPreconditions, rel, abs string) (store.VaultImportPathOwner, bool, error) {
	if owner, found, err := s.store.VaultImportTrackByPath(ctx, rel, abs); err != nil || found {
		return owner, found, err
	}
	if configured := importConfiguredAbsolute(pc.vaultDir, rel); configured != "" && configured != abs && configured != rel {
		return s.store.VaultImportTrackByPath(ctx, "", configured)
	}
	return store.VaultImportPathOwner{}, false, nil
}

func (s *Service) importMemberCollision(ctx context.Context, ident importIdentity) (*store.VaultImportMemberOwner, error) {
	mediaID, found, err := s.store.VaultImportMediaIDByIdentity(ctx, ident.media.MediaType, ident.media.TMDBID, ident.media.TVDBID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	owner, owned, err := s.store.VaultImportMemberOwner(ctx, store.VaultSetMemberKey{
		VaultMediaID:  mediaID,
		SeasonNumber:  ident.season,
		EpisodeNumber: ident.episode,
		LangISO2:      ident.lang,
		Variant:       ident.variant,
	})
	if err != nil {
		return nil, err
	}
	if !owned {
		return nil, nil
	}
	return &owner, nil
}

func importMemberKeyString(mediaType string, tmdbID, tvdbID int64, season, episode *int, lang, variant string) string {
	opt := func(v *int) string {
		if v == nil {
			return ""
		}
		return fmt.Sprintf("%d", *v)
	}
	return fmt.Sprintf("%s|%d|%d|%s|%s|%s|%s", mediaType, tmdbID, tvdbID, opt(season), opt(episode), lang, variant)
}

// handleImportApply re-checks preconditions, then imports each selected row in
// its own transaction. Earlier rows stay committed when a later row fails.
func (s *Service) handleImportApply(w http.ResponseWriter, r *http.Request) {
	if !s.requireImportStore(w) || !s.requireImportSettings(w) {
		return
	}
	var req importApplyRequest
	if err := decodeBody(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	pc, ok := s.importReady(w, r)
	if !ok {
		return
	}
	if s.prober == nil {
		writeError(w, http.StatusServiceUnavailable, "the media prober is not configured")
		return
	}
	roots, err := s.store.DistinctLibraryRoots(r.Context())
	if err != nil {
		slog.Error("vault import: library roots read failed", "component", "vault-import", "error", err)
		writeError(w, http.StatusInternalServerError, "could not read the library roots")
		return
	}

	s.applyMu.Lock()
	defer s.applyMu.Unlock()

	rows := append([]importApplyRow(nil), req.Rows...)
	sort.SliceStable(rows, func(i, j int) bool {
		return filepath.Clean(rows[i].Path) < filepath.Clean(rows[j].Path)
	})

	resp := importApplyResponse{Results: make([]importApplyResult, 0, len(rows))}
	logRows := make([]string, 0, len(rows))
	for _, row := range rows {
		result := s.applyImportRow(r.Context(), pc, roots, row)
		resp.Results = append(resp.Results, result)
		if result.Status == importResultImported {
			resp.Imported++
			logRows = append(logRows, result.Path+":imported")
		} else {
			resp.Failed++
			logRows = append(logRows, result.Path+":failed:"+result.Code)
		}
	}
	slog.Info("vault import apply complete",
		"component", "vault-import",
		"imported", resp.Imported,
		"failed", resp.Failed,
		"rows", logRows)
	writeJSON(w, http.StatusOK, resp)
}

func importFailed(path, code, message string) importApplyResult {
	return importApplyResult{Path: path, Status: importResultFailed, Code: code, Message: message}
}

func (s *Service) applyImportRow(ctx context.Context, pc importPreconditions, roots []string, row importApplyRow) importApplyResult {
	rawPath := row.Path
	rel, ok := cleanImportRelative(rawPath)
	if !ok {
		return importFailed(rawPath, importCodeChangedSincePreview, "the file is not inside the configured vault")
	}

	// Re-check the previewed file's stats and containment before reading it.
	abs := filepath.Join(pc.vaultRoot, rel)
	info, err := os.Lstat(abs)
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return importFailed(rawPath, importCodeChangedSincePreview, "the file is missing or is no longer a regular file")
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil || !importWithinRoot(pc.vaultRoot, resolved) {
		return importFailed(rawPath, importCodeChangedSincePreview, "the file is outside the configured vault")
	}
	if info.Size() != row.Size || info.ModTime().UnixNano() != row.MtimeNS {
		return importFailed(rawPath, importCodeChangedSincePreview, "the file changed since the preview")
	}

	parsed, err := naming.Parse(filepath.Base(rel))
	if err != nil {
		return importFailed(rawPath, importCodeUnimportable, err.Error())
	}

	var override *importOverride
	if row.Match != nil {
		override = &importOverride{
			Path:      rel,
			MediaType: row.Match.MediaType,
			TMDBID:    row.Match.TMDBID,
			TVDBID:    row.Match.TVDBID,
		}
	}
	ident, err := s.resolveImportIdentity(ctx, parsed, override, pc, roots, rel)
	if err != nil {
		slog.Error("vault import: identity resolution failed", "component", "vault-import", "path", rel, "error", err)
		return importFailed(rawPath, importCodeImportFailed, "could not resolve the media identity")
	}
	if !ident.resolved {
		code := ident.reason
		if code == "" {
			code = importReasonMatchNotFound
		}
		return importFailed(rawPath, code, "the selected match is not in the enabled library mirror")
	}

	// Reject path/member collisions early; ImportVaultTrack re-checks inside
	// the row transaction.
	if owner, found, err := s.importPathOwner(ctx, pc, rel, resolved); err != nil {
		slog.Error("vault import: path collision check failed", "component", "vault-import", "path", rel, "error", err)
		return importFailed(rawPath, importCodeImportFailed, "could not check the vault path")
	} else if found {
		return importFailed(rawPath, importReasonPathExists,
			fmt.Sprintf("the path is already in the vault (track %d)", owner.TrackID))
	}
	if owner, err := s.importMemberCollision(ctx, ident); err != nil {
		slog.Error("vault import: member collision check failed", "component", "vault-import", "path", rel, "error", err)
		return importFailed(rawPath, importCodeImportFailed, "could not check the vault member index")
	} else if owner != nil {
		return importFailed(rawPath, importReasonMemberExists,
			fmt.Sprintf("a vault set already owns this language/variant (set %d)", owner.SetID))
	}

	sum, err := hashImportFile(abs)
	if err != nil {
		return importFailed(rawPath, importCodeReadFailed, "could not read the file for hashing")
	}

	probeInfo, err := s.prober.Probe(ctx, abs)
	if err != nil {
		return importFailed(rawPath, importCodeProbeFailed, "ffprobe could not read the file")
	}
	if len(probeInfo.Tracks) == 0 {
		return importFailed(rawPath, importCodeProbeFailed, "ffprobe reported no audio stream")
	}
	if len(probeInfo.Tracks) > 1 {
		return importFailed(rawPath, importCodeAmbiguousAudio,
			fmt.Sprintf("ffprobe reported %d audio streams; expected exactly one", len(probeInfo.Tracks)))
	}
	track := probeInfo.Tracks[0]
	var durationMS int64
	if dur, known := probeInfo.TrackDuration(track.Index); known && dur > 0 {
		durationMS = dur.Milliseconds()
	}
	var sourceFPS float64
	if probeInfo.VideoFPS > 0 {
		sourceFPS = probeInfo.VideoFPS
	}

	isOriginal := false
	if ident.hasMirror {
		orig := strings.TrimSpace(ident.origLang)
		if orig != "" && strings.EqualFold(orig, parsed.LangISO2) {
			isOriginal = true
		}
	}
	season, episode := importSeasonEpisode(parsed)
	legacy := importConfiguredAbsolute(pc.vaultDir, rel)
	rec := store.VaultImportRecord{
		Media:          ident.media,
		SeasonNumber:   season,
		EpisodeNumber:  episode,
		LangISO2:       parsed.LangISO2,
		Variant:        parsed.Variant,
		TrackRole:      store.TrackRole(parsed.Role),
		IsOriginalLang: isOriginal,
		FilePath:       rel,
		LegacyFilePath: legacy,
		SHA256:         sum,
		Codec:          track.Codec,
		Channels:       extract.ChannelLayout(track),
		ChannelCount:   track.Channels,
		BitrateBPS:     track.BitrateBPS,
		SampleRate:     track.SampleRate,
		SourceFPS:      sourceFPS,
		DurationMS:     durationMS,
	}

	result, importErr := s.store.ImportVaultTrack(ctx, rec)
	if importErr != nil {
		switch {
		case errors.Is(importErr, store.ErrVaultImportPathExists):
			return importFailed(rawPath, importReasonPathExists, importErr.Error())
		case errors.Is(importErr, store.ErrVaultSetMemberExists):
			return importFailed(rawPath, importReasonMemberExists, importErr.Error())
		default:
			slog.Error("vault import: row import failed", "component", "vault-import", "path", rel, "error", importErr)
			return importFailed(rawPath, importCodeImportFailed, "the track could not be imported")
		}
	}
	return importApplyResult{
		Path:         rawPath,
		Status:       importResultImported,
		TrackID:      result.TrackID,
		VaultMediaID: result.VaultMediaID,
		SetID:        result.SetID,
	}
}

// cleanImportRelative accepts a vault-relative path that stays inside the root.
func cleanImportRelative(path string) (string, bool) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" || filepath.IsAbs(trimmed) {
		return "", false
	}
	rel := filepath.Clean(trimmed)
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func hashImportFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only close
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
