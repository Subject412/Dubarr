package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strings"
)

// matchedByEvidenceSQL reads the automatic match evidence with the same gate
// ImportCandidateSummary.MatchedBy applies: evidence is exposed only when
// parse_confidence and the persisted identity outcome are both "exact". A stale
// matched_by blob on a non-exact row therefore reads as empty in both the
// summary and the CAS snapshot.
const matchedByEvidenceSQL = `COALESCE(CASE WHEN json_valid(parsed_raw_json)
                                           AND COALESCE(parse_confidence, '') = 'exact'
                                           AND json_extract(parsed_raw_json, '$.identity.outcome') = 'exact'
                                      THEN json_extract(parsed_raw_json, '$.identity.matched_by')
                                 END, '')`

var (
	// ErrImportCandidateRowChanged reports a conditional manual-override write
	// that lost its compare-and-swap: the row still exists and is pending, but
	// its match, override columns or identity evidence changed before the write
	// landed. Routes map it to the per-row skip code "row_changed".
	ErrImportCandidateRowChanged = errors.New("store: import candidate changed while it was being updated")
	// ErrImportManualOverrideInvalid reports a next manual-override state that
	// violates the pinned-override invariants (a season/episode pin without a
	// series, malformed episode numbers, or override columns on a movie target).
	ErrImportManualOverrideInvalid = errors.New("store: invalid manual match override")
)

// ImportManualOverride is the persisted manual-assignment snapshot of one
// import_queue row. The same shape is the expected-state compare-and-swap
// snapshot and the next state written by ApplyImportManualOverride.
//
// Zero values mean SQL NULL: MatchedLibraryCacheID 0 is unmatched,
// OverrideSeriesID 0 is no series pin, OverrideSeasonNumber nil is no season
// override (0 is a real specials season), and OverrideEpisodeNumbers nil is no
// episode override.
//
// MatchedBy is the identity evidence snapshot (parsed_raw_json.identity.matched_by),
// gated exactly like ImportCandidateSummary.MatchedBy (exact confidence and
// exact outcome), so a stale blob on a non-exact row reads as empty. The write
// removes matched_by in the same transaction when ClearMatchedBy is set or the
// next state is a manual assignment; an automatic exact row that only clears
// defensive override columns keeps its evidence.
type ImportManualOverride struct {
	MatchedLibraryCacheID  int64
	ParseConfidence        string
	OverrideSeriesID       int64
	OverrideSeasonNumber   *int
	OverrideEpisodeNumbers []int
	MatchedBy              string
	ClearMatchedBy         bool
}

// IsManualAssignment reports whether the state is a manual assignment: a manual
// confidence or any pinned override column. Such a row is never auto-matched,
// auto-accepted or overwritten by a late identity/exact write.
func (m ImportManualOverride) IsManualAssignment() bool {
	return m.ParseConfidence == parseConfidenceManual ||
		m.OverrideSeriesID != 0 ||
		m.OverrideSeasonNumber != nil ||
		len(m.OverrideEpisodeNumbers) > 0
}

// ClearImportManualOverride returns the next state that clears every pinned
// override column per the Clear overrides contract:
//   - a manual row also drops its matched cache id, returns parse_confidence
//     to "unmatched" and clears the identity matched_by evidence in the same
//     write;
//   - an automatic exact row that defensively carried override columns keeps
//     its match, confidence and evidence while losing the override columns.
func ClearImportManualOverride(expected ImportManualOverride) ImportManualOverride {
	next := ImportManualOverride{
		MatchedLibraryCacheID: expected.MatchedLibraryCacheID,
		ParseConfidence:       expected.ParseConfidence,
	}
	if expected.ParseConfidence == parseConfidenceManual {
		next.MatchedLibraryCacheID = 0
		next.ParseConfidence = parseConfidenceUnmatched
		next.ClearMatchedBy = true
	}
	return next
}

