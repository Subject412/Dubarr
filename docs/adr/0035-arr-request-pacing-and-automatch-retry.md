# Pace arr requests through one per-instance gate and persist auto-match retries

Sonarr and Radarr enforce no incoming `/api` rate limit: their source
(Sonarr v5.0.0.3041, Radarr v7.0.3.10918) has no request limiter, no 429 or
`Retry-After` response, and no per-key bucket; the only throttle in either app is
Sonarr's failed-login lockout. Their SQLite database is WAL with a 1 s busy
timeout, so reads are cheap but concurrent writes should be serialized. A client
that polls and parses aggressively is bounded by the arr's own CPU and database,
not by an app policy.

Dubarr still needs its own discipline. Without an outbound limiter, automatic
matching woke only after each arr library poll pass (5 minutes by default, 15
minutes is a valid setting), handled at most 25 rows per pass from a
process-local cursor, and then slept. A backlog of ~50 rows crawled over two
passes, and because the Library Import page polled only while a row was
extracting or completing, background matches never refreshed in the UI — the
feature looked dead while the API kept working.

## The decision

**One request gate per arr instance** (`internal/arrgate`), with fixed central
defaults (constants, not settings). A canonical instance key is kind plus
normalised base URL. Two classes share the gate:

- normal: 60 requests/min (one token per second refill, burst at most 5);
- lookup (`/series/lookup`, `/movie/lookup` — the calls that reach external
  metadata providers): 10 requests/min, burst 1, concurrency 1, with a
  successful-only LRU cache (10 min TTL, 1024 entries, single-flight for
  identical keys; errors and blank terms are never cached).

Every production arr client goes through the gate: library polls, identify and
parse, lookups, per-item rescans and connection tests. Requests queue rather than
drop. Interactive requests (row or bulk Identify, Test connection, Manual
Refresh, library rescan) are marked with a priority context and dispatched ahead
of background waiters in the same bucket — priority never bypasses the pace.

The gate pauses only on real back-pressure: a 429 or 5xx honours `Retry-After`
(delta-seconds or HTTP-date) up to a 5-minute cap, or otherwise pauses for a
short exponential 1 s → 2 s → 4 s … 30 s; the failure streak clears on success.
GET retries up to 3 total attempts while the context allows; POST is never
retried automatically. There is no fixed cooldown.

**A continuous auto-match worker** is started at boot in one goroutine,
decoupled from the arr poll cadence. It drains every due eligible pending row
(id order, no row cap), records each attempt before matching, and sleeps until
the earliest next due time; it is woken by ingest, a completed poll pass, row
edits and manual Identify. Attempts persist per row (`auto_match_attempts`,
`auto_match_last_attempt_at`, migration 0027). After increment, the retry gaps
are 1 minute, 10 minutes, 1 hour, then 24 hours capped. Manual Identify,
reprocess (`ApplyImportManualOverride`), requeue and restore reset the schedule
to 0/NULL inside their existing guarded writes; each successful edit path wakes
the worker so the row is tried without waiting for a stale timer.

`GET /api/watch/files` carries `auto_match: {active, queued}` on every response
branch: `queued` is the count of due eligible unmatched pending rows including
the one in flight, and backed-off rows are neither counted nor active. The
Library Import page polls every ~2 s while `active` is true (or while a row is
extracting/completed). So background work started outside the page (a scanner
ingest, a poll-pass wake, a retry timer) is discovered and a wake-triggering
operator action cannot race the worker start, the page also runs a slow ~5 s
idle poll while mounted and opens a 15 s optimistic ~2 s polling window after
an action that wakes the worker (Identify, Clear overrides, Requeue, reprocess,
manual match); the Dashboard keeps no idle poll. Once idle and the window
closes, Library Import returns to the 5 s cadence. Polling stops in a hidden
tab under TanStack Query's default focus behaviour. The channel stays REST — no
WebSocket or SSE.

`arr_status` and `arr_kind` are populated for every candidate from the
listing-wide availability diagnosis, so the row action can gate arr Identify on
a reachable connection and show **Fix connection(s)** otherwise.

## Why not the alternatives

- **User-configurable rates**: the arrs enforce no ceiling to adapt to; one
  central constant is tunable and testable. A setting can be added later if a
  real deployment needs it.
- **Keep burst-per-pass + long interval**: a 25-row burst followed by a 5–15
  minute sleep starves interactive actions and makes backlogs crawl; a smooth
  bucket keeps load even and the UI honest.
- **Separate unlimited interactive bucket**: a burst of clicks could overwhelm an
  instance; priority inside one paced bucket keeps the ceiling while never
  queueing an operator action behind background work.
- **WebSocket/SSE progress**: the app is REST-only (AGENTS.md); 2-second polling
  only while work is active costs almost nothing against a local API.

## Consequences

- A 50-row backlog drains in about a minute, one row at a time; automatic match
  DB writes are serialized in the worker goroutine.
- Pacing state (tokens, pauses, lookup cache) is in memory per process; a
  restart resets it, while attempt counts and last-attempt times survive in
  SQLite. Existing rows read `0`/`NULL`, i.e. immediately due.
- Lookups are cached for 10 minutes, so repeated Identify on the same term does
  not hit external metadata providers; errors are never cached.
- Backed-off rows do not keep the UI polling; a manual Identify, an edited row
  or a fresh poll pass wakes the worker and retries.
- No outbound pacing of ffmpeg/media work is implied — this decision covers arr
  HTTP requests only.

Status: accepted
