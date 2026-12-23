package libraryimport

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/Subject412/dubarr/backend/internal/store"
)

// rowChangedReason is the shared per-row sentence for a conditional override
// write that lost its compare-and-swap (reprocess and clear).
const rowChangedReason = "The row changed while it was being reprocessed; review it and try again."

// reprocessRequestRow is one entry of the bare JSON array POST
// /api/library-import/reprocess accepts. Every field except ID is optional; the
// presence of a field is the action:
//   - library_cache_id > 0 selects a title (a movie row or an episode row whose
//     series is pinned);
//   - season_number pins a season (0 is the real specials season);
//   - episode_numbers pins one episode (single) or several (multi override).
type reprocessRequestRow struct {
	ID             int64  `json:"id"`
	LibraryCacheID int64  `json:"library_cache_id,omitempty"`
	SeasonNumber   *int   `json:"season_number,omitempty"`
	EpisodeNumbers *[]int `json:"episode_numbers,omitempty"`
}

// reprocessRowResult is one row's outcome in request order after dedupe.
// Candidate is the shared listing projection for rows whose summary was read
// and which were applied or skipped (omitted for not_found and failed rows).
type reprocessRowResult struct {
	ID        int64               `json:"id"`
	Outcome   string              `json:"outcome"`
	Status    string              `json:"status,omitempty"`
	Reason    string              `json:"reason,omitempty"`
	Code      string              `json:"code,omitempty"`
	Candidate *WatchFileCandidate `json:"candidate,omitempty"`
}

type reprocessResponse struct {
	Rows []reprocessRowResult `json:"rows"`
}

// reprocessPlan pairs one row's result with the summary to project its
// candidate from (nil when no summary was read or the row failed).
type reprocessPlan struct {
	result  reprocessRowResult
	summary *store.ImportCandidateSummary
}

func reprocessSkipped(id int64, status, code, reason string, summary *store.ImportCandidateSummary) reprocessPlan {
	return reprocessPlan{
		result: reprocessRowResult{
			ID:      id,
			Outcome: bulkSkipped,
			Status:  status,
			Code:    code,
			Reason:  reason,
		},
		summary: summary,
	}
}

func reprocessFailed(id int64, status, reason string) reprocessPlan {
	return reprocessPlan{
		result: reprocessRowResult{
			ID:      id,
			Outcome: bulkFailed,
			Status:  status,
			Reason:  reason,
		},
	}
}

// handleReprocess answers POST /api/library-import/reprocess: the Sonarr Manual
// Import reprocess shape. The body is a bare JSON array of row overrides; the
// whole envelope is validated before any row is written, duplicate ids dedupe
// first-entry-wins in request order, and each unique row answers one outcome.
// Only the requested rows are read or written.
func (s *Service) handleReprocess(w http.ResponseWriter, r *http.Request) {
	if s.store == nil || s.store.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "queue store is not configured")
		return
	}
	requests, ok := decodeReprocessEnvelope(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	results := make([]reprocessRowResult, len(requests))
	summaries := make([]*store.ImportCandidateSummary, len(requests))
	for i, req := range requests {
		plan := s.reprocessOne(ctx, req)
		results[i] = plan.result
		summaries[i] = plan.summary
	}
	s.reprocessAttachCandidates(ctx, results, summaries)
	writeJSON(w, http.StatusOK, reprocessResponse{Rows: results})
}

