// Persisted incremental Sonarr sync state (#605, migration 0028).
//
// arr_sync_state holds one row per arr instance: the connection base URL the
// state belongs to, the newest Sonarr history id already applied to the cache,
// the last successful full pass and the digest of the tag/root-folder snapshot
// that pass observed. arr_series_sync_state holds the last observed series
// fingerprint per series, so one GET /series can detect added, removed and
// metadata-changed series without re-reading every unchanged episode list.
// Both tables cascade with arr_instances.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ArrSyncState is one instance's persisted incremental Sonarr cursor.
// LastFullSyncAt is zero when no full pass has been recorded (stored NULL).
type ArrSyncState struct {
	// BaseURL is the arr connection base URL the state belongs to; a
	// retargeted connection must not reuse the old cursor.
	BaseURL string
	// SonarrHistoryID is the newest applied Sonarr history record id
	// (0 = none applied yet).
	SonarrHistoryID int64
	// LastFullSyncAt is when the last full pass succeeded.
	LastFullSyncAt time.Time
	// MetadataDigest is the digest of the tag/root-folder snapshot the
	// cache was built from.
	MetadataDigest string
}

// ArrSyncState reads instanceID's persisted Sonarr sync state. A missing row
// returns the zero state and ok false with no error: a new install or upgraded
// database has no state and its first pass must be a full pass. A stored
// timestamp that cannot be decoded is an error, never a silent zero.
func (s *Store) ArrSyncState(ctx context.Context, instanceID int64) (ArrSyncState, bool, error) {
	if instanceID <= 0 {
		return ArrSyncState{}, false, errors.New("store: arr sync state needs an arr instance id")
	}
	var (
		state       ArrSyncState
		lastFullRaw sql.NullString
	)
	err := s.DB.QueryRowContext(ctx,
		`SELECT base_url, sonarr_history_id, last_full_sync_at, metadata_digest
		   FROM arr_sync_state
		  WHERE arr_instance_id = ?`, instanceID).
		Scan(&state.BaseURL, &state.SonarrHistoryID, &lastFullRaw, &state.MetadataDigest)
	if errors.Is(err, sql.ErrNoRows) {
		return ArrSyncState{}, false, nil
	}
	if err != nil {
		return ArrSyncState{}, false, fmt.Errorf("store: read arr sync state for instance %d: %w", instanceID, err)
	}
	if lastFullRaw.Valid && strings.TrimSpace(lastFullRaw.String) != "" {
		parsed, ok := ParseTimestamp(lastFullRaw.String)
		if !ok {
			return ArrSyncState{}, false, fmt.Errorf(
				"store: arr sync state for instance %d has invalid last_full_sync_at %q",
				instanceID, lastFullRaw.String)
		}
		state.LastFullSyncAt = parsed
	}
	return state, true, nil
}

// SaveArrSyncState upserts instanceID's persisted Sonarr sync state. A zero
// LastFullSyncAt is stored as SQL NULL ("never full-synced"); a non-zero value
// is stored in UTC at the schema's DATETIME resolution. The foreign key
// requires an existing arr_instances row.
func (s *Store) SaveArrSyncState(ctx context.Context, instanceID int64, state ArrSyncState) error {
	if instanceID <= 0 {
		return errors.New("store: arr sync state needs an arr instance id")
	}
	if state.SonarrHistoryID < 0 {
		return fmt.Errorf("store: arr sync state sonarr history id %d must not be negative", state.SonarrHistoryID)
	}
	var lastFull sql.NullString
	if !state.LastFullSyncAt.IsZero() {
		lastFull = sql.NullString{
			String: state.LastFullSyncAt.UTC().Format(sqliteTimestampLayout),
			Valid:  true,
		}
	}
	if _, err := s.DB.ExecContext(ctx,
		`INSERT INTO arr_sync_state
		 (arr_instance_id, base_url, sonarr_history_id, last_full_sync_at, metadata_digest)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT(arr_instance_id) DO UPDATE SET
		     base_url = excluded.base_url,
		     sonarr_history_id = excluded.sonarr_history_id,
		     last_full_sync_at = excluded.last_full_sync_at,
		     metadata_digest = excluded.metadata_digest`,
		instanceID, state.BaseURL, state.SonarrHistoryID, lastFull, state.MetadataDigest); err != nil {
		return fmt.Errorf("store: save arr sync state for instance %d: %w", instanceID, err)
	}
	return nil
}

