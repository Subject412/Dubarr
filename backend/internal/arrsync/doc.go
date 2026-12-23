// Package arrsync keeps arr_library_cache in step with the configured Radarr
// and Sonarr instances.
//
// One pass walks every enabled connection in settings arr.connections, lists
// its library with the arr clients (Radarr GET /api/v3/movie, Sonarr
// GET /api/v5/series plus GET /api/v5/episode?seriesId=N asking for the
// episodeFile sub-resource), resolves each item's target video and caches the
// Processing Gate verdict, then applies the snapshot as a diff: new rows are
// inserted, changed rows are updated in place (ids survive), unchanged rows are
// left alone and vanished rows are deleted (see store.SyncLibraryCache).
//
// Sonarr scheduled passes are incremental: the poller persists a
// per-instance sync state (connection base URL, newest applied history record
// id, last successful full pass, tag/root-folder digest) and per-series
// fingerprints in arr_sync_state / arr_series_sync_state. A scheduled pass
// always reads tags, root folders and the series list, then scans Sonarr
// history newest-first for records newer than the cursor (bounded pages), and
// fetches episodes only for series that are new, metadata-changed or named by
// history; a series that vanished from the listing is removed by scoped delete
// with zero episode reads. Unchanged steady state is four reads and zero episode
// reads; a per-series fetch error aborts before any cache or cursor write, and
// history failure or an over-limit delta degrades to one bounded full
// reconcile rather than a retry loop.
//
// A full reconcile runs on the first pass (no persisted state), when the
// connection base URL or tag/root-folder digest changes, once the fixed 24 h
// full-reconcile interval has elapsed, and on every manual refresh (Sync or
// Trigger). The periodic reconcile and manual refresh repair changes history
// does not report, such as episode metadata edits or deletions. Radarr keeps
// its three-GET full snapshot pass.
//
// Credentials are read from internal/secrets under arr.<kind>.api_key and
// re-encrypted into arr_instances.api_key_enc, so the cache's foreign key has a
// real instance row without duplicating key storage. Keys are never logged.
//
// The background loop wakes at the shorter of the two per-product cadences,
// settings arr.radarr.options and arr.sonarr.options (settled default 300 s).
// One wake timer serves both kinds: on
// each wake only the kinds whose own interval has elapsed are passed, so a slow
// product is never read by the fast product's wake. A pass never stops the
// loop: per-instance and per-pass panics are recovered and logged, and a failed
// instance leaves its previous cache intact.
package arrsync