// decodeReprocessEnvelope decodes and validates the bare-array body. All
// envelope errors are 400 and run before any row write. Duplicate ids are
// deduplicated in request order; the first entry for an id wins.
func decodeReprocessEnvelope(w http.ResponseWriter, r *http.Request) ([]reprocessRequestRow, bool) {
	if r.Body == nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return nil, false
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBulkBody))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return nil, false
	}
	var rows []reprocessRequestRow
	if err := json.Unmarshal(body, &rows); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return nil, false
	}
	if len(rows) == 0 {
		writeError(w, http.StatusBadRequest, "select at least one queue item")
		return nil, false
	}
	for _, row := range rows {
		emptyEntry := row.ID == 0 && row.LibraryCacheID == 0 &&
			row.SeasonNumber == nil && row.EpisodeNumbers == nil
		if emptyEntry {
			writeError(w, http.StatusBadRequest, "nothing to reprocess")
			return nil, false
		}
		if row.ID <= 0 {
			writeError(w, http.StatusBadRequest, "invalid queue id")
			return nil, false
		}
		if row.LibraryCacheID == 0 && row.SeasonNumber == nil && row.EpisodeNumbers == nil {
			writeError(w, http.StatusBadRequest, "nothing to reprocess")
			return nil, false
		}
		if row.LibraryCacheID < 0 {
			writeError(w, http.StatusBadRequest, "invalid library_cache_id")
			return nil, false
		}
		if row.SeasonNumber != nil && *row.SeasonNumber < 0 {
			writeError(w, http.StatusBadRequest, "invalid season number")
			return nil, false
		}
		if row.EpisodeNumbers != nil {
			if len(*row.EpisodeNumbers) == 0 {
				writeError(w, http.StatusBadRequest, "select at least one episode")
				return nil, false
			}
			for _, n := range *row.EpisodeNumbers {
				if n < 0 {
					writeError(w, http.StatusBadRequest, "invalid episode number")
					return nil, false
				}
			}
		}
	}
	deduped := make([]reprocessRequestRow, 0, len(rows))
	seen := make(map[int64]struct{}, len(rows))
	for _, row := range rows {
		if _, dup := seen[row.ID]; dup {
			continue
		}
		seen[row.ID] = struct{}{}
		deduped = append(deduped, row)
	}
	return deduped, true
}

