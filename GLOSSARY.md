# Dubarr

Dubarr archives dubbing/lektor audio from source files and muxes it, time-synchronized, into tagged target MKVs in a Radarr/Sonarr-managed library. This glossary fixes the language for that workflow.

## Language

### Media & flow

**Source**:
An incoming video file in the Watch Folder whose audio tracks are wanted (e.g. Polish dubbing or lektor), typically a lower-quality release. Its dub tracks are extracted losslessly into the Audio Vault after approval; a reference-only track may be stored compressed when the operator opts in (ADR-0031).
_Avoid_: upload, input file

**Target**:
The library MKV into which a synchronized track is muxed. Its video stream is never transcoded or altered.
_Avoid_: destination, output file

**Audio Vault**:
The write-once archive of extracted audio tracks, kept separate from the video library so that deleting or replacing a video never deletes archived audio. Its left-nav page is labelled **Library** (renamed in 0.8.0); the domain term stays Audio Vault so it is never read as the arr library.
_Avoid_: archive, repository; "library" as a synonym for the vault

**Archival Track**:
A vault track that may be muxed into a Target. It is stored at source fidelity — a byte copy, never re-encoded — because its quality is the product.
_Avoid_: dub track (a dub can also serve as a reference), lossless copy

**Reference-only Track**:
A vault track kept only to give the sync engine a shared-language timing signal; it is never a mux source. When the operator enables reference compression it is stored as Opus at ingest (ADR-0031); otherwise it is a byte copy like any track.
_Avoid_: guide track, anchor, lossy vault track

**Source Group**:
The historical `group_uuid` term for the tracks extracted from one source file. The lifecycle unit is now the **Vault Set** (ADR-0028); `group_uuid` stays as immutable ingest provenance and is not a reference key.
_Avoid_: using it as the replacement unit

**Vault Set**:
All tracks extracted from one source file, as one lifecycle unit: one source, one group, one state. A set is replaced as a whole — supplied members move to the new set, unsupplied members are retired to the Vault Trash — and at most one member exists per media, season, episode, language and variant across every set. The database key is `set_id`; `group_uuid` remains the ingest provenance (ADR-0028). A **Vault Import** rebuild creates one active single-member set per imported file (ADR-0036).
_Avoid_: source group (that is the historical `group_uuid` term), batch

**Watch Folder**:
The dropzone scanned for new sources; a file is only picked up once its size is stable across two checks.
_Avoid_: inbox

**Temp Folder**:
The scratch space named by `work_dir` where every job operates on verified copies of vault tracks; it holds files only while a job runs and is cleared afterwards. Nothing is ever modified in place in the Audio Vault.
_Avoid_: work area, workspace, staging, scratch dir

**Organise Plan**:
A previewed list of moves inside the Audio Vault — one row per track, with the source and destination path — produced from the fixed vault filename contract. It writes nothing; a plan with any conflict has no id, so it cannot be applied.
_Avoid_: rename batch, move job

**Organise Run**:
The record of one applied (or attempted) organise plan: how many tracks moved, and whether it completed, was rolled back, or **needs attention** — meaning a file moved but the database could not be updated to match and the listed paths must be checked by hand.
_Avoid_: migration, reorg log

