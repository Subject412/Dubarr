# Source matching and gated auto-accept

## Context

ADR-0021 made approval the record of operator intent. A dropped source whose
identity is certain and whose audio is wanted should be taken without a click,
while everything uncertain waits.

The risk is asymmetric. Extracting a dub the target already carries wastes work
and fills the vault with a track nobody uses; silently replacing audio the
operator already has destroys a decision. Auto-accept therefore fills gaps only.

## Decision

### Exact matching

The exact ladder compares the parsed title — lowercased, whitespace-collapsed and
diacritic-folded — against the primary title, the original title and every
mirrored Sonarr `translations[]` / Radarr `alternateTitles[]` entry at the parsed
coordinate. `title_year` is the primary-title evidence and requires a parsed
year; `translation` is the evidence when the match came from an original,
translated or alternate title. A match on an identifier (`tmdb`, `imdb`, `tvdb`,
returned by arr or read from a `{tmdb-…}` / `[tmdb-…]` style token) does not
require a year: an identifier is the identity (ADR-0014). A token that names no
mirrored title is `not_in_library`, never a title match. Two or more matching
rows are a tie left to the operator; the arr parser's year disambiguates only
when it matches exactly one candidate — never a year scraped from the filename.

After the exact ladder misses, the match path may make one `series/lookup` or
`movie/lookup` call. Every positive id returned is read against the mirror at the
parsed coordinate: exactly one mirrored row is `matched_by = lookup` and
`parse_confidence = exact`; two or more mirrored rows are a tie recorded
`ambiguous` and offered as candidates, never a match; zero mirrored rows is
`not_in_library` with the nearest-title sentence. Zero results or a lookup
failure leave the row unmatched — never a tie, never a title guess. A trailing
bare year in an episode series title (`Gumisie 1986`) is stripped from the parsed
title before the lookup and is not stored as the episode year. Identify runs the
same lookup when its own parse, title and mirror candidates are empty, so it
never returns zero candidates when arr's lookup named a mirrored title. Identify
returns the candidates in order: identifier, then normalised title or mirrored
translation/alternate title, then parser title match, then the one lookup, then
mirror matches; a name the parser cannot read still yields mirror candidates. No
alias table, fuzzy ranking or title guess is added.

### Auto-accept gate

A source row is approved automatically **only** when the match transition has
just written an exact automatic match and every one of these holds:

- `watch.options.process_mode` is `automatic`;
- the row is `pending_approval` and matched, with `parse_confidence = exact`;
- the identity outcome is `exact` and the match records its evidence
  (`tmdb`, `imdb`, `tvdb`, `title_year`, `translation` or `lookup` — a match with
  no evidence is a legacy row, not a licence to approve);
- the media type is a movie and the parse is not multi-episode;
- the matched target path is a regular file;
- the target's audio languages are known, and do not include the source language;
- the vault holds no track for that title and language;
- the source has exactly one wanted track, and its decision is
  `wanted_target_and_vault`.

Unknown target audio is a refusal, not "the target lacks everything": the gate
cannot prove the gap it is filling.

A single-episode series source is matched, approved, extracted and muxed by the
operator exactly as a movie source is, against the episode coordinate it names.
The gate is scoped to movies — it refuses anything whose media type is not
`movie` — so an exact episode match waits for a click. Extending auto-accept to a
season coordinate needs its own decision. A multi-episode source remains parked:
it cannot be muxed into one target, so it is refused before any I/O whether or
not an operator matched it.

The auto-accept gate makes no lookup call of its own; it re-reads the persisted
exact row and its clauses. The match is written before approval, so the gate
never trusts its own earlier decision. The gate runs once on the match
transition and is never retried for a pre-existing refused row; a manual match,
pick, reject or approve always wins a race. A row recorded in automatic mode can
lose the ingest-time match to a concurrent arr refresh and be matched later by
the retry pass; the retry pass offers the same gate, with the clauses unchanged,
but only for a row created at or after the moment the current `automatic`
setting was written (`watch.options.updated_at`). A row queued before the switch
stays matched-only: the backlog is still the operator's. A missing or unreadable
setting timestamp is treated as backlog (fail-safe). A same-second row is treated
as post-switch so a one-off race cannot strand it permanently; the one-second
ambiguity is the accepted cost. A skip is logged with both timestamps.

### Manual matching and overrides

The operator can assign the library target of many Library Import rows at once —
Set series/film, Set season, Set episodes — through `POST
/api/library-import/reprocess`, with Clear overrides as the unlock path. A manual
assignment is never `exact`: `parse_confidence = manual` (or `unmatched` while a
pin has no single target yet), the automatic `matched_by` evidence is cleared,
and the pins (`import_queue.override_*` columns) win over the filename parse and
survive a library rescan until Clear overrides. A resolved manual override
derives `ready` through the existing match path (no new state, no
transition-table change) and is never approved by the auto-accept gate, which
remains movie-only and exact-only.

Approving a manually assigned or overridden row requires an explicit operator
confirmation: the UI lists the rows, assignments and target files, and the
server enforces `confirm: true` for single and bulk approve (409 / per-row
`confirm_required` skip without it). Automatic exact rows keep one-click
approval.

### Defaults

- A fresh install seeds `automatic`.
- An existing install seeds (or keeps) `manual`. "Existing" means any durable
  user data — a user, token, session, arr instance, mirror row, queue row, vault
  row or mux job, a known settings row, or the pre-0.9 `arr.options` — not
  merely a settings table. An install old enough to predate a settings key must
  not start extracting on upgrade.
- A stored row with no `process_mode` reads `manual`; it was written before the
  field existed, which is an upgrade.
- A settings read failure is treated as `manual`.

### Evidence

The evidence is persisted on the row with the identity, not re-derived:
`matched_by` is `tmdb`, `imdb`, `tvdb`, `title_year`, `translation` or `lookup`
on an exact automatic match, empty on a manual pick. The source card shows it,
so two rows that look identical can be told apart. A legacy exact row without
evidence renders `—`.

## What this deliberately does not do

- It never replaces vault audio, and it never upgrades. Replacing a track with
  better audio is the operator-initiated Vault Set replacement action: previewed,
  confirmed, audited and always manual (ADR-0015, ADR-0028). A partial source
  waits for the operator's decision.
- It never adds a lookup call from the auto-accept gate itself; the one match-path
  lookup is described above.
- It never approves a second target-needed track from one source; one approval
  carries one mux slot, so a source with more than one wanted track queues.
- It does not auto-accept series or multi-episode sources, nor infer an alias for
  a localised title that shares no token with the mirror title.

## Consequences

- The common case — one release, one exact title, one missing dub — costs one
  arr parse and no operator input.
- Every case the gate refuses is still queueable and approvable by hand; the
  automation has no private path.
- A vault that already holds the language is not a dead end: the card offers the
  replacement action instead of a silent overwrite.
- An existing install stays gated until the operator flips the switch, which is
  the only safe default for a program that writes into a media library.
- A localised title whose mirror title shares no token is a manual pick by
  design; an operator pick is preferred over an automatic match with no textual
  evidence.

Status: accepted