// reprocessOne applies one row's reprocess request against the pinned-override
// contract. It never writes until every guard and resolution succeeded; the
// single compare-and-swap write is ApplyImportManualOverride.
func (s *Service) reprocessOne(ctx context.Context, req reprocessRequestRow) reprocessPlan {
	id := req.ID
	summary, found, err := s.store.ImportCandidateSummaryByID(ctx, id)
	if err != nil {
		slog.Default().Warn("queue reprocess: read import candidate",
			"component", "library-import", "import_id", id, "error", err)
		return reprocessFailed(id, "", "could not read the queue item")
	}
	if !found {
		return reprocessSkipped(id, "", "not_found", "queue item not found", nil)
	}
	if summary.Status != string(store.ImportPendingApproval) {
		return reprocessSkipped(id, summary.Status, "not_pending",
			"queue item is no longer pending approval", &summary)
	}

	expected := snapshotManualOverride(summary)
	next := store.ImportManualOverride{
		MatchedLibraryCacheID:  summary.MatchedLibraryCacheID,
		ParseConfidence:        summary.ParseConfidence,
		OverrideSeriesID:       summary.OverrideSeriesID,
		OverrideSeasonNumber:   copyIntPointer(summary.OverrideSeasonNumber),
		OverrideEpisodeNumbers: copyIntSlice(summary.OverrideEpisodeNumbers),
		ClearMatchedBy:         true,
	}
	manual := isManualAssignment(summary)
	selectedMovie := false
	var movieTarget store.LibraryTarget

	// Step 3: title selection.
	if req.LibraryCacheID > 0 {
		target, targetFound, targetErr := s.store.LibraryTargetByID(ctx, req.LibraryCacheID)
		if targetErr != nil {
			slog.Default().Warn("queue reprocess: read library target",
				"component", "library-import", "import_id", id,
				"library_cache_id", req.LibraryCacheID, "error", targetErr)
			return reprocessFailed(id, summary.Status, "could not read the queue item")
		}
		if !targetFound {
			return reprocessSkipped(id, summary.Status, "library_not_found",
				"library target not found", &summary)
		}
		if !target.InstanceEnabled {
			return reprocessSkipped(id, summary.Status, "target_removed",
				store.RemovedArrTargetRefusal, &summary)
		}
		expectedKind, kindErr := s.expectedLibraryKind(ctx, summary)
		if kindErr != nil {
			slog.Default().Warn("queue reprocess: read arr instance kind",
				"component", "library-import", "import_id", id, "error", kindErr)
			return reprocessFailed(id, summary.Status, "could not read the queue item")
		}
		if expectedKind != "" && expectedKind != target.MediaType {
			return reprocessSkipped(id, summary.Status, "kind_mismatch",
				"the library target serves a different media kind", &summary)
		}
		if summary.QueueMatchedArrInstanceID > 0 && target.ArrInstanceID > 0 &&
			summary.QueueMatchedArrInstanceID != target.ArrInstanceID {
			return reprocessSkipped(id, summary.Status, "instance_mismatch",
				"the library target belongs to a different arr instance", &summary)
		}
		switch target.MediaType {
		case "movie":
			conflict := manual && summary.OverrideSeriesID != 0
			if !conflict && manual && summary.MatchedLibraryCacheID != 0 &&
				summary.MatchedLibraryCacheID != target.ID {
				conflict = true
			}
			if conflict {
				return reprocessSkipped(id, summary.Status, "match_conflict",
					"queue item is matched to a different library target", &summary)
			}
			selectedMovie = true
			movieTarget = target
			next.MatchedLibraryCacheID = target.ID
			next.ParseConfidence = manualConfidence
			next.OverrideSeriesID = 0
			next.OverrideSeasonNumber = nil
			next.OverrideEpisodeNumbers = nil
		case "episode":
			seriesID := target.SeriesID
			if seriesID <= 0 {
				return reprocessSkipped(id, summary.Status, "library_not_found",
					"library target not found", &summary)
			}
			if manual {
				conflict := summary.OverrideSeriesID != 0 && summary.OverrideSeriesID != seriesID
				if !conflict && summary.MediaType == "movie" {
					conflict = true
				}
				if !conflict && summary.MediaType == "episode" &&
					summary.SeriesID != 0 && summary.SeriesID != seriesID {
					conflict = true
				}
				if conflict {
					return reprocessSkipped(id, summary.Status, "match_conflict",
						"queue item is matched to a different library target", &summary)
				}
			}
			next.OverrideSeriesID = seriesID
			next.OverrideSeasonNumber = nil
			next.OverrideEpisodeNumbers = nil
			next.MatchedLibraryCacheID = 0
		default:
			return reprocessFailed(id, summary.Status, "could not update the queue item")
		}
	}

	// Step 4: season override.
	if req.SeasonNumber != nil {
		if selectedMovie {
			return reprocessSkipped(id, summary.Status, "invalid_movie_coordinates",
				"A film match cannot take a season or episode override.", &summary)
		}
		if resolveWorkingSeries(&next, summary) == 0 {
			return reprocessSkipped(id, summary.Status, "no_series",
				"This row has no series selected; set a series first.", &summary)
		}
		season := *req.SeasonNumber
		next.OverrideSeasonNumber = &season
		next.OverrideEpisodeNumbers = nil
		next.MatchedLibraryCacheID = 0
	}

	// Step 5: episode override.
	if req.EpisodeNumbers != nil {
		if selectedMovie {
			return reprocessSkipped(id, summary.Status, "invalid_movie_coordinates",
				"A film match cannot take a season or episode override.", &summary)
		}
		if resolveWorkingSeries(&next, summary) == 0 {
			return reprocessSkipped(id, summary.Status, "no_series",
				"This row has no series selected; set a series first.", &summary)
		}
		if next.OverrideSeasonNumber == nil {
			if summary.MatchedLibraryCacheID != 0 && summary.MediaType == "episode" &&
				summary.SeasonNumber != nil {
				season := *summary.SeasonNumber
				next.OverrideSeasonNumber = &season
			} else {
				return reprocessSkipped(id, summary.Status, "no_season",
					"This row has no season selected; set a season first.", &summary)
			}
		}
		next.OverrideEpisodeNumbers = normalizeEpisodeNumbers(*req.EpisodeNumbers)
		next.MatchedLibraryCacheID = 0
	}

	// Step 6: resolve the concrete target.
	if selectedMovie {
		next.MatchedLibraryCacheID = movieTarget.ID
		next.ParseConfidence = manualConfidence
		next.OverrideSeriesID = 0
		next.OverrideSeasonNumber = nil
		next.OverrideEpisodeNumbers = nil
	} else if next.OverrideSeriesID > 0 {
		seasons := summary.ParsedSeasonNumbers
		if next.OverrideSeasonNumber != nil {
			seasons = []int{*next.OverrideSeasonNumber}
		}
		episodes := summary.ParsedEpisodeNumbers
		if len(next.OverrideEpisodeNumbers) > 0 {
			episodes = next.OverrideEpisodeNumbers
		}
		multi := workingEffectiveMulti(summary, next)
		matchedID := int64(0)
		confidence := unmatchedConfidence
		if len(seasons) == 1 && len(episodes) == 1 && !multi {
			cacheID, resolved, resolveErr := s.store.EpisodeCacheIDByCoordinate(
				ctx, next.OverrideSeriesID, seasons[0], episodes[0])
			if resolveErr != nil {
				slog.Default().Warn("queue reprocess: resolve episode coordinate",
					"component", "library-import", "import_id", id, "error", resolveErr)
				return reprocessFailed(id, summary.Status, "could not read the queue item")
			}
			if resolved {
				matchedID = cacheID
				confidence = manualConfidence
			}
		}
		next.MatchedLibraryCacheID = matchedID
		next.ParseConfidence = confidence
	} else {
		// Defensive: every valid action above either selects a movie or pins a
		// series, so this cannot happen for a validated envelope.
		return reprocessFailed(id, summary.Status, "could not update the queue item")
	}

	// Step 7: one compare-and-swap write.
	if err := s.store.ApplyImportManualOverride(ctx, id, expected, next); err != nil {
		return s.classifyReprocessWriteError(ctx, id, summary, err)
	}
	// The write cleared the row's auto-match schedule, so wake the worker to
	// consider it immediately instead of sleeping on its old timer.
	s.WakeAutoMatch()
	updated, updatedFound, rereadErr := s.store.ImportCandidateSummaryByID(ctx, id)
	if rereadErr != nil || !updatedFound {
		if rereadErr != nil {
			slog.Default().Warn("queue reprocess: re-read updated candidate",
				"component", "library-import", "import_id", id, "error", rereadErr)
		}
		return reprocessPlan{result: reprocessRowResult{
			ID:      id,
			Outcome: bulkApplied,
			Status:  summary.Status,
		}}
	}
	return reprocessPlan{
		result: reprocessRowResult{
			ID:      id,
			Outcome: bulkApplied,
			Status:  updated.Status,
		},
		summary: &updated,
	}
}

