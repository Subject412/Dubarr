package store

import (
	"context"
	"fmt"
	"time"
)

// AutoMatchRowState is the persisted automatic-match retry state of one
// eligible import_queue row (migration 0027). LastAttempt is the raw UTC
// DATETIME text ("YYYY-MM-DD HH:MM:SS"), empty when the column is NULL.
type AutoMatchRowState struct {
	ID          int64
	Attempts    int
	LastAttempt string
}

// autoMatchEligibleWhere builds the shared eligibility predicate for automatic
// match reads and writes: pending_approval, no arr match, not a manual pick and
// no pinned override column. A row with a match may be an operator's manual
// pick, which auto-match must never touch. The status predicate comes from
// importStatusEquals so no SQL guard retypes the lifecycle vocabulary.
func autoMatchEligibleWhere() (string, []any) {
	statusClause, statusArgs := importStatusEquals("status", ImportPendingApproval)
	clause := statusClause + `
		  AND matched_library_cache_id IS NULL
		  AND COALESCE(parse_confidence, '') <> ?
		  AND override_series_id IS NULL AND override_season_number IS NULL
		  AND override_episode_numbers_json IS NULL`
	args := make([]any, 0, len(statusArgs)+1)
	args = append(args, statusArgs...)
	args = append(args, parseConfidenceManual)
	return clause, args
}

// ListAutoMatchCandidates returns every eligible pending row with its attempt
// schedule, ordered by id and with NO limit. It is the continuous worker's
// drain selector: the old 25-row pass cap is gone. Eligibility is
// pending_approval, no match, not manual and no pinned override.
func (s *Store) ListAutoMatchCandidates(ctx context.Context) ([]AutoMatchRowState, error) {
	where, whereArgs := autoMatchEligibleWhere()
	rows, err := s.DB.QueryContext(ctx, `
		SELECT id, auto_match_attempts, COALESCE(auto_match_last_attempt_at, '')
		FROM import_queue
		WHERE `+where+`
		ORDER BY id`, whereArgs...)
	if err != nil {
		return nil, fmt.Errorf("store: list auto-match candidates: %w", err)
	}
	defer rows.Close()

	out := []AutoMatchRowState{}
	for rows.Next() {
		var row AutoMatchRowState
		if err := rows.Scan(&row.ID, &row.Attempts, &row.LastAttempt); err != nil {
			return nil, fmt.Errorf("store: scan auto-match candidate: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate auto-match candidates: %w", err)
	}
	return out, nil
}

// MarkAutoMatchAttempt records one started automatic-match attempt on an
// eligible row: it increments auto_match_attempts and stores at as the UTC
// DATETIME last attempt. It is a guarded status-preserving UPDATE (the row
// stays pending_approval, so no transition applies) and never touches
// updated_at. applied is false when the row changed eligibility, left pending
// or vanished, which the worker treats as a skip.
func (s *Store) MarkAutoMatchAttempt(ctx context.Context, id int64, at time.Time) (bool, error) {
	where, whereArgs := autoMatchEligibleWhere()
	args := make([]any, 0, 2+len(whereArgs))
	args = append(args, at.UTC().Format(sqliteTimestampLayout), id)
	args = append(args, whereArgs...)
	res, err := s.DB.ExecContext(ctx, `
		UPDATE import_queue
		SET auto_match_attempts = auto_match_attempts + 1,
		    auto_match_last_attempt_at = ?
		WHERE id = ? AND `+where, args...)
	if err != nil {
		return false, fmt.Errorf("store: mark auto-match attempt for import candidate %d: %w", id, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("store: mark auto-match attempt rows for import candidate %d: %w", id, err)
	}
	return n == 1, nil
}

// ResetAutoMatchAttempts clears a pending row's automatic-match schedule
// (attempts 0, last attempt NULL). The pending_approval guard makes a row that
// left pending a no-op. Manual Identify calls this; edited-row paths reset in
// their own guarded writes instead.
func (s *Store) ResetAutoMatchAttempts(ctx context.Context, id int64) error {
	statusClause, statusArgs := importStatusEquals("status", ImportPendingApproval)
	args := make([]any, 0, 1+len(statusArgs))
	args = append(args, id)
	args = append(args, statusArgs...)
	if _, err := s.DB.ExecContext(ctx, `
		UPDATE import_queue
		SET auto_match_attempts = 0, auto_match_last_attempt_at = NULL
		WHERE id = ? AND `+statusClause, args...); err != nil {
		return fmt.Errorf("store: reset auto-match attempts for import candidate %d: %w", id, err)
	}
	return nil
}
