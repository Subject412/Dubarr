# Vault lifecycle: operator-initiated removal and replacement

ADR-0002 makes the Audio Vault write-once: processing copies tracks out and never modifies them, so a sync or mux bug cannot corrupt the archive. That protects the vault from **the pipeline**. It was never meant to protect it from **the operator**, who needs two things it currently forbids:

- removing a bad import without reaching for the filesystem, while keeping the database consistent;
- replacing audio with a better source — a Polish dub archived as AC3, later found as lossless.

This ADR defines those two actions and the identity that makes them safe.

## Track identity

A vault track is identified by `(tmdb_or_tvdb_id, language, edition)` — the identifier arr reports, not arr's own record id and not dubarr's row id. An arr reinstall or a re-clone therefore does not orphan the vault, and a replacement updates the same logical track rather than creating a second one.

## Removal

Removing a track deletes its row and **moves the file to the Vault Trash**. It does not unlink the file. Purging the trash is a separate, explicit action.

Rationale: the operator asked for one-click cleanup, and a misclick must be recoverable. "Never delete without approval" is satisfied by two deliberate decisions rather than one accidental one.

## Replacement

Replacing audio is a **Vault Set** operation (ADR-0028). A supplied member's row and identity survive as its row moves to the new set and group; every member the new source does not supply is retired to the Vault Trash with an audit row. The operator chooses whether to replace the whole set or keep the current one; nothing is replaced automatically; a partial source waits for the operator's choice and a mixed set is never produced.

Within a replacement:

1. the new file is archived into the vault;
2. the previous file is hard-linked into `VAULT_DIR/.trash/` before the new file is renamed over the destination, so the destination is never absent; the replacement fails before touching anything on a filesystem without hard links;
3. the `audio_tracks` row keeps its identity (same id, media, season/episode, language, variant, group) and is updated in place with the new digest, codec, channels, bitrate, sample rate, duration and provenance;
4. `vault_replacements` records one row per replacement with the old and new digests, both paths, the track, queue and media ids, and a status of `prepared` → `completed` / `rolled_back` / `needs_attention`; boot reconciliation resolves a `prepared` row from the files on disk;
5. targets muxed from the previous audio are listed in the preview and applied response for re-muxing (ADR-0017).

Replacement requires the same `variant`: the vault filename carries no variant suffix, so a different variant would collide with the track it is meant to sit beside.

Rationale: a second row for the same language forces a choice on every later mux and lets the two drift apart. Replacing under the track's identity keeps jobs and targets valid.

## Orphaning

When the mirrored title disappears from arr, the vault track is marked **orphaned**. It is never deleted automatically: arr's library cleanup is not a decision about dubarr's archive.

## Invariants that do not move

- The pipeline still never mutates a vault file; only these operator actions do.
- Every removal and replacement is previewed before it runs and recorded after.
- The target video is still never transcoded, and publication is still atomic.
- Nothing is purged without an explicit second decision.

Status: accepted