// resolveWorkingSeries returns the series a season/episode override acts on,
// pinning the row's currently matched episode series into override_series_id
// when it becomes the anchor.
func resolveWorkingSeries(next *store.ImportManualOverride, summary store.ImportCandidateSummary) int64 {
	if next.OverrideSeriesID > 0 {
		return next.OverrideSeriesID
	}
	if summary.MatchedLibraryCacheID != 0 && summary.MediaType == "episode" && summary.SeriesID > 0 {
		next.OverrideSeriesID = summary.SeriesID
		return summary.SeriesID
	}
	return 0
}

// expectedLibraryKind is the media kind the queue row already proves: its
// matched cache row's media_type, else the type of the arr instance it was
// linked to. Empty means the row proves no kind.
func (s *Service) expectedLibraryKind(ctx context.Context, summary store.ImportCandidateSummary) (string, error) {
	if summary.MediaType == "movie" || summary.MediaType == "episode" {
		return summary.MediaType, nil
	}
	if summary.MatchedArrInstanceID <= 0 {
		return "", nil
	}
	instance, ok, err := s.store.ArrInstanceByID(ctx, summary.MatchedArrInstanceID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", nil
	}
	return mediaTypeForKind(instance.Kind), nil
}

// classifyReprocessWriteError maps a failed compare-and-swap write onto the
// per-row vocabulary. A row that vanished or left pending is re-read so the
// skip carries the current status; a changed snapshot is row_changed; the
// store's match/kind/instance sentinels keep their existing classification.
func (s *Service) classifyReprocessWriteError(ctx context.Context, id int64, summary store.ImportCandidateSummary, err error) reprocessPlan {
	switch {
	case errors.Is(err, store.ErrImportCandidateNotFound):
		return reprocessSkipped(id, "", "not_found", "queue item not found", nil)
	case errors.Is(err, store.ErrImportCandidateState):
		if current, found, rereadErr := s.store.ImportCandidateSummaryByID(ctx, id); rereadErr == nil && found {
			return reprocessSkipped(id, current.Status, "not_pending",
				"queue item is no longer pending approval", &current)
		}
		return reprocessSkipped(id, "", "not_pending",
			"queue item is no longer pending approval", nil)
	case errors.Is(err, store.ErrImportCandidateRowChanged):
		if current, found, rereadErr := s.store.ImportCandidateSummaryByID(ctx, id); rereadErr == nil {
			if !found {
				return reprocessSkipped(id, "", "not_found", "queue item not found", nil)
			}
			if current.Status != string(store.ImportPendingApproval) {
				return reprocessSkipped(id, current.Status, "not_pending",
					"queue item is no longer pending approval", &current)
			}
			return reprocessSkipped(id, current.Status, "row_changed", rowChangedReason, &current)
		}
		return reprocessSkipped(id, summary.Status, "row_changed", rowChangedReason, &summary)
	case errors.Is(err, store.ErrLibraryCacheNotFound):
		return reprocessSkipped(id, summary.Status, "library_not_found",
			"library target not found", &summary)
	case errors.Is(err, store.ErrImportCandidateMatchMismatch):
		return reprocessSkipped(id, summary.Status, "match_conflict",
			"queue item is matched to a different library target", &summary)
	case errors.Is(err, store.ErrImportCandidateKindMismatch):
		return reprocessSkipped(id, summary.Status, "kind_mismatch",
			"the library target serves a different media kind", &summary)
	case errors.Is(err, store.ErrImportCandidateInstanceMismatch):
		return reprocessSkipped(id, summary.Status, "instance_mismatch",
			"the library target belongs to a different arr instance", &summary)
	default:
		slog.Default().Warn("queue reprocess: update import candidate",
			"component", "library-import", "import_id", id, "error", err)
		return reprocessFailed(id, summary.Status, "could not update the queue item")
	}
}

