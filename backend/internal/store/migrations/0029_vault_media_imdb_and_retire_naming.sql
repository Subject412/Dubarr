-- 0029: persist vault_media.imdb_id and retire the vault.naming setting.
-- schema.sql mirrors 0001_initial.sql and is not edited; applied migrations
-- 0001-0028 are untouched.
--
-- 1. vault_media.imdb_id lets a matched title or an orphan keep its [imdb-...]
--    bracket so Organise re-renders the canonical filename without stripping it.
-- 2. Backfill existing rows from the arr mirror: movies by tmdb_id, series by
--    tvdb_id (Sonarr episode cache rows carry the series tvdb id). Newest cache
--    row wins; empty/NULL IMDb values are ignored.
-- 3. Delete the retired vault.naming settings row. No compatibility shim; the
--    key is removed from settings.KnownKeys by U2.

ALTER TABLE vault_media ADD COLUMN imdb_id TEXT;

UPDATE vault_media
   SET imdb_id = (
       SELECT LOWER(TRIM(c.imdb_id))
         FROM arr_library_cache c
        WHERE c.media_type = 'movie'
          AND c.tmdb_id = vault_media.tmdb_id
          AND c.imdb_id IS NOT NULL
          AND TRIM(c.imdb_id) <> ''
        ORDER BY c.id DESC
        LIMIT 1
   )
 WHERE media_type = 'movie'
   AND tmdb_id IS NOT NULL
   AND imdb_id IS NULL;

UPDATE vault_media
   SET imdb_id = (
       SELECT LOWER(TRIM(c.imdb_id))
         FROM arr_library_cache c
        WHERE c.media_type = 'episode'
          AND c.tvdb_id = vault_media.tvdb_id
          AND c.imdb_id IS NOT NULL
          AND TRIM(c.imdb_id) <> ''
        ORDER BY c.id DESC
        LIMIT 1
   )
 WHERE media_type = 'series'
   AND tvdb_id IS NOT NULL
   AND imdb_id IS NULL;

DELETE FROM settings WHERE key = 'vault.naming';
