-- 0028: persisted incremental Sonarr sync state (#605).
--
-- Additive forward migration; schema.sql mirrors 0001_initial.sql and is not
-- edited. arr_sync_state has one row per arr instance: the last applied Sonarr
-- history id, the last successful full pass, the base URL the state belongs to
-- (a retargeted connection must not reuse the old cursor), and the digest of
-- the tag/root-folder snapshot the cache was built from. arr_series_sync_state
-- remembers every series seen in the last full pass and the fingerprint of its
-- mirrored series fields, so one GET /series detects added, removed and
-- metadata-changed series without re-reading unchanged episode lists. Both
-- tables cascade with arr_instances. Existing installs have no rows, so their
-- first pass after upgrade is a full pass.
CREATE TABLE IF NOT EXISTS arr_sync_state (
    arr_instance_id INTEGER PRIMARY KEY REFERENCES arr_instances(id) ON DELETE CASCADE,
    base_url TEXT NOT NULL DEFAULT '',
    sonarr_history_id INTEGER NOT NULL DEFAULT 0,
    last_full_sync_at DATETIME,
    metadata_digest TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS arr_series_sync_state (
    arr_instance_id INTEGER NOT NULL REFERENCES arr_instances(id) ON DELETE CASCADE,
    series_id INTEGER NOT NULL,
    fingerprint TEXT NOT NULL,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (arr_instance_id, series_id)
);