// reprocessAttachCandidates hydrates the listing-shaped candidate for every
// applied/skipped row whose summary was read, using batched vault and series
// metadata reads. Probe work stays inside the shared watchFileCandidate path
// (only rows source.NeedsProbe says depend on the source are probed).
func (s *Service) reprocessAttachCandidates(ctx context.Context, results []reprocessRowResult, summaries []*store.ImportCandidateSummary) {
	cacheIDs := make([]int64, 0)
	cacheSeen := make(map[int64]struct{})
	seriesIDs := make([]int64, 0)
	seriesSeen := make(map[int64]struct{})
	need := false
	for i := range results {
		if summaries[i] == nil {
			continue
		}
		if results[i].Outcome != bulkApplied && results[i].Outcome != bulkSkipped {
			continue
		}
		need = true
		row := *summaries[i]
		if row.Matched && row.MatchedLibraryCacheID > 0 {
			if _, dup := cacheSeen[row.MatchedLibraryCacheID]; !dup {
				cacheSeen[row.MatchedLibraryCacheID] = struct{}{}
				cacheIDs = append(cacheIDs, row.MatchedLibraryCacheID)
			}
		}
		if row.OverrideSeriesID > 0 {
			if _, dup := seriesSeen[row.OverrideSeriesID]; !dup {
				seriesSeen[row.OverrideSeriesID] = struct{}{}
				seriesIDs = append(seriesIDs, row.OverrideSeriesID)
			}
		}
	}
	if !need {
		return
	}
	vault, err := s.store.VaultTracksForLibraryIDs(ctx, cacheIDs)
	if err != nil {
		slog.Default().Warn("queue reprocess: read vault tracks for candidates",
			"component", "library-import", "error", err)
		vault = map[int64]map[string]int64{}
	}
	reuseMissing := s.missingReuseVaultFiles(ctx, vault)
	seriesMeta, err := s.store.SeriesMetaByIDs(ctx, seriesIDs)
	if err != nil {
		slog.Default().Warn("queue reprocess: read series metadata for candidates",
			"component", "library-import", "error", err)
		seriesMeta = map[int64]store.SeriesMeta{}
	}
	if seriesMeta == nil {
		seriesMeta = map[int64]store.SeriesMeta{}
	}
	policy := s.languagesPolicy(ctx)
	avail := s.arrAvailability(ctx)
	for i := range results {
		if summaries[i] == nil {
			continue
		}
		if results[i].Outcome != bulkApplied && results[i].Outcome != bulkSkipped {
			continue
		}
		row := *summaries[i]
		results[i].Candidate = s.watchFileCandidate(ctx, row, policy,
			vault[row.MatchedLibraryCacheID], reuseMissing, nil, avail, seriesMeta)
	}
}