// decodeOverrideEpisodeNumbers decodes override_episode_numbers_json into sorted,
// deduplicated non-negative episode numbers. SQL NULL decodes to nil. Malformed
// JSON, an empty array or a negative number is an error, surfaced by summary
// reads like every other parsed_raw_json decode failure.
func decodeOverrideEpisodeNumbers(id int64, raw sql.NullString) ([]int, error) {
	if !raw.Valid {
		return nil, nil
	}
	payload := strings.TrimSpace(raw.String)
	if payload == "" {
		return nil, fmt.Errorf("decode import candidate %d override_episode_numbers: empty value", id)
	}
	var nums []int
	if err := json.Unmarshal([]byte(payload), &nums); err != nil {
		return nil, fmt.Errorf("decode import candidate %d override_episode_numbers: %w", id, err)
	}
	if len(nums) == 0 {
		return nil, fmt.Errorf("decode import candidate %d override_episode_numbers: empty array", id)
	}
	for _, n := range nums {
		if n < 0 {
			return nil, fmt.Errorf("decode import candidate %d override_episode_numbers: negative episode %d", id, n)
		}
	}
	sort.Ints(nums)
	out := nums[:1]
	for _, n := range nums[1:] {
		if n != out[len(out)-1] {
			out = append(out, n)
		}
	}
	return out, nil
}

// validateManualOverrideNext enforces the pinned-override invariants on a write:
// non-negative ids/seasons, season/episode pins require a series pin, and episode
// numbers are non-empty, non-negative, sorted and deduplicated. Movie-target
// override clearing is checked separately once the target row is read.
func validateManualOverrideNext(next ImportManualOverride) error {
	if next.MatchedLibraryCacheID < 0 {
		return fmt.Errorf("%w: matched library cache id must not be negative", ErrImportManualOverrideInvalid)
	}
	if next.OverrideSeriesID < 0 {
		return fmt.Errorf("%w: override series id must not be negative", ErrImportManualOverrideInvalid)
	}
	if next.OverrideSeasonNumber != nil {
		if *next.OverrideSeasonNumber < 0 {
			return fmt.Errorf("%w: override season number must not be negative", ErrImportManualOverrideInvalid)
		}
		if next.OverrideSeriesID <= 0 {
			return fmt.Errorf("%w: season override requires a series pin", ErrImportManualOverrideInvalid)
		}
	}
	if next.OverrideEpisodeNumbers != nil {
		if len(next.OverrideEpisodeNumbers) == 0 {
			return fmt.Errorf("%w: episode override must not be empty", ErrImportManualOverrideInvalid)
		}
		if next.OverrideSeriesID <= 0 {
			return fmt.Errorf("%w: episode override requires a series pin", ErrImportManualOverrideInvalid)
		}
		for i, n := range next.OverrideEpisodeNumbers {
			if n < 0 {
				return fmt.Errorf("%w: episode number must not be negative", ErrImportManualOverrideInvalid)
			}
			if i > 0 && n <= next.OverrideEpisodeNumbers[i-1] {
				return fmt.Errorf("%w: episode numbers must be sorted and unique", ErrImportManualOverrideInvalid)
			}
		}
	}
	return nil
}

// encodeOverrideEpisodeNumbers renders the stored JSON text for the next state;
// nil means SQL NULL. The writer has already validated ordering and uniqueness.
func encodeOverrideEpisodeNumbers(nums []int) (any, error) {
	if len(nums) == 0 {
		return nil, nil
	}
	encoded, err := json.Marshal(nums)
	if err != nil {
		return nil, err
	}
	return string(encoded), nil
}