// ArrSeriesStates returns instanceID's persisted series fingerprints keyed by
// series id. A non-nil empty map is returned when none are stored.
func (s *Store) ArrSeriesStates(ctx context.Context, instanceID int64) (map[int64]string, error) {
	if instanceID <= 0 {
		return nil, errors.New("store: arr series sync state needs an arr instance id")
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT series_id, fingerprint
		   FROM arr_series_sync_state
		  WHERE arr_instance_id = ?
		  ORDER BY series_id`, instanceID)
	if err != nil {
		return nil, fmt.Errorf("store: read arr series sync state for instance %d: %w", instanceID, err)
	}
	defer rows.Close()

	states := make(map[int64]string)
	for rows.Next() {
		var (
			seriesID    int64
			fingerprint string
		)
		if err := rows.Scan(&seriesID, &fingerprint); err != nil {
			return nil, fmt.Errorf("store: scan arr series sync state: %w", err)
		}
		states[seriesID] = fingerprint
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate arr series sync state for instance %d: %w", instanceID, err)
	}
	return states, nil
}

func validateArrSeriesStates(states map[int64]string) error {
	for seriesID, fingerprint := range states {
		if seriesID <= 0 {
			return fmt.Errorf("store: arr series sync state series id %d must be positive", seriesID)
		}
		if fingerprint == "" {
			return fmt.Errorf("store: arr series sync state for series %d needs a fingerprint", seriesID)
		}
	}
	return nil
}

// ReplaceArrSeriesStates replaces every persisted series fingerprint for
// instanceID in one transaction. An empty map clears the instance's rows.
// Validation runs before the transaction; the foreign key requires an existing
// arr_instances row whenever rows are inserted.
func (s *Store) ReplaceArrSeriesStates(ctx context.Context, instanceID int64, states map[int64]string) error {
	if instanceID <= 0 {
		return errors.New("store: arr series sync state needs an arr instance id")
	}
	if err := validateArrSeriesStates(states); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin arr series sync state replace: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`DELETE FROM arr_series_sync_state WHERE arr_instance_id = ?`, instanceID); err != nil {
		return fmt.Errorf("store: clear arr series sync state for instance %d: %w", instanceID, err)
	}
	now := time.Now().UTC().Format(sqliteTimestampLayout)
	for seriesID, fingerprint := range states {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO arr_series_sync_state
			 (arr_instance_id, series_id, fingerprint, updated_at)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(arr_instance_id, series_id) DO UPDATE SET
			     fingerprint = excluded.fingerprint,
			     updated_at = excluded.updated_at`,
			instanceID, seriesID, fingerprint, now); err != nil {
			return fmt.Errorf("store: insert arr series sync state for series %d: %w", seriesID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit arr series sync state replace for instance %d: %w", instanceID, err)
	}
	return nil
}

// UpdateArrSeriesStates applies incremental series fingerprint changes for
// instanceID in one transaction. Deletes run before upserts, so an id present
// in both is left upserted with the new fingerprint. Empty upserts and deletes
// are a no-op that performs no SQL. Validation runs before any write.
func (s *Store) UpdateArrSeriesStates(ctx context.Context, instanceID int64, upserts map[int64]string, deletes []int64) error {
	if instanceID <= 0 {
		return errors.New("store: arr series sync state needs an arr instance id")
	}
	if err := validateArrSeriesStates(upserts); err != nil {
		return err
	}
	for _, seriesID := range deletes {
		if seriesID <= 0 {
			return fmt.Errorf("store: arr series sync state delete series id %d must be positive", seriesID)
		}
	}
	if len(upserts) == 0 && len(deletes) == 0 {
		return nil
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("store: begin arr series sync state update: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	for _, seriesID := range deletes {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM arr_series_sync_state
			  WHERE arr_instance_id = ? AND series_id = ?`, instanceID, seriesID); err != nil {
			return fmt.Errorf("store: delete arr series sync state for series %d: %w", seriesID, err)
		}
	}
	now := time.Now().UTC().Format(sqliteTimestampLayout)
	for seriesID, fingerprint := range upserts {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO arr_series_sync_state
			 (arr_instance_id, series_id, fingerprint, updated_at)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT(arr_instance_id, series_id) DO UPDATE SET
			     fingerprint = excluded.fingerprint,
			     updated_at = excluded.updated_at`,
			instanceID, seriesID, fingerprint, now); err != nil {
			return fmt.Errorf("store: upsert arr series sync state for series %d: %w", seriesID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("store: commit arr series sync state update for instance %d: %w", instanceID, err)
	}
	return nil
}