**Vault Filename**:
The fixed, non-configurable name of a vault file: `<Title> (<Year>) [tmdb-<TMDBID>] [imdb-<IMDBID>] [<Variant>] [<Role>].<lang>.mka` for a movie and `<Title> - S<Season:00>E<Episode:00> [tvdb-<TVDBID>] [imdb-<IMDBID>] [<Variant>] [<Role>].<lang>.mka` for an episode. Each id has its own bracket, `[imdb-…]` and `(Year)` are omitted when unknown, `[Variant]` (including `[Standard]`) and `[Role]` (`[Archival]`/`[Reference]`) are always present, the episode title uses the series title, and the folder stays the arr projection. Missing primary id is a hard error; the parser accepts canonical names only (byte-exact round trip). It exists so the catalogue can be rebuilt from disk (ADR-0036; supersedes ADR-0022's template clauses).
_Avoid_: naming template, filename pattern

**Vault Import**:
The Library-page flow (heading **Import media**, route `/vault/import`) that scans the configured vault root for canonical `.mka` files, matches them by primary id to the Mirror Library, presents a selectable preview with mirror-only manual match, and rebuilds `vault_media` / `vault_sets` / `audio_tracks` per imported file. It requires a configured media manager with a populated mirror, never renames or writes a file, and is distinct from **Library Import** (the source queue) (ADR-0036).
_Avoid_: library import (that is the source queue), rebuild job

**Copy-on-Work**:
The contract that every sync, preview, tempo adjustment and mux first copies the needed vault tracks into the temp folder and verifies their checksums before any processing.
_Avoid_: in-place editing

**Library Import**:
The page and queue of detected sources awaiting explicit user approval before any extraction into the Vault; tracks are pre-selected by the Export Policy.
_Avoid_: approval queue, import list

### Sync

**Reference Track**:
A sibling source track or target stream used as the timing reference for cross-correlation, chosen by the Reference Language resolution order.
_Avoid_: guide track, anchor track

**Reference Language**:
The language used to pick the Reference Track: original language first, then any other shared language, then a low-pass fallback against the target's original audio.
_Avoid_: sync language

**Target Language**:
The language of the track being muxed into the Target, stored as its ISO 639-1 code (e.g. pl). Input accepts any form the lookup resolves — `pol`, `polish`, `Polish`, `pt-BR` — and is normalised on save, so a value that resolves to nothing is refused instead of being stored as a language that matches no track.
_Avoid_: dub language, import language

**Original Language**:
The library's original language for the media (from Radarr/Sonarr), used as the first-choice Reference Language.
_Avoid_: source language

**Sync Offset**:
The constant time shift applied to the source track, defined as offset_ms = t_target − t_source; positive delays the source, negative advances it.
_Avoid_: delay, shift, lag

**Sync Hint**:
A time-stamped playhead in the target plus a source shift, submitted from the Sync Bench. It seeds the engine's search and is never the published offset.
_Avoid_: manual offset, override

**Local Lock**:
The sub-second refinement of a Sync Hint around its playhead, returned as feedback while the full analysis runs; it never publishes.
_Avoid_: preview offset, first guess

**Checkpoint**:
One sampling point along the timeline where source and reference are cross-correlated; several checkpoints reveal constant offset, linear drift or mid-file cuts.
_Avoid_: anchor, sync point

**Technique**:
One matcher the sync engine can run on a checkpoint — `waveform` (FFT cross-correlation of the raw samples) or `mfcc` (mel-cepstral correlation, more tolerant of a re-encoded pair and coarser in precision). A technique entry is a rule, not just a name: which matcher, enabled or not, its position in the list, and the condition it runs under.
_Avoid_: matcher (when meaning the configured entry), algorithm

**Technique Pipeline**:
The two-phase routing that applies the technique list. Phase one runs each enabled technique on a checkpoint in list order and keeps the first answer that clears its own gates; phase two gives the `above_drift` entries their turn on the checkpoints that do not sit on the fitted line, once, after every first answer is in.
_Avoid_: strategy chain, fallback ladder

**Match Z**:
The z-score of the winning lag on a checkpoint, measured over the whole lag curve rather than fitted through a few numbers, so it says how sure the match is. `0` means no z was scored — including every report written before 0.5.0 — and is read as "not recorded", never as "unsure". Sync Studio shows it as the **Match z** column of the checkpoint table.
_Avoid_: confidence score, correlation quality (that is the raw peak value, not the z)

**Precision**:
How finely a checkpoint's offset can be placed, in milliseconds: one analysis sample (0.125 ms at 8 kHz) for the waveform technique, one hop for MFCC. A report states the coarsest precision among its checkpoints, so it never claims more resolution than its worst one. Sync Studio renders it as a **±… ms** badge beside the offset, and hides it for the zero sentinel.
_Avoid_: accuracy, error

**Preview Slice**:
A short clip generated for visual inspection in Sync Studio; distinct from an analysis Checkpoint.
_Avoid_: checkpoint (when meaning the studio clip)

**Preview Sample**:
The disposable low-quality video and audio copy generated for the Sync Bench: a six-minute activity-picked window, 360p H.264, separate target and source tracks. It is never the library file and is distinct from a Preview Slice.
_Avoid_: proxy, preview (when meaning the Slice)

**Sample Window**:
The six-minute span of the target chosen for a Preview Sample by an audio-activity score.
_Avoid_: checkpoint window (that is an analysis window)

**Sync Bench**:
The Mux Queue surface that plays a Preview Sample with every target and source track and submits a Sync Hint.
_Avoid_: Sync Studio (that is the chart experiment surface), player

**Drift**:
A speed/FPS mismatch between source and target: the checkpoint offsets form a straight, sloped line (high R², slope above the floor), so the whole track is corrected in one ffmpeg pass by a tempo factor, `atempo = 1 − slope/1000`. Sync Studio badges the fit shape as `drift`. The measured ratio is cross-checked against the source and target container frame rates; a ramp that cannot be confirmed fails the job rather than publishing a constant offset.
_Avoid_: speedup, desync

**Cut**:
The other shape a line fit tells apart: the offset steps once and is flat on both sides, because the film was re-cut or a scene was inserted, and no tempo factor can fix it. A cut needs per-segment work (see Piecewise Sync); Sync Studio badges the shape as `cut` and names the step position.
_Avoid_: jump, splice, edit (when meaning the shape)

**Piecewise Sync**:
The path for a cut dub: the analysis samples the whole film densely, a split-penalty dynamic program locates the joins, and each part of the dub is shifted on its own, in one re-encode of the dub copy. A join is only accepted where both neighbouring runs are confident and the step clears the floor; otherwise the plan is refused and the job surfaces for review. A media file shorter than one dense window is not a failure: it runs the ordinary six-checkpoint plan and records that it did so. On in the **Maximum accuracy** preset, which a fresh install ships; Fast and Balanced leave it off, and an install that has saved a strategy keeps that choice. The settings toggle is **Handle films with a cut or an inserted scene**.
_Avoid_: segmented sync, chunked mux

**Segment**:
One run of the film during which the offset is constant, stated as a start, an end and an offset on the target timeline. An accepted plan's segments must tile the film — first at 0, last at the film's own end, contiguous in between — or the render refuses the plan.
_Avoid_: chunk, part, piece

**Boundary**:
Where one segment ends and the next begins, in film time, carrying the offset step across it and an uncertainty of half the anchor gap — or half the probe bracket when fine join placement ran. A boundary is a claim about a render, so it is only reported where the evidence supports it; the render is what proves it.
_Avoid_: join, split point

**Birth**:
The moment the sync job row is created, which is after extraction has written the vault track — not when the operator approves, because `sync_mux_jobs.target_track_id` is NOT NULL and the vault track does not exist yet at approval. The birth is also where the Processing Gate is consulted, deciding `queued` versus `held`.
_Avoid_: job creation, insert (when meaning this moment)

**Held**:
A sync job that exists but may not start yet: the approval is recorded, the job was born `held` with a reason (`waiting_for_tags`, `missing_target`, `target_changed`), and it promotes itself to `queued` the next time eligibility is projected — no second approval. A held job is not a failure; a withdrawn approval cancels it with `cancelled_by_rejection`. The UI calls it **waiting** and shows the reason as a sentence.
_Avoid_: blocked, stalled, pending

**Needs a Hand**:
The Mux Queue state (`needs_review`) of a sync job whose analysis produced a best-effort offset but no confident verdict. It is not a failure: the operator seeds a new analysis from the Sync Bench, and the engine still owns the published offset.
_Avoid_: manual job, failed job

**Variant**:
The classification of an audio track: dubbing, lektor, original, standard or commentary; commentary is excluded by policy.
_Avoid_: type, kind

**Lektor**:
A Polish voice-over variant where a single reader narrates over the original audio, distinct from full dubbing.
_Avoid_: voice-over (when meaning the Polish variant)

**Untagged Track**:
A source audio stream whose language is unknown; it is surfaced for explicit manual selection and never auto-imported by the Export Policy.
_Avoid_: unknown track

### Policy & eligibility

**Export Policy**:
The configurable rules deciding which source tracks are pre-selected and kept: target languages, original language, extra reference languages, commentary exclusion. By default every policy-selected track is exported; keeping tracks beyond the policy requires explicit opt-in.
_Avoid_: language rules, import policy

**Processing Gate**:
The eligibility check deciding whether a Target may be synced, previewed or muxed. It combines a user-configured filename-tag criterion with an optional arr-metadata criterion (arr tags and root folders); the two sources are AND-ed. Source ingestion into the Audio Vault is never gated (ADR-0005, ADR-0009).

**Eligibility Source**:
The origin of a Processing Gate criterion: `filename` (tags in the Target's basename), `arr` (Radarr/Sonarr tags and root folders), or `both`.
_Avoid_: gate mode

**Eligibility Status**:
A target's state, shown in the library as **Sync status**: **Ready** (`eligible` — all required criteria present), **Waiting for tag** (`waiting_for_tags` — criteria missing, blocked while enforced), or **No file** (`missing_target` — no target file found). A series row is an aggregate of its **monitored** episodes and may also read **Partial** when at least one is eligible and not all are, and **Nothing monitored** (`nothing_monitored`) when the series has no monitored episode at all.
_Avoid_: tag status, eligibility

### Arr connections & library
**Monitored**:

The media manager's own flag, read at two separate levels that are never
conflated: **episode monitored** is the episode's flag in Sonarr, **series
monitored** is the series' own flag. Dubarr lists a series whenever Sonarr has
it, whatever the series flag says, and filters only episodes, by their own flag.
`arr_library_cache.monitored` holds a row's own level; `series_monitored` carries
the series' flag alongside it on episode rows (NULL for movies). The library
settings **Hide unmonitored episodes** and **Hide unmonitored movies** (both on
by default, one per product under Sonarr and Radarr) decide what the lists show;
a hidden movie still answers by id.
_Avoid_: unwanted (the arr's decision, not Dubarr's), using the series flag for an episode


**Draft Test**:
A connection check run against the values currently typed into the form rather than the saved connection, so an operator can validate a base URL and API key before committing them. Nothing is persisted by a Draft Test.
_Avoid_: test connection, ping

**Request Gate**:
The shared per-instance arr HTTP pacer (ADR-0035) every Dubarr arr client goes through: normal requests at 60/min (1 per second, burst at most 5), lookups at 10/min (burst 1, concurrency 1, successful results cached for 10 minutes), operator-initiated calls prioritised inside the same bucket without bypass, and pauses only on real 429/5xx (Retry-After up to 5 minutes, else 1s→2s→4s… capped at 30s). Not a user setting.
_Avoid_: rate limit setting, cooldown

**Root Folder**:
A media manager's configured top-level library path (Radarr/Sonarr `/rootfolder`). Dubarr reads it read-only; the Radarr and Sonarr pages show one tab per root, and the vault projection mirrors a title under the root recorded on that title, so an archive never waits on an arr being up (ADR-0025). A root Dubarr cannot see is flagged, never hidden.
_Avoid_: media root (the retired setting), library path

**Library Health**:
The per-instance sync state shown to the operator: never synced, failed (the last attempt did not succeed), or up to date. It answers whether the cached arr library can be trusted, separately from whether any sources are waiting.
_Avoid_: arr status, library status (the per-title column owns "Sync status")

**Last Seen At**:
The time an arr library item was last present in a completed sync pass; an item missing from the cache has not been observed, which is distinct from having been deleted in arr.
_Avoid_: last updated, synced at

**Manual Refresh**:
An operator-triggered sync pass that shares the single pass slot with the scheduled poller: whichever starts second is refused rather than queued, and a skipped scheduled tick re-arms shortly instead of waiting a full interval.
_Avoid_: force sync, resync

### Queue triage

**Match State**:
A queue card's readiness: unmatched (no arr title identified), matched_no_source (a target exists but the card is not actionable), or ready (approvable now). `ready` requires everything approval requires, so the state never advertises an action the server would refuse. A resolved manual override derives ready through the same match path; an unresolved pin stays not ready.
_Avoid_: match status, confidence

**Match Blocker**:
The machine-readable reason a card is not ready: no match, no target file, missing or excluded gate tags, an unreadable target folder, or no eligible source. It exists so the interface never has to infer meaning from the human-readable reason sentence.
_Avoid_: reason, error code

**Identify**:
An operator-initiated lookup that returns ranked candidates for a queue card. The order is: the mirror item carrying the identifier the arr's parse returned (`tmdbId`, then `imdbId`; `tvdbId` plus season/episode), then rows matched through the normalised title or a mirrored translation/alternate title (labelled `translation (<lang>)` or `translation`), then what the parser's title matches, then an arr title lookup when no identifier, title or mirror candidate exists (labelled `lookup`), then what dubarr's own mirror matches by name (`mirror`). Identify only suggests; a separate explicit pick persists the match, and the server never chooses on the operator's behalf. A name the parser cannot read still yields mirror candidates — a release-name convention the parser rejects must not leave the operator with an empty screen.
_Avoid_: guess

**Parse ID Match**:
An identify candidate found by the identifier the arr returned, recorded as `matched_by: parse_id` and scored 1. It is offered first, cannot be displaced by a title score, and can be picked even when the parsed title and the mirrored title are spelled differently — `Minions and Monsters` pairs with `Minions & Monsters` through `tmdbId 1315772`.
_Avoid_: tmdb match, id match

**Automatic Match**:
A match written without the operator. When the arr returned an identifier it pairs by it — movie `tmdbId` then `imdbId`, episode `tvdbId` plus season/episode — and only falls back to movie title and year or episode title and season/episode when no identifier is present. The title rung compares the parsed title (lowercased, whitespace-collapsed, diacritic-folded) against the primary title, the original title and every mirrored Sonarr translation / Radarr alternate title at the parsed coordinate; one matching mirrored row is exact evidence (`title_year` for the primary title, `translation` for an original, translated or alternate title). When the arr returned a title but no identifier, one arr title lookup may supply the identity: it is accepted when exactly one mirrored result matches the parsed coordinate (a shared title token is no longer required), and it is recorded as `lookup` evidence. It requires exactly one candidate, never overwrites a manual match, never picks a tie, and an operator pick may replace it. Approval stays explicit in `manual` mode; in `automatic` mode an exact match that passes the auto-accept gate is approved without the operator (ADR-0026).
_Avoid_: auto-identify, fuzzy match

**Auto-match Retry Gap**:
The growing wait before a failed automatic match is retried: 1 minute, 10 minutes, 1 hour, then 24 hours capped, persisted per row as `auto_match_attempts` and `auto_match_last_attempt_at` (migration 0027). Manual Identify or an edited row resets the row to due immediately and wakes the worker. Backed-off rows are not counted as queued.
_Avoid_: cooldown, timeout

**Mirror Match**:
An identify candidate found in dubarr's own mirrored library instead of derived from the arr parser, recorded as `matched_by: mirror` and scored no higher than 0.5 so a parsed hit always outranks it. It exists for the names a parser refuses: a narrow-release dub with no year, an unknown group tag, a title in another language. A transport failure still offers mirror matches; only a failed parse *and* an empty mirror is an error.
_Avoid_: fallback, fuzzy match

**Parse Confidence**:
How a queue row's library match was established: `manual` (an operator chose the item by hand or by a pinned override; never `exact`, and approving it requires an explicit confirmation) or `exact` (the Automatic Match found exactly one exact candidate). `unmatched` is written when the ladder and the lookup find nothing or a pinned override resolves no single target; `ambiguous` stays reserved.
_Avoid_: score, match percent

**Match Evidence**:
The persisted `matched_by` on an exact automatic match: `tmdb`, `imdb`, `tvdb`, `title_year`, `translation` or `lookup`. It records which proof produced the match, because two identical-looking queue rows may have been matched on different evidence. `title_year` is a primary-title equality; `translation` records a normalised equality against the original title or a mirrored Sonarr translation / Radarr alternate title; `lookup` means one arr title lookup returned exactly one mirrored result at the parsed coordinate (no shared title token is required). A manual pick records none, and a legacy row without it renders `—`.
_Avoid_: confidence, score

**Auto-accept**:
The gated automatic approval of a source when `watch.options.process_mode` is `automatic` and the match is exact, the target file exists and lacks the language, the vault lacks it, and the source has exactly one wanted track. It never replaces vault audio; every other row waits for the operator (ADR-0026).
_Avoid_: auto-import, auto-approve (when meaning the whole pipeline)

**Pinned Override**:
The manual series anchor and season/episode coordinates pinned on a Library Import row (`override_series_id`, `override_season_number`, `override_episode_numbers_json`): they win over the filename parse and survive a library rescan until Clear overrides. `matched_library_cache_id` stays the one concrete target when the pin resolves to exactly one mirrored row; an unresolved pin has no matched id and is never auto-matched. A manual film pick stores no override columns: it lives as the manual `matched_library_cache_id` (with `parse_confidence = manual`), and Clear overrides removes it like any other override.
_Avoid_: manual lock, hard match

**Clear Overrides**:
The operator action (bulk or row menu) that removes a row's pinned overrides and manual match, returning it to its filename-parse-derived state with the parsed identity and language assignments kept; it does not re-run matching. The unlock path before choosing a different title for a manually matched row.
_Avoid_: unlock, unmatch

**Filename ID Token**:
An arr-style identifier written into a dropped filename: `{tmdb-808}` / `[tmdb-808]`, `{imdb-tt0126029}` / `[imdb-tt0126029]`, `{tvdb-12345}` / `[tvdb-12345]`. It is a local fallback when arr's parse returns no identifier, and a token absent from the Mirror Library is `not_in_library`, never a title match.
_Avoid_: release tag, id guess

**Multi-episode Source**:
A source file naming more than one episode (`S01E01E02`, a season pack). It never auto-matches a single coordinate and never auto-accepts; the card shows every parsed number and the row stays parked. A single-episode series source is not a different case: it queues, matches, approves, extracts and muxes exactly as a movie source does.
_Avoid_: double episode, batch

### Output and processing

**Output Mode**:
The mux publication policy: `replace` (atomically replace the Target in place after validated temp, with no sidecar) or `separate` (write the validated result to a configured output directory, leaving the Target untouched).
_Avoid_: mux mode, save mode

**Mux Output Path**:
The final path of a published mux result, recorded on the sync job so the UI can show where the file landed.
_Avoid_: output file (when meaning the recorded path)

**Reference Language Token**:
A reserved entry in Extra reference languages: `org` expands to the arr-reported Original Language, `all` expands to every usable shared language between the Vault Set and the Target.
_Avoid_: magic language code

**Prefer Original Language**:
The policy making the arr-reported Original Language the first-choice Reference Language unless it equals a Target Language.
_Avoid_: original-first flag

**Transcode Rule**:
An ordered condition/action pair applied to the temp-folder copy of a vault track before muxing. The first matching rule selects the output codec, channels, bitrate and sample rate; with no rules the track is copied untouched. Rules never modify the Audio Vault.
_Avoid_: profile, preset (when meaning a single rule)

**Application**:
The report's own record of what was done to the dub copy before the mux: `copy` with a note, or `re-encoded` with either the tempo factor or the segment count and the segments themselves. It exists so a job can say in words why its stored offset is 0 instead of leaving the operator to infer it, and it is absent on a plain copy.
_Avoid_: processing log, journal

**Log Sink**:
A destination for redacted log entries: stderr, a bounded in-memory ring buffer for the GUI, or an optional rotating file under DATA_DIR.
_Avoid_: log target

### Library ownership

**Media Manager**:
A Radarr or Sonarr instance whose library Dubarr mirrors. Dubarr has no TMDB/TVDB client of its own: it stores the identifiers the media manager reports and never resolves metadata itself (ADR-0014).
_Avoid_: arr (ambiguous — say which), metadata source

**Mirror Library**:
Dubarr's read-only view of a Media Manager's movies, series and episodes — titles, years, identifiers and target paths. It is a clone, never a second source of truth: Dubarr never writes it, and a title leaving arr leaves the mirror but not the Audio Vault.
_Avoid_: cache (when meaning the mirrored library), local library

**Track Identity**:
What makes a Vault track the same track across time: the arr-reported TMDB/TVDB id plus language and edition. It survives an arr reinstall and is preserved when audio is replaced, so existing jobs and Targets stay valid (ADR-0015).
_Avoid_: track id, row id

**Orphaned Track**:
A Vault track whose title has disappeared from the Mirror Library. It is marked, never deleted: a media manager's library cleanup is not a decision about Dubarr's archive.
_Avoid_: missing, stale, deleted

**Vault Trash**:
The holding area a removed track, or audio replaced by a better source, is moved to. A whole-set replacement also moves every member the new source does not supply. Emptying it is a separate, explicit purge, and nothing reaches it except an operator action. A replacement moves the previous file to `VAULT_DIR/.trash/`, and the audit row keeps the path.
_Avoid_: recycle bin, deleted

**Vault Replacement**:
Replacing a Vault Set's audio with a better source while keeping each supplied member's identity: the new source supplies the set, supplied members move to a new set, unsupplied members move to the Vault Trash with an audit row, both digests recorded (ADR-0015, ADR-0028). Operator-initiated, previewed and confirmed; a partial source waits for the operator's choice, and a mixed set is never produced.
_Avoid_: upgrade (ambiguous — say what is upgraded), overwrite

**Vault Reorganisation**:
Applying the fixed vault filename contract to files already archived — a previewed plan of source-to-destination moves, applied only on approval. Nothing renames automatically on upgrade; the plan is preflighted (no swaps, nothing outside the vault, nothing cross-device, nothing occupied) and applied in three phases with renames undone in reverse on the first error, or reconciled with a needs_attention run if a rollback fails (ADR-0022, ADR-0036). No file is deleted or rewritten.
_Avoid_: rename job, cleanup

**Pipeline Tag**:
A tag in the target's filename that marks a stage of the operator's own pipeline
rather than a property of the match — in the reference setup, "this file has been
through the upstream video pipeline". Muxing before that stage is wasted rather
than destructive: the pipeline replaces the file, so the mux goes with it and
dubarr would mux again once the tag appears. Eligibility can also come from arr
tags on the title, not only from the filename (ADR-0005, ADR-0017).
_Avoid_: quality tag, match tag


### Access & security

**Trusted proxy**:
A source network listed in `security.options.trusted_proxies` whose connections may set the login throttle's client address from `X-Forwarded-For`. The key is the rightmost hop that is not itself a trusted proxy; any other peer ignores the header. Empty by default, which means the TCP peer is the client and no forwarded header is read (ADR-0033).
_Avoid_: allowed proxy, frontend address
