package libraryimport

import (
	"sort"

	"github.com/Subject412/dubarr/backend/internal/source"
	"github.com/Subject412/dubarr/backend/internal/store"
)

// The two parse_confidence labels a manual write can set. "manual" records an
// operator's assignment; "unmatched" is the explicit resting state when a
// pinned series resolves to no single episode target.
const (
	manualConfidence    = "manual"
	unmatchedConfidence = "unmatched"
)

// isManualAssignment reports whether a queue row is a manual assignment: a
// manual confidence or any pinned override column. It mirrors the store's
// ImportManualOverride.IsManualAssignment over the summary shape and drives
// Clear overrides eligibility and the candidate's has_overrides flag.
func isManualAssignment(row store.ImportCandidateSummary) bool {
	return row.ParseConfidence == manualConfidence ||
		row.OverrideSeriesID != 0 ||
		row.OverrideSeasonNumber != nil ||
		len(row.OverrideEpisodeNumbers) > 0
}

// effectiveSeries is the Sonarr series a row currently means: a pinned
// override wins, then the matched cache row's series id. It is 0 for a movie
// or an unmatched row.
func effectiveSeries(row store.ImportCandidateSummary) int64 {
	if row.OverrideSeriesID > 0 {
		return row.OverrideSeriesID
	}
	if row.MatchedLibraryCacheID != 0 && row.SeriesID > 0 {
		return row.SeriesID
	}
	return 0
}

// effectiveSeasonNumbers is the season coordinate the row means: a pinned
// season override wins over the filename parse. Season 0 is a real specials
// season.
func effectiveSeasonNumbers(row store.ImportCandidateSummary) []int {
	if row.OverrideSeasonNumber != nil {
		return []int{*row.OverrideSeasonNumber}
	}
	return row.ParsedSeasonNumbers
}

// effectiveEpisodeNumbers is the episode coordinate the row means: a pinned
// episode override wins over the filename parse.
func effectiveEpisodeNumbers(row store.ImportCandidateSummary) []int {
	if len(row.OverrideEpisodeNumbers) > 0 {
		return row.OverrideEpisodeNumbers
	}
	return row.ParsedEpisodeNumbers
}

// effectiveMulti reports whether the row's effective coordinates name more
// than one episode. An episode override decides by its own length (and the
// effective season count) so a single override un-parks a parsed multi; without
// an episode override the persisted multi flag applies over the effective
// coordinates, keeping a season-only override's parsed episode multi.
func effectiveMulti(row store.ImportCandidateSummary) bool {
	seasons := effectiveSeasonNumbers(row)
	episodes := effectiveEpisodeNumbers(row)
	if len(row.OverrideEpisodeNumbers) > 0 {
		return len(episodes) > 1 || len(seasons) > 1
	}
	return source.ParksAsMulti(row.ParsedMultiEpisode, seasons, episodes)
}

// workingEffectiveMulti is effectiveMulti over a next override state still
// being assembled by reprocess (before the store snapshot exists).
func workingEffectiveMulti(row store.ImportCandidateSummary, next store.ImportManualOverride) bool {
	seasons := row.ParsedSeasonNumbers
	if next.OverrideSeasonNumber != nil {
		seasons = []int{*next.OverrideSeasonNumber}
	}
	episodes := row.ParsedEpisodeNumbers
	if len(next.OverrideEpisodeNumbers) > 0 {
		episodes = next.OverrideEpisodeNumbers
	}
	if len(next.OverrideEpisodeNumbers) > 0 {
		return len(episodes) > 1 || len(seasons) > 1
	}
	return source.ParksAsMulti(row.ParsedMultiEpisode, seasons, episodes)
}

// overrideSeriesIDs returns the distinct positive series pins a page of rows
// needs hydrated from the mirror, in first-seen order.
func overrideSeriesIDs(rows []store.ImportCandidateSummary) []int64 {
	out := make([]int64, 0)
	seen := make(map[int64]struct{})
	for _, row := range rows {
		id := row.OverrideSeriesID
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// snapshotManualOverride is the compare-and-swap expected state of a summary
// row, copied so later in-memory edits cannot mutate the expectation.
func snapshotManualOverride(row store.ImportCandidateSummary) store.ImportManualOverride {
	return store.ImportManualOverride{
		MatchedLibraryCacheID:  row.MatchedLibraryCacheID,
		ParseConfidence:        row.ParseConfidence,
		OverrideSeriesID:       row.OverrideSeriesID,
		OverrideSeasonNumber:   copyIntPointer(row.OverrideSeasonNumber),
		OverrideEpisodeNumbers: copyIntSlice(row.OverrideEpisodeNumbers),
		MatchedBy:              row.MatchedBy,
	}
}

// normalizeEpisodeNumbers sorts ascending and deduplicates episode numbers.
func normalizeEpisodeNumbers(numbers []int) []int {
	if len(numbers) == 0 {
		return nil
	}
	out := append([]int(nil), numbers...)
	sort.Ints(out)
	unique := out[:1]
	for _, n := range out[1:] {
		if n != unique[len(unique)-1] {
			unique = append(unique, n)
		}
	}
	return unique
}

func copyIntPointer(v *int) *int {
	if v == nil {
		return nil
	}
	copied := *v
	return &copied
}

func copyIntSlice(v []int) []int {
	if len(v) == 0 {
		return nil
	}
	return append([]int(nil), v...)
}
