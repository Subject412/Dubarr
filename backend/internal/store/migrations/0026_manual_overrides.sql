-- 0026: manual bulk-match overrides and mirrored episode air dates (#552 part 2).
--
-- Additive forward migration. schema.sql mirrors 0001_initial.sql and is not edited.
--
-- import_queue.override_series_id is the pinned Sonarr seriesId of a manual
-- "Set series" assignment; override_season_number and
-- override_episode_numbers_json pin the coordinates and win over the filename
-- parse. All three are NULL when the row carries no pinned override.
-- override_episode_numbers_json is a JSON array of non-negative integers
-- (sorted/deduped: one element for a single episode, more for a multi-episode
-- override); validation lives in the store writer.
--
-- arr_library_cache.air_date mirrors the Sonarr episode air date (YYYY-MM-DD) for
-- the manual-match episode picker; NULL for movies and legacy rows until the next
-- sync or rescan writes it.
ALTER TABLE import_queue ADD COLUMN override_series_id INTEGER;
ALTER TABLE import_queue ADD COLUMN override_season_number INTEGER;
ALTER TABLE import_queue ADD COLUMN override_episode_numbers_json TEXT;
ALTER TABLE arr_library_cache ADD COLUMN air_date TEXT;

-- Coordinate/season lookups for the series pickers and episode resolution.
CREATE INDEX IF NOT EXISTS idx_arr_cache_series_coord
    ON arr_library_cache(series_id, season_number, episode_number);
