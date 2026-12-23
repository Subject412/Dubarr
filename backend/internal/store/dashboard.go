package store

import (
	"context"
	"database/sql"
	"fmt"
)

// DashboardArrInstance is one arr_instances row with the same health columns
// ArrLibraryHealth reports, plus its id so a dashboard coverage entry can be
// joined to the cache rows it owns. Disabled rows are included: the dashboard
// service decides which rows are listed (enabled rows plus configured
// connections), while the store returns the complete health snapshot.
type DashboardArrInstance struct {
	ID            int64
	Kind          string
	Name          string
	Enabled       bool
	LastSyncAt    sql.NullString
	LastAttemptAt sql.NullString
	LastOK        sql.NullBool
	LastError     sql.NullString
	ItemsSeen     int64
}

// DashboardArrInstances lists every arr_instances row with its sync health and
// arr_library_cache row count, ordered by kind, name and id. It is the same
// query as ArrLibraryHealth plus i.id; no writes.
func (s *Store) DashboardArrInstances(ctx context.Context) ([]DashboardArrInstance, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT i.id, `+arrInstanceHealthColumns+`
		 FROM arr_instances i`+arrInstanceHealthOrder)
	if err != nil {
		return nil, fmt.Errorf("store: read dashboard arr instances: %w", err)
	}
	defer rows.Close()

	out := []DashboardArrInstance{}
	for rows.Next() {
		var row DashboardArrInstance
		if err := rows.Scan(&row.ID, &row.Kind, &row.Name, &row.Enabled,
			&row.LastSyncAt, &row.LastAttemptAt, &row.LastOK, &row.LastError,
			&row.ItemsSeen); err != nil {
			return nil, fmt.Errorf("store: scan dashboard arr instance: %w", err)
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate dashboard arr instances: %w", err)
	}
	return out, nil
}

// DashboardCoverageRow is one arr_library_cache row for an enabled instance,
// carrying exactly the fields the dashboard coverage aggregation needs.
// AudioLanguages is decoded from audio_languages_json; an unreadable row is an
// error, matching the Library list reads.
type DashboardCoverageRow struct {
	ArrInstanceID        int64
	MediaType            string
	SeriesID             int64
	OriginalLanguageISO2 string
	AudioLanguages       []string
	Monitored            bool
}

// DashboardCoverageRows returns every cache row owned by an enabled arr
// instance with its audio languages decoded. It is one query; the dashboard
// aggregates in Go instead of parsing JSON in SQL or issuing per-title reads.
// Disabled instances contribute no rows (their cache is provenance only).
func (s *Store) DashboardCoverageRows(ctx context.Context) ([]DashboardCoverageRow, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT c.arr_instance_id, c.media_type, COALESCE(c.series_id, 0),
		        COALESCE(c.original_language_iso2, ''),
		        COALESCE(c.audio_languages_json, '[]'),
		        COALESCE(c.monitored, 0)
		 FROM arr_library_cache c
		 JOIN arr_instances i ON i.id = c.arr_instance_id
		 WHERE i.enabled = 1
		 ORDER BY c.arr_instance_id, c.media_type, COALESCE(c.series_id, 0), c.id`)
	if err != nil {
		return nil, fmt.Errorf("store: read dashboard coverage rows: %w", err)
	}
	defer rows.Close()

	out := []DashboardCoverageRow{}
	for rows.Next() {
		var (
			row       DashboardCoverageRow
			audioJSON string
		)
		if err := rows.Scan(&row.ArrInstanceID, &row.MediaType, &row.SeriesID,
			&row.OriginalLanguageISO2, &audioJSON, &row.Monitored); err != nil {
			return nil, fmt.Errorf("store: scan dashboard coverage row: %w", err)
		}
		languages, err := decodeAudioLanguages(audioJSON)
		if err != nil {
			return nil, fmt.Errorf("store: dashboard coverage row: %w", err)
		}
		row.AudioLanguages = languages
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate dashboard coverage rows: %w", err)
	}
	return out, nil
}

// DashboardVaultTrackPaths returns every audio_tracks.file_path (relative or
// legacy absolute), ordered by row id. Its length is the dashboard's "tracks
// stored" count: every archived track row, regardless of set state, including
// legacy rows.
func (s *Store) DashboardVaultTrackPaths(ctx context.Context) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT COALESCE(file_path, '') FROM audio_tracks ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("store: read dashboard vault track paths: %w", err)
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, fmt.Errorf("store: scan dashboard vault track path: %w", err)
		}
		out = append(out, path)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate dashboard vault track paths: %w", err)
	}
	return out, nil
}