// handleBulkClearOverrides answers POST /api/library-import/bulk/clear-overrides:
// body {"ids":[...]}, one outcome per unique id in request order after dedupe.
// It clears pinned overrides and returns a manual row to its parsed state; it
// never re-runs matching or touches an automatic row without overrides.
func (s *Service) handleBulkClearOverrides(w http.ResponseWriter, r *http.Request) {
	if s.store == nil || s.store.DB == nil {
		writeError(w, http.StatusServiceUnavailable, "queue store is not configured")
		return
	}
	ids, ok := decodeBulkIDs(w, r, "select at least one queue item")
	if !ok {
		return
	}
	results := make([]bulkResult, 0, len(ids))
	for _, id := range ids {
		results = append(results, s.clearOverridesOne(r.Context(), id))
	}
	writeJSON(w, http.StatusOK, bulkResponse{Results: results})
}

// clearOverridesOne performs one Clear overrides row. The compare-and-swap write
// is ApplyImportManualOverride with the store's ClearImportManualOverride next
// state, which preserves the parsed identity and language assignments while
// clearing override columns and (for a manual row) the manual match/evidence.
func (s *Service) clearOverridesOne(ctx context.Context, id int64) bulkResult {
	summary, found, err := s.store.ImportCandidateSummaryByID(ctx, id)
	if err != nil {
		slog.Default().Warn("queue clear overrides: read import candidate",
			"component", "library-import", "import_id", id, "error", err)
		return bulkResult{ID: id, Outcome: bulkFailed, Reason: "could not read the queue item"}
	}
	if !found {
		return bulkResult{ID: id, Outcome: bulkSkipped, Code: "not_found", Reason: "queue item not found"}
	}
	if summary.Status != string(store.ImportPendingApproval) {
		return bulkResult{ID: id, Outcome: bulkSkipped, Status: summary.Status, Code: "not_pending",
			Reason: "queue item is no longer pending approval"}
	}
	if !isManualAssignment(summary) {
		return bulkResult{ID: id, Outcome: bulkSkipped, Status: summary.Status, Code: "no_overrides",
			Reason: "no overrides to clear"}
	}
	expected := snapshotManualOverride(summary)
	next := store.ClearImportManualOverride(expected)
	if err := s.store.ApplyImportManualOverride(ctx, id, expected, next); err != nil {
		switch {
		case errors.Is(err, store.ErrImportCandidateNotFound):
			return bulkResult{ID: id, Outcome: bulkSkipped, Code: "not_found", Reason: "queue item not found"}
		case errors.Is(err, store.ErrImportCandidateState):
			status := summary.Status
			if current, currentFound, rereadErr := s.store.ImportCandidateSummaryByID(ctx, id); rereadErr == nil && currentFound {
				status = current.Status
			}
			return bulkResult{ID: id, Outcome: bulkSkipped, Status: status, Code: "not_pending",
				Reason: "queue item is no longer pending approval"}
		case errors.Is(err, store.ErrImportCandidateRowChanged):
			status := summary.Status
			if current, currentFound, rereadErr := s.store.ImportCandidateSummaryByID(ctx, id); rereadErr == nil && currentFound {
				if current.Status != string(store.ImportPendingApproval) {
					return bulkResult{ID: id, Outcome: bulkSkipped, Status: current.Status, Code: "not_pending",
						Reason: "queue item is no longer pending approval"}
				}
				status = current.Status
			}
			return bulkResult{ID: id, Outcome: bulkSkipped, Status: status, Code: "row_changed",
				Reason: rowChangedReason}
		default:
			slog.Default().Warn("queue clear overrides: update import candidate",
				"component", "library-import", "import_id", id, "error", err)
			return bulkResult{ID: id, Outcome: bulkFailed, Reason: "could not update the queue item"}
		}
	}
	// Clear overrides reset auto_match_attempts; wake the worker so a row that
	// was backed off is attempted now rather than after its old timer.
	s.WakeAutoMatch()
	return bulkResult{
		ID:      id,
		Outcome: bulkApplied,
		Status:  string(store.ImportPendingApproval),
	}
}