func nullableInt64OrNil(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullableSeasonOrNil(v *int) any {
	if v == nil {
		return nil
	}
	return *v
}

func overrideEpisodesEqual(a []int, b []int) bool {
	if len(a) == 0 {
		a = nil
	}
	if len(b) == 0 {
		b = nil
	}
	return slices.Equal(a, b)
}

// ApplyImportManualOverride writes the next manual match/override state of one
// import_queue row in one compare-and-swap transaction:
//   - the row must still be pending_approval;
//   - matched_library_cache_id, parse_confidence, all three override columns and
//     the identity matched_by evidence must equal expected;
//   - a non-zero next matched cache id must exist in arr_library_cache and an
//     episode pin may not be written onto a movie target;
//   - a clear asks for identity matched_by removal in the same transaction while
//     preserving the parsed identity fields and every other parsed_raw_json
//     member (language assignments survive).
//
// Refusals: unknown or vanished row ErrImportCandidateNotFound, a row that left
// pending ErrImportCandidateState, a missing cache id ErrLibraryCacheNotFound,
// an invariant violation ErrImportManualOverrideInvalid, and a snapshot that
// changed ErrImportCandidateRowChanged.
func (s *Store) ApplyImportManualOverride(ctx context.Context, id int64, expected, next ImportManualOverride) error {
	if err := validateManualOverrideNext(next); err != nil {
		return fmt.Errorf("store: import candidate %d: %w", id, err)
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin import candidate %d manual override: %w", id, err)
	}
	defer tx.Rollback() //nolint:errcheck // no-op once committed
	// BEGIN IMMEDIATE equivalent: take the write lock with the first statement
	// instead of upgrading a deferred read lock after the snapshot read. A
	// concurrent writer committing between the SELECT and the UPDATE would
	// otherwise surface as SQLITE_BUSY_SNAPSHOT instead of the CAS sentinel.
	if _, err := tx.ExecContext(ctx,
		`UPDATE import_queue SET updated_at = updated_at WHERE id < 0`); err != nil {
		return fmt.Errorf("store: acquire the write lock for import candidate %d manual override: %w", id, err)
	}

	var (
		status           string
		matchedID        sql.NullInt64
		parseConfidence  sql.NullString
		overrideSeries   sql.NullInt64
		overrideSeason   sql.NullInt64
		overrideEpisodes sql.NullString
		rawDoc           sql.NullString
		currentMatchedBy string
	)
	err = tx.QueryRowContext(ctx, `
		SELECT status, matched_library_cache_id, parse_confidence,
		       override_series_id, override_season_number,
		       override_episode_numbers_json, parsed_raw_json,
		       `+matchedByEvidenceSQL+`
		FROM import_queue WHERE id = ?`, id).Scan(
		&status, &matchedID, &parseConfidence,
		&overrideSeries, &overrideSeason, &overrideEpisodes, &rawDoc,
		&currentMatchedBy)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrImportCandidateNotFound
	}
	if err != nil {
		return fmt.Errorf("store: read import candidate %d manual override: %w", id, err)
	}
	if status != string(ImportPendingApproval) {
		return ErrImportCandidateState
	}

	currentEpisodes, err := decodeOverrideEpisodeNumbers(id, overrideEpisodes)
	if err != nil {
		return err
	}
	matchedEqual := (!matchedID.Valid && expected.MatchedLibraryCacheID == 0) ||
		(matchedID.Valid && matchedID.Int64 == expected.MatchedLibraryCacheID)
	if !matchedEqual ||
		parseConfidence.String != expected.ParseConfidence ||
		overrideSeries.Int64 != expected.OverrideSeriesID ||
		!nullableSeasonEqual(overrideSeason, expected.OverrideSeasonNumber) ||
		!overrideEpisodesEqual(currentEpisodes, expected.OverrideEpisodeNumbers) ||
		currentMatchedBy != expected.MatchedBy {
		return ErrImportCandidateRowChanged
	}

	// Validate the target row when the next state names a concrete cache target.
	if next.MatchedLibraryCacheID != 0 {
		var mediaType string
		err := tx.QueryRowContext(ctx,
			`SELECT media_type FROM arr_library_cache WHERE id = ?`,
			next.MatchedLibraryCacheID).Scan(&mediaType)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrLibraryCacheNotFound
		}
		if err != nil {
			return fmt.Errorf("store: read library cache %d: %w", next.MatchedLibraryCacheID, err)
		}
		if mediaType == "movie" &&
			(next.OverrideSeriesID != 0 || next.OverrideSeasonNumber != nil || len(next.OverrideEpisodeNumbers) > 0) {
			return fmt.Errorf("%w: a movie target cannot carry override columns", ErrImportManualOverrideInvalid)
		}
	}

	encodedEpisodes, err := encodeOverrideEpisodeNumbers(next.OverrideEpisodeNumbers)
	if err != nil {
		return fmt.Errorf("store: encode import candidate %d override episodes: %w", id, err)
	}
	var parseConfidenceArg any
	if next.ParseConfidence != "" {
		parseConfidenceArg = next.ParseConfidence
	}

	set := `matched_library_cache_id = ?, parse_confidence = ?, override_series_id = ?,
	        override_season_number = ?, override_episode_numbers_json = ?,
	        auto_match_attempts = 0, auto_match_last_attempt_at = NULL,
	        updated_at = CURRENT_TIMESTAMP`
	setArgs := []any{
		nullableInt64OrNil(next.MatchedLibraryCacheID),
		parseConfidenceArg,
		nullableInt64OrNil(next.OverrideSeriesID),
		nullableSeasonOrNil(next.OverrideSeasonNumber),
		encodedEpisodes,
	}
	if next.ClearMatchedBy || next.IsManualAssignment() {
		docSet, docArgs, err := clearIdentityMatchEvidence(id, rawDoc)
		if err != nil {
			// A corrupt document must not block an operator's write; the
			// identity member cannot be cleared, but the match columns still
			// move exactly as the existing manual pick does.
			slog.Default().Warn("store: manual override leaving a malformed parsed_raw_json untouched",
				"component", "store", "queue_id", id, "error", err)
		} else if docSet != "" {
			set += ", " + docSet
			setArgs = append(setArgs, docArgs...)
		}
	}

	expectedEpisodes, err := encodeOverrideEpisodeNumbers(expected.OverrideEpisodeNumbers)
	if err != nil {
		return fmt.Errorf("store: encode import candidate %d expected override episodes: %w", id, err)
	}
	statusClause, statusArgs := importStatusEquals("status", ImportPendingApproval)
	args := append([]any(nil), setArgs...)
	args = append(args, id)
	args = append(args, statusArgs...)
	args = append(args,
		nullableInt64OrNil(expected.MatchedLibraryCacheID),
		expected.ParseConfidence,
		nullableInt64OrNil(expected.OverrideSeriesID),
		nullableSeasonOrNil(expected.OverrideSeasonNumber),
		expectedEpisodes,
		expected.MatchedBy)

	res, err := tx.ExecContext(ctx, `
		UPDATE import_queue SET `+set+`
		WHERE id = ? AND `+statusClause+`
		  AND matched_library_cache_id IS ?
		  AND COALESCE(parse_confidence, '') = ?
		  AND override_series_id IS ?
		  AND override_season_number IS ?
		  AND override_episode_numbers_json IS ?
		  AND `+matchedByEvidenceSQL+` = ?`, args...)
	if err != nil {
		return fmt.Errorf("store: apply import candidate %d manual override: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("store: apply import candidate %d manual override rows: %w", id, err)
	}
	if n != 1 {
		var currentStatus string
		qerr := tx.QueryRowContext(ctx,
			`SELECT status FROM import_queue WHERE id = ?`, id).Scan(&currentStatus)
		if errors.Is(qerr, sql.ErrNoRows) {
			return ErrImportCandidateNotFound
		}
		if qerr != nil {
			return fmt.Errorf("store: re-read import candidate %d after override miss: %w", id, qerr)
		}
		if currentStatus != string(ImportPendingApproval) {
			return ErrImportCandidateState
		}
		return ErrImportCandidateRowChanged
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit import candidate %d manual override: %w", id, err)
	}
	return nil
}

func nullableSeasonEqual(current sql.NullInt64, expected *int) bool {
	if !current.Valid {
		return expected == nil
	}
	return expected != nil && int64(*expected) == current.Int64
}
