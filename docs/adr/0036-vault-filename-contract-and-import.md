# The vault filename is a fixed contract; Vault Import rebuilds the catalogue

## Context

Vault files were named by operator-editable templates (ADR-0022). Those names
mixed parsing concerns (`{Codec}`, `{Channels}`, episode title) into the path and
did not carry the identifiers or the role of the track. The vault's identity
lived in the database (`vault_media`, `vault_sets`, `audio_tracks`); when the
database is lost, a `.mka` on disk could not be matched back to its title,
season/episode, language, variant or role.

The Audio Vault needs to be recoverable from its own files. The filename is the
identity carrier, the parser trusts canonical names only, and a Sonarr-style
Vault Import rebuilds the catalogue from a scan.

## Decision

- **One fixed filename contract, no setting.** Remove `vault.naming` completely
  (schema, known keys, defaults, validation, UI, loader, tests; no legacy shim).
  - Movie: `<Title> (<Year>) [tmdb-<TMDBID>] [imdb-<IMDBID>] [<Variant>] [<Role>].<lang>.mka`
  - Episode: `<Title> - S<Season:00>E<Episode:00> [tvdb-<TVDBID>] [imdb-<IMDBID>] [<Variant>] [<Role>].<lang>.mka`
  - Each identifier has its own bracket and provider prefix; `[imdb-…]` sits
    directly after the primary id and is omitted when unknown; `(Year)` is
    omitted when unknown; `[<Variant>]` (including `[Standard]`) and `[<Role>]`
    (`[Archival]` or `[Reference]`) are always emitted. Episode `<Title>` is
    the series title; no episode title, codec or channels appear in the name.
    Language is the two-lowercase-letter suffix before `.mka`. The folder stays
    the arr projection (ADR-0025).
  - Required render inputs: non-empty title; movie TMDB id > 0; episode TVDB id
    > 0, season >= 0, episode > 0; valid variant and role; language. Missing
    primary id is a hard error. Optional: year, valid IMDb id (`tt` + 7–8 digits).
- **Canonical parser only.** The parser is right-anchored on the fixed trailing
  bracket groups and returns title/year/season/episode, identifiers, variant,
  role and language. It succeeds only when re-rendering the parsed fields
  reproduces the basename byte-for-byte; old template names and any other
  non-canonical spelling are rejected.
- **IMDb is persisted.** `vault_media` gains nullable `imdb_id`, populated from
  the mirror on a match or from the filename for an orphan, so the `[imdb-…]`
  bracket survives a re-render. Migration 0029 adds the column, backfills from
  `arr_library_cache`, and deletes the stored `vault.naming` row.
- **Existing files move only through Organise.** Nothing renames automatically
  on upgrade. Old-template files are reported `needs_organise` and are not
  importable until an operator previews and applies an Organise plan.
- **Vault Import** (`/vault/import`, heading **Import media**) scans the one
  configured vault root read-only (skipping `.trash`, hidden entries and
  symlinks/escapes), parses every `.mka`, and matches by primary id against the
  arr mirror (movie TMDB; episode TVDB + season/episode). A title absent from
  the mirror is still importable as an orphan from filename fields. The preview
  rows are selectable; a mirror-only manual match can override the identity
  (filename coordinates, variant, role and language stay; the filename is
  never renamed and is marked stale for Organise). Apply re-checks the
  previewed size/mtime, hashes and probes each file read-only, and rebuilds
  `vault_media`, one fresh active single-member `vault_set` (fresh `group_uuid`)
  and one `audio_tracks` row per selected file in its own transaction, with
  per-row results. Duplicates and already-present members/paths are rejected.
  Preconditions: an enabled Radarr/Sonarr connection and a populated mirror;
  a later failed sync does not block while cache rows exist. The `.mka`
  container is never written, and imported rows do not recreate sync/mux jobs.
- **Supersession.** This decision supersedes only ADR-0022's operator-editable
  template clauses. ADR-0022's plan gate, preflight, three-phase apply,
  rollback and `needs_attention` rules remain in force. Related decisions:
  ADR-0014 (delegated metadata), ADR-0015 and ADR-0028 (vault lifecycle/sets),
  ADR-0029 (real Matroska), ADR-0031 (reference compression).

## Consequences

- After a database loss, Vault Import reconstructs the vault catalogue from
  canonical filenames; stream fields come from `ffprobe`, the digest from the
  bytes, and provenance fields that the filename cannot carry stay NULL.
- Imported sets are single-member (one per imported file); original source
  grouping and sibling reference relations are not reconstructed from names.
- Old template-named files are invisible to Vault Import and remain so until an
  operator applies an Organise plan; renaming is never automatic.
- A filename the parser rejects cannot be imported or manually matched; the
  fixed contract is the only accepted spelling.

Status: accepted
