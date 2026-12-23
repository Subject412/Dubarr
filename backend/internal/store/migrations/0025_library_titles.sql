-- 0025: mirrored title variants for translation-aware matching (#552).
--
-- One row per matchable title of an arr_library_cache row: the primary title,
-- its original title (when different), Sonarr series translations, and Radarr
-- alternate titles. Keyed by library_cache_id so the existing ON DELETE CASCADE
-- lifecycle applies. normalised_title is Go store.NormaliseTitle at write time
-- (lowercase, whitespace-collapse, diacritic fold); the backfill below is
-- best-effort ASCII lower/trim and is repaired by the next sync pass.
--
-- schema.sql is NOT edited: it mirrors 0001_initial.sql; 0002-0025 are forward
-- migrations.

CREATE TABLE IF NOT EXISTS arr_library_titles (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    library_cache_id INTEGER NOT NULL REFERENCES arr_library_cache(id) ON DELETE CASCADE,
    language TEXT NOT NULL DEFAULT '',     -- ISO 639-1 for Sonarr translations; '' otherwise
    title TEXT NOT NULL,
    normalised_title TEXT NOT NULL,
    source TEXT NOT NULL CHECK (source IN (
        'primary', 'original', 'sonarr_translation', 'radarr_alternate'
    )),
    UNIQUE (library_cache_id, source, language, title)
);

CREATE INDEX IF NOT EXISTS idx_arr_library_titles_norm
    ON arr_library_titles(normalised_title, library_cache_id);
CREATE INDEX IF NOT EXISTS idx_arr_library_titles_cache
    ON arr_library_titles(library_cache_id);

-- Coordinate lookups for ExactTitleMatches (no title prefilter; diacritics are
-- folded in Go, which SQLite NOCASE cannot do).
CREATE INDEX IF NOT EXISTS idx_arr_cache_movie_year
    ON arr_library_cache(media_type, arr_instance_id, year);
CREATE INDEX IF NOT EXISTS idx_arr_cache_episode_coord
    ON arr_library_cache(media_type, arr_instance_id, season_number, episode_number);

-- Best-effort backfill for existing rows; the next poller pass writes exact
-- folded values. Original is skipped when identical to primary.
INSERT OR IGNORE INTO arr_library_titles
    (library_cache_id, language, title, normalised_title, source)
SELECT id, '', title, lower(trim(title)), 'primary'
  FROM arr_library_cache
 WHERE trim(title) <> '';

INSERT OR IGNORE INTO arr_library_titles
    (library_cache_id, language, title, normalised_title, source)
SELECT id, '', trim(original_title), lower(trim(original_title)), 'original'
  FROM arr_library_cache
 WHERE original_title IS NOT NULL
   AND trim(original_title) <> ''
   AND lower(trim(original_title)) <> lower(trim(title));
