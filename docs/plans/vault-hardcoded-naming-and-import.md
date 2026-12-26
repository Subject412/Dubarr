# Vault hardcoded filename contract + Vault Import (rebuild)

| | |
|---|---|
| Goal | One canonical, non-configurable Audio Vault filename; a Sonarr-style Vault Import page that scans the configured vault root and rebuilds the vault catalogue when the DB is empty (and stays available afterwards). |
| Delivery | One PR from integration branch **`feat/vault-naming-import`**. Plan + migration + backend + UI + tests + docs all land together. |
| Orchestrator pre-step | **Wave 0**: new migration **`backend/internal/store/migrations/0029_vault_media_imdb_and_retire_naming.sql`** (exact SQL below). Orchestrator-only. |
| Orchestrator final step | **Docs phase** (new ADR superseding ADR-0022's operator-editable-template clauses only; GLOSSARY; AGENTS/VISION touch-ups). Orchestrator-only. |
| Protected (never edited by coder units) | `AGENTS.md`, `VISION.md`, `GLOSSARY.md`, `docs/adr/**`, `LICENSE`, applied migrations `0001`–`0028`, **new migration 0029**, `backend/schema.sql` (stays byte-identical to `0001_initial.sql`). |
| Working rule | Every coder unit branches from the integration branch at its wave start, owns only the files listed for it, runs its own targeted gate, and never edits protected files or rebuilds `backend/web` except **B4**. |

Everything in the request is locked; the planner does not reopen it. Implementation-level decisions where the locked contract
is silent are listed under "Planner resolutions" at the end.

---

## Goal and non-goals

### Goal

1. **Part A — hardcoded vault naming.** Remove `vault.naming` completely (schema, known keys, defaults,
   validation, normalisation/serveable legacy stripping, settings UI, frontend types/search/help, archive loader,
   tests; no compatibility shim). Every newly archived file uses the fixed contract:
   - Movie: `<Title> (<Year>) [tmdb-<TMDBID>] [imdb-<IMDBID>] [<Variant>] [<Role>].<lang>.mka`
   - Episode: `<Title> - S<Season:00>E<Episode:00> [tvdb-<TVDBID>] [imdb-<IMDBID>] [<Variant>] [<Role>].<lang>.mka`
   - IDs in their own `[]`, provider-prefixed; `[imdb-…]` directly after primary ID and omitted when
     unavailable; `(Year)` omitted when unknown; always `[Variant]` (including `[Standard]`) and always
     `[Role]` (`[Archival]` or `[Reference]`). Episode `<Title>` is the series title; no episode title, codec
     or channels. Language is the two-lowercase-letter suffix. Folder stays the arr projection
     (`vaultpath` from `arr_library_cache` root folders).
   - Strict canonical parser: byte-exact round trip (parse succeeds only if re-rendering reproduces the
     basename byte-for-byte), fixed group order/case, exactly one primary ID for the media type, `S<2+ digits>E<2+ digits>`
     (`S100E100` valid), year exactly 4 digits when present, IMDb `tt` + 7–8 digits, variant in
     Dubbing/Lektor/Original/Standard/Commentary, role in Archival/Reference, language two lowercase letters.
   - Required render inputs: non-empty title; movie TMDB id > 0; episode TVDB id > 0, season >= 0, episode > 0;
     valid variant/role; language. Missing primary ID is a **hard error** at render/archive time.
   - `.mka` files already on disk are never renamed automatically; only Organise preview/apply moves them.
2. **Part B — Vault Import.** A dedicated `/vault/import` page, heading **Import media**, domain term **Vault
   Import**, available always (empty DB is the motivating case, not a gate). Scans the one configured vault root
   read-only, matches canonical `.mka` files against the arr mirror, presents a selectable preview with manual
   match fixes, and on Apply rebuilds `vault_media` / `vault_sets` / `audio_tracks` per selected file, per row
   transaction, with per-row results. Existing **Library Import** (source queue) page/API is untouched.
3. New nullable `vault_media.imdb_id` (migration 0029 + backfill from `arr_library_cache`), so a matched media
   or orphan keeps its `[imdb-…]` bracket and Organise does not strip it.

### Non-goals / explicit out of scope

- No customization of filenames anywhere (no setting, no hidden fallback/template, no retired-key shim).
- No automatic rename/move on upgrade; existing vault files move only through manual Organise preview/apply.
- No bulk re-apply of imported vault tracks to targets; no recreating sync/mux jobs (catalog only).
- No writing into any `.mka` container (read-only probe + hash).
- No legacy/custom filename preservation/fallback (dev vault/DB may be reset).
- No episode-coordinate remapping in manual match (season/episode stay from filename).
- No new import-history/audit table in v1; result is returned and logged.
- No new package/dependency, no Windows work, no Python, no secrets/env config, no arbitrary-path directory picker
  for Vault Import.
- Existing `backend/internal/libraryimport/**`, `frontend/src/pages/LibraryImport.tsx`, `frontend/src/components/queue/**`
  untouched (except `naming.FilenameIDs` stays available for release name parsing).
- No edits to protected files or generated bundle except the stated orchestrator steps and B4.

---

## Ownership and shared-file map

### Orchestrator-only (not coder-owned)

| File / artifact | Owner | Notes |
|---|---|---|
| `backend/internal/store/migrations/0029_vault_media_imdb_and_retire_naming.sql` | Orchestrator, wave 0 | Exact SQL below; never assign to a coder unit. |
| Applied migrations `0001`–`0028`, `backend/schema.sql` | Frozen | `schema.sql` must stay byte-identical to `0001_initial.sql`. |
| `AGENTS.md`, `VISION.md`, `GLOSSARY.md`, `docs/adr/**`, `LICENSE` | Orchestrator, docs phase | New ADR + glossary + touch-ups; no coder edits. |
| `docs/plans/vault-hardcoded-naming-and-import.md` | This plan | Part of the PR; coder units do not edit. |
| `backend/web/**` | B4 only (serialized last) | Generated SPA bundle; no other unit runs `npm run build`. |

### Files that could be touched by more than one unit — serialized ownership

| Shared file / artifact | Serialization | Owner at a time |
|---|---|---|
| `backend/internal/vaultapi/vault.go` | **U6 → B2** (different waves) | U6 owns listing/config changes; B2 edits only route registration + doc comment after U6 is merged. Never parallel. |
| `frontend/src/lib/api.ts` | **U3 → B3** (different waves) | U3 removes `VaultNaming` type + `'vault.naming'` settings map entry; B3 adds Vault Import types/methods after U3 is merged. Never parallel. |
| `frontend/src/pages/Vault.tsx` | **B3 only** | B3 does both the Part A Organise copy cleanup and the Part B Import media empty-state/toolbar action. U3 does not touch it. |
| `backend/internal/store/` package | U5 (existing files) → B1 (new files only) | Disjoint file lists; B1 depends on U5 and uses its fields; U5 and B1 never run in the same wave. |
| `backend/internal/vaultapi/` package | U6 (existing files) → B2 (new `import*.go` + `vault.go` route edit) | Sequential waves; B2 depends on U6. |
| `backend/cmd/dubarr/main.go` | **U7 only** | Sole unit editing composition root; B2 needs no main.go change (vaultapi already wired with Store/Prober/RequireAdmin). |
| `frontend/src/lib/hooks.ts` | **B3 only** | No settings-removal edit needed there. |
| `backend/internal/settings/settings.go` | **U2 only** | No other unit touches settings package. |
| `frontend/src/test/vault*.test.tsx` | **B3** | U3 edits only settings/vault-naming tests; B3 updates vault page tests for the new status query/action. |

No other files overlap across units. All parallel units in a wave own disjoint files.

---

## Wave 0 — orchestrator migration (pre-step, before any coder unit)

**File (exact):** `backend/internal/store/migrations/0029_vault_media_imdb_and_retire_naming.sql`

**Exact SQL:**

```sql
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
```

**Wave 0 gate (orchestrator):** file exists with the exact name above; SQL applies cleanly via
`cd backend && go test ./internal/store -run 'TestSchemaSQLMirrorsMigration' -count=1`;
`git diff --name-only` shows only the new migration (plus plan) and no changes to 0001–0028 or `schema.sql`.
U5 adds the dedicated migration test (`TestMigration0029…`) described in its unit.

---

## Waves and dependency graph

| Wave | Units (parallel unless noted) | Depends on | Base |
|---|---|---|---|
| 0 | O0 migration 0029 (orchestrator) | — | integration branch |
| 1 | **U1** naming core, **U2** settings backend removal, **U3** frontend settings removal, **U5** store vault rows + migration test | O0 (U1/U2/U3 have no code dependency on each other) | integration branch after O0 |
| 2 | **U4** vaultpath, **U7** archive hook (cmd), **B1** store import layer | U4←U1; U7←U1,U2,U5; B1←U5 | integration branch after wave 1 merged |
| 3 | **U6** vaultapi listing/organise fixed naming | U1,U4,U5 (and wave 1/2 merged) | integration branch after wave 2 merged |
| 4 | **B2** vaultapi import API | B1,U1,U5,U6 (and O0) | integration branch after wave 3 merged |
| 5 | **B3** Vault Import + Vault page frontend | B2,U3 (U6 merged) | integration branch after wave 4 merged |
| 6 | **B4** regenerate/commit `backend/web` | B3,U3 (all frontend source landed) | integration branch after wave 5 merged |
| 7 | **O-docs** ADR/GLOSSARY/AGENTS/VISION (orchestrator) | B4 + all code merged | integration branch |

**Wave merge rule:** parallel units in a wave merge to the integration branch together; run the full backend gate
after waves 3 and 6 (the naming API change makes the integration branch intentionally non-compiling between U1 and
the wave-3 completion — see Risks). Unit gates below are targeted package gates that must pass on the unit branch.

---

## Units — Part A (hardcoded vault naming)

### U1 — Canonical naming contract core

- **Branch / worktree:** `feat/vault-naming-import/u1-naming-contract` · `/tmp/opencode/wt/u1-naming-contract`
- **Base:** integration branch after wave 0 (no dependency).
- **Depends on:** none (O0 only for base).
- **Owned files (exact):** `backend/internal/naming/naming.go`, `backend/internal/naming/naming_test.go`.
  (`FilenameIDs` release-token parsing, `TrashPath`, `VaultPath`, `CleanTitle`, `CleanFileName`, caps stay in
  this package; `libraryimport/automatch.go` continues to use `FilenameIDs` unchanged.)

**Implementation contract**

- Replace the operator-template API (`Template`, `Parse(raw)` template grammar, `Validate`, `Sample`,
  `TokenList`, rejected-token text) with the locked fixed contract. Proposal:
  - `type Track struct { Title string; Year int; Season int; Episode int; TMDBID int; TVDBID int; IMDBID string; Variant string; LangISO2 string; Role string }`
    (Role is the persisted `archival`/`reference` value; do not duplicate store constants as exported strings
    here — accept the two strings and map tokens bijectively).
  - `func Render(mediaType string, tr Track) (string, error)` → stem without `.lang.mka`, mediaType `movie`/`series`.
  - `type Parsed struct { MediaType string; Title string; Year int; Season int; Episode int; TMDBID int; TVDBID int; IMDBID string; Variant string; Role string; LangISO2 string }`
    and `func Parse(fileName string) (Parsed, error)` (basename incl. `.<lang>.mka`).
  - Keep `func VaultPath(mediaFolder string, tr Track, stem string) string` (appends `.` + `LangISO2` + `.mka`).
- Render rules (exact):
  - Movie: `CleanTitle(Title)` + optional ` (<Year>)` when `Year>0` + ` [tmdb-<TMDBID>]` + optional
    ` [imdb-<IMDBID>]` when valid (lowercase `tt` + 7–8 digits) + ` [<VariantToken>]` + ` [<RoleToken>]`.
  - Episode: `CleanTitle(Title)` + ` - S%02dE%02d` (minimum two digits, wider numbers keep full digits) +
    ` [tvdb-<TVDBID>]` + optional ` [imdb-…]` + ` [<VariantToken>]` + ` [<RoleToken>]`.
  - Always emit variant and role tokens. Variant map: `dubbing→Dubbing`, `lektor→Lektor`, `original→Original`,
    `standard→Standard`, `commentary→Commentary`; role map: `archival→Archival`, `reference→Reference`.
    Unknown/empty variant/role is an error (archive caller defaults empty variant to `standard` before calling).
  - Title cleaned with existing `CleanTitle`; resulting empty title or empty stem, reserved Windows device names,
    stem > `MaxStemBytes` (200), or stem ending in `.mka` are errors.
  - Required: title non-empty after cleaning; movie `TMDBID>0`; episode `TVDBID>0`, `Season>=0`, `Episode>0`;
    `LangISO2` exactly two lowercase ASCII letters; valid variant/role. Optional: `Year` (omit when 0; invalid
    negative → omit), `IMDBID` (omit when empty or not `tt` + 7–8 digits). A missing primary ID is a
    hard error naming the missing id and media type.
- Parse rules (right-anchored, byte-exact):
  - Strip exact `.mka`, then `.` + two lowercase letters (language). Reject uppercase/non-two-letter suffix.
  - Parse fixed trailing bracket groups from the right in exact order `[<Role>]`, `[<Variant>]`,
    optional `[imdb-…]`, primary `[tmdb-<digits>]` (movie) or `[tvdb-<digits>]` (episode, preceded by
    ` - S<2+ digits>E<2+ digits>`). Exactly one primary ID; bracket order and exact token casing are mandatory
    (`[Archival]`, `[Dubbing]`, provider prefixes lowercase, `tmdb` has no `tt`, etc.).
  - Episode marker: ` - S` + at least two digits + `E` + at least two digits (`S00E01`, `S100E100` valid);
    no season/episode on movie; movie year `(YYYY)` exactly 4 digits when present, order after title and before
    IDs. No episode title/codec/channels allowed anywhere.
  - Title is the text before the fixed suffix, cleaned by `CleanTitle`; reject leading/trailing whitespace,
    trailing separator artefacts, empty title, non-clean characters that would change on re-render.
  - **Round-trip gate:** `Parse` must return an error unless `Render(parsed.MediaType, Track(parsed))` reproduces
    the original basename byte-for-byte (including `.lang.mka`). This is the final authority for optional/required
    groups, zero-padding spelling, digits, title cleaning and case.
  - Return clear errors categorised enough for the UI (e.g. missing language suffix, missing/extra primary id,
    bad timestamp, unknown bracket token, non-canonical order/case, title not clean).

**Edge cases / acceptance criteria**

- Canonical examples render and parse: `Spirited Away (2001) [tmdb-129] [imdb-tt0245429] [Dubbing] [Archival].pl.mka`;
  `Spirited Away (2001) [tmdb-129] [Dubbing] [Reference].pl.mka` (no IMDb); year omitted when 0;
  `The Office - S02E03 [tvdb-81189] [imdb-tt0386676] [Lektor] [Archival].pl.mka`; `S100E100`; specials `S00E01`.
- Renderer refuses missing TMDB/TVDB id, invalid variant/role, bad language, empty title, over-length stem.
- Parser rejects: old template names (with codec/channels/episode title), missing `[Variant]`/`[Role]`, wrong
  order, lowercased brackets, extra brackets, uppercase language, 1-digit season/episode (`S2E3`), 3-digit year,
  IMDb `tt123`/`tt123456789`, duplicate IDs, a movie with `S..E..`, an episode with `(Year)`, non-cleaned title,
  basename that parses but does not re-render byte-for-byte.
- `FilenameIDs` behaviour and tests preserved (source release names still use it).

**Test plan**

```bash
cd /root/dubarr/backend && go test ./internal/naming/... -count=1 -v
cd /root/dubarr/backend && go vet ./internal/naming/...
```

**Out of scope:** caller updates (`vaultpath`, `vaultapi`, `cmd/dubarr`, settings); Writer/pipeline; Organise.

---

### U2 — Remove `vault.naming` from the settings package

- **Branch / worktree:** `feat/vault-naming-import/u2-settings-removal` · `/tmp/opencode/wt/u2-settings-removal`
- **Base:** integration branch after wave 0. **Depends on:** none.
- **Owned files:** `backend/internal/settings/settings.go`, `backend/internal/settings/settings_test.go`,
  `backend/internal/settings/seed_test.go` (only if a seed assertion references the removed key).

**Implementation notes**

- Delete `KeyVaultNaming`, `VaultNaming` struct + `UnmarshalJSON` season_folder guard, `DefaultMovieTemplate`,
  `DefaultEpisodeTemplate`, `knownKeys` entry, defaults entry, `serveable` case (including the legacy
  `season_folder` stripping), `normalize` case, `validateVaultNaming`, and `naming` import/comments about
  templates. No compatibility read path and no legacy-key shim: migration 0029 already deleted the stored row;
  a write carrying `vault.naming` is now an unknown key (`ErrUnknownKey` / strict decode refusal).
- Keep all other settings sections (including `vault.options`) and seeding logic unchanged.

**Tests**

- Remove all template/naming tests from `settings_test.go`; keep/add a test that `Set(ctx, "vault.naming", …)`
  is refused as an unknown key and that `KnownKeys()`/`Defaults()` omit it; migration deletion covered in U5.
- `Seed`/defaults tests still pass (fresh and existing-install seed paths).

**Gate**

```bash
cd /root/dubarr/backend && go test ./internal/settings/... -count=1
cd /root/dubarr/backend && go vet ./internal/settings/...
```

**Acceptance criteria:** `backend/internal/settings` has no `vault.naming` symbols/defaults/validators; known keys and
defaults exclude it; a write carrying it fails as unknown; all other sections and seed decisions unchanged.

**Out of scope:** API handlers (strict decode already rejects unknown keys; no API shape change other than the
missing key), frontend, vault callers, migration file.

---

### U3 — Frontend settings removal (`vault.naming`)

- **Branch / worktree:** `feat/vault-naming-import/u3-frontend-settings` · `/tmp/opencode/wt/u3-frontend-settings`
- **Base:** integration branch after wave 0. **Depends on:** none.
- **Owned files (exact):**
  - delete `frontend/src/components/VaultNamingSettings.tsx`
  - delete `frontend/src/lib/vault-naming.ts`
  - `frontend/src/pages/Settings.tsx`
  - `frontend/src/lib/api.ts` (remove `VaultNaming` type/comment and `'vault.naming'` entry from `DubarrSettings`;
    all other content untouched — B3 later adds import API here)
  - `frontend/src/lib/defaults.ts`
  - `frontend/src/lib/settings-diff.ts`
  - `frontend/src/lib/settings-help.ts`
  - `frontend/src/lib/settings-search.ts`
  - `frontend/src/lib/settings-sections.ts`
  - delete `frontend/src/test/vault-naming-lib.test.ts`, `frontend/src/test/vault-naming-settings.test.tsx`
  - update `frontend/src/test/settings-anchors-primitives.test.tsx`, `frontend/src/test/settings-diff.test.ts`,
    `frontend/src/test/settings-search.test.ts`, `frontend/src/test/settings-sections.test.ts`,
    `frontend/src/test/settings-unsaved-guard.test.tsx`

**Implementation notes**

- Remove the Vault naming settings card, its render case/import in `Settings.tsx`, defaults entry, diff/search/
  help entries, and section entry; remove all references/anchors/ids from tests. No replacement setting.
- Do not touch `frontend/src/pages/Vault.tsx` (B3 updates Organise wording/Part A copy), `hooks.ts`, or `App.tsx`.

**Tests / gate**

```bash
cd /root/dubarr/frontend && npm ci && npx tsc -b && npm run lint
cd /root/dubarr/frontend && npm test -- src/test/settings-anchors-primitives.test.tsx src/test/settings-diff.test.ts src/test/settings-search.test.ts src/test/settings-sections.test.ts src/test/settings-unsaved-guard.test.tsx src/test/settings.test.tsx
```

(`npm run build` is forbidden here; it writes `backend/web`.)

**Acceptance criteria:** Settings renders no Vault naming card, section entry, default, search/help/diff entry,
component or lib; TypeScript/lint/targeted tests pass; `frontend/src/lib/api.ts` no longer knows `VaultNaming`.

**Out of scope:** Vault page import UI, Vault Organise copy, hooks, bundle rebuild, backend.

---

### U4 — `vaultpath.Expected` uses the fixed contract

- **Branch / worktree:** `feat/vault-naming-import/u4-vaultpath` · `/tmp/opencode/wt/u4-vaultpath`
- **Base:** integration branch after wave 1. **Depends on:** U1.
- **Owned files:** `backend/internal/vaultpath/projection.go`, `backend/internal/vaultpath/projection_test.go`.

**Implementation notes**

- `Expected(tr naming.Track, mediaType string, p Projection)` drops the `movie, episode naming.Template`
  parameters and calls `naming.Render(mediaType, tr)` then `naming.VaultPath(p.Folder, tr, stem)`; keeps the
  `MaxPathBytes` check and error propagation (missing primary ID surfaces as render error).
- Update comments: folder projection stays arr-derived (ADR-0025); stem contract is hardcoded. `Folder`,
  `Locate`, `Resolve`, `ResolveWithin`, `SameDirectory` unchanged.

**Tests**

- Rewrite `projection_test.go` expectations to canonical names and include: movie with/without year/IMDb, episode
  with two-digit and 100-scale numbers, role in output, missing primary ID error, over-length path error, root
  folder (empty folder) path.

**Gate**

```bash
cd /root/dubarr/backend && go test ./internal/vaultpath/... -count=1
```

**Acceptance criteria:** `Expected` needs no templates, returns canonical vault-relative paths with role included,
propagates render/path errors, and keeps every existing folder-resolution rule unchanged.

**Out of scope:** `vaultapi` callers, `store` rows, frontend.

---

### U5 — Store: IMDb persistence, role on plan rows, migration 0029 test

- **Branch / worktree:** `feat/vault-naming-import/u5-store-imdb-role` · `/tmp/opencode/wt/u5-store-imdb-role`
- **Base:** integration branch after wave 0. **Depends on:** O0 migration.
- **Owned files:** `backend/internal/store/vault_tracks.go`, `backend/internal/store/vault_organise.go`,
  `backend/internal/store/vault_tracks_test.go`, `backend/internal/store/vault_organise_test.go`,
  new `backend/internal/store/vault_media_imdb_migration_test.go`.

**Implementation notes**

- `VaultMediaRecord` gains `IMDBID string`; `EnsureVaultMedia` inserts it into `vault_media.imdb_id` and, when
  an existing row has NULL/empty `imdb_id` while the new record supplies a non-empty value, fills it in
  (never clears or overwrites an existing non-empty value); `VaultMediaIDByRecord` remains read-only.
- `ListVaultTracks` and `VaultTrackPlanRows`:
  - prefer persisted `vault_media.imdb_id` (`COALESCE(NULLIF(m.imdb_id,''), <existing deterministic mirror
    lookup>)`) so an orphan's stored `[imdb-…]` survives with no mirror row;
  - add `TrackRole store.TrackRole` to `VaultTrackPlanRow` (select `COALESCE(t.track_role,'archival')`, scan,
    update query) so Organise renders `[Archival]`/`[Reference]` from the row;
  - keep existing deterministic mirror selection for pre-migration/legacy rows.
- `EnsureVaultMedia` identity stays `(media_type, tmdb_id, tvdb_id)` with NULL-safe comparison; series uses
  `tvdb_id` and NULL `tmdb_id`; movies use `tmdb_id` and NULL `tvdb_id`.
- Do not edit migration 0029; the new migration test applies the embedded migrations on a pre-0029 fixture and
  asserts: column exists; movies backfilled by `tmdb_id`; series backfilled by `tvdb_id` from episode cache rows;
  empty/NULL IMDb ignored; newest cache row wins; unrelated `vault_media` untouched; `vault.naming` row deleted
  while other settings rows remain; migration is forward-only; `schema.sql` still mirrors `0001`.

**Tests**

- Add store tests: orphan listing/plan row returns persisted IMDb with no cache row; existing row with empty
  IMDb filled on Ensure; non-empty IMDb not overwritten; plan row carries archival/reference role; migration
  backfill cases.

**Gate**

```bash
cd /root/dubarr/backend && go test ./internal/store -run 'TestMigration0029|TestSchemaSQLMirrorsMigration|VaultTrack|VaultMedia|EnsureVaultMedia' -count=1 -v
cd /root/dubarr/backend && go test ./internal/store/... -count=1
```

**Acceptance criteria:** migration 0029 test proves column/backfill/deletion and forward-only/schema invariants;
listing and Organise plan rows expose persisted IMDb (including orphans) and track role; EnsureVaultMedia
persists/fills IMDb without overwriting an existing non-empty value.

**Out of scope:** naming package, vaultapi, import store layer (B1), frontend.

---

### U6 — Vault API: listing and Organise use fixed naming + role + persisted IMDb

- **Branch / worktree:** `feat/vault-naming-import/u6-vaultapi-naming` · `/tmp/opencode/wt/u6-vaultapi-naming`
- **Base:** integration branch after wave 2. **Depends on:** U1, U4, U5.
- **Owned files (exact):** `backend/internal/vaultapi/vault.go`, `backend/internal/vaultapi/organise.go`,
  `backend/internal/vaultapi/language_tags.go`, `backend/internal/vaultapi/reference_compress.go`, and all
  existing `backend/internal/vaultapi/*_test.go` files (`vault_test.go`, `vault_layout_test.go`,
  `language_tags_test.go`, `organise_apply_test.go`, `organise_test.go`, `organise_runs_test.go`,
  `reference_compress_test.go`, `vault_history_test.go`). B2 later adds new import files; no B2 test exists yet.

**Implementation notes**

- Remove all `settings.KeyVaultNaming`/`VaultNaming`/template reads from listing config and Organise config.
  `listingConfig`/`namingConfig` becomes projection config only: `vaultDir`, `vaultRoot`, `roots`
  (rename to `projectionConfig` and update the two production callers + tests; keep behaviour: missing vault
  root degrades listing, Organise refuses; library roots still come from `store.DistinctLibraryRoots`).
- Build `naming.Track` with `Role: string(row.TrackRole.Effective())` (or row role), `Season`/`Episode` from
  pointers, IDs from `vault_media` and persisted `IMDBID`; call `vaultpath.Expected(tr, row.MediaType, projected)`.
- Organise: remove `codeInvalidTemplate` and all template refusal paths; keep `codeNameInvalid` for render errors
  (missing primary ID → 409 `name_invalid` naming the track, writes nothing). `projectRow` includes role so a
  preview destination/reason classifies a role-only rename correctly. Old-template files now classify as
  `needs_organise` / `stem_changed` and only move on apply; nothing automatic.
- `reference_compress.go` and `language_tags.go` keep working with the renamed config; their expected-after paths
  now use fixed naming (rename to canonical on compression/tag rewrite where the operator applies, unchanged flow).
- `vault.go` keeps `RegisterRoutes` signature and existing routes; B2 will add import routes.

**Tests**

- Update existing fixtures/assertions to canonical names and explicit roles; add cases:
  - listing: canonical file `in_place` + `expected_path` includes `[tmdb-…]/[tvdb-…]`, `[Variant]`, `[Role]`,
    language suffix; old template-named row is `needs_organise` without any disk change; missing primary ID
    yields `needs_organise`/render error; orphan media with `imdb_id` keeps bracket in expected path.
  - organise preview: moves old name to canonical; same canonical name is unchanged/rewrite path shape only;
    missing primary ID returns 409 `name_invalid`; apply still three-phase/preflight/rollback unchanged.
  - reference compression/language tags test fixtures updated for fixed expected paths; no behaviour change in
    their own rewrite protocol.

**Gate**

```bash
cd /root/dubarr/backend && go test ./internal/vaultapi/... ./internal/vault/... -count=1
cd /root/dubarr/backend && go test ./internal/vaultapi -run 'TestVault|TestOrganise|TestReference|TestLanguage' -count=1 -v
```

**Acceptance criteria:** vaultapi never reads `vault.naming`; listing expected paths and Organise destinations are
canonical with role + persisted IMDb; missing primary ID refuses Organise with `name_invalid` and writes nothing;
old-template files are `needs_organise` until manual Organise apply; existing test suite updated green.

**Out of scope:** archive hook, store SQL additions, B2 import routes, frontend.

---

### U7 — Archive hook writes the canonical name (cmd/dubarr owner)

- **Branch / worktree:** `feat/vault-naming-import/u7-archive-hook` · `/tmp/opencode/wt/u7-archive-hook`
- **Base:** integration branch after wave 1. **Depends on:** U1, U2, U5.
- **Owned files (exact):** `backend/cmd/dubarr/main.go`, `backend/cmd/dubarr/wiring_test.go`.

**Implementation notes**

- Delete `writeNaming`/`loadWriteNaming` and every template read; `loadStoragePaths` supplies `vault_dir` only.
- `archivePlanFor` signature drops `episodeTitle` (update `newVaultHook` caller and tests; remove the now-unused
  `EpisodeTitleForCacheRow` call from the hook). `vaultMediaFor` copies `IMDBID: job.IMDBID` into
  `VaultMediaRecord`.
- For each staged track render via `naming.Render(mediaType, naming.Track{...})`:
  - mediaType `movie`/`series`; Title = media.Title; Year = media.Year; Season/Episode from job (episode must
    have non-nil season >= 0 and episode > 0; movie leaves both zero); TMDBID/TVDBID/IMDBID from job/media;
  - Variant normalized exactly as writer does: trim, empty → `standard`, else lowercase, then validate;
  - Role = `string(track.Role.Effective())` (`archival`/`reference`);
  - Language: resolve `track.Language` with `probe.ParseLanguage` to ISO 639-1; fail with a clear queue-row error
    if no two-letter ISO 639-1 code (never render `.<3-letter>.mka`); keep `writer.Write` receiving
    `Language: track.Language` as before (writer resolves the same code).
  - Missing primary ID or invalid variant/role/language is a hard error for the queue row (no file archived).
- `newMemberPublished` reads storage paths only (no naming settings) and uses the same iso2 + canonical stem.
- No edits to `vault.Writer` API or pipeline; it still appends `.lang.mka` and writes the stem.

**Tests**

- Rewrite `wiring_test.go` naming assertions to canonical stems and full filenames (movies with/without
  IMDb/year, episode with series title/season/episode/variant/role, specials season 0 allowed, invalid language
  error, missing primary ID error, empty variant defaults to Standard). Remove old `vault.naming` seeding tests;
  add a regression test that a manually seeded legacy `vault.naming` settings row (raw SQL) has no effect and
  archive still renders the fixed contract (no shim). Keep existing replacement/upgrade/cleanup coverage updated
  only for canonical expected paths.

**Gate**

```bash
cd /root/dubarr/backend && go test ./cmd/dubarr/... -count=1
cd /root/dubarr/backend && go vet ./cmd/dubarr/...
```

**Acceptance criteria:** `cmd/dubarr` contains no `vault.naming` loader/reader; every archive stem renders the fixed
contract with role/variant/IDs/language; missing primary ID or invalid language fails the row before writing;
legacy stored `vault.naming` row has no effect; cmd tests green.

**Out of scope:** naming package internals, vaultapi, store, frontend, pipeline.

---

## Units — Part B (Vault Import / rebuild)

### B1 — Store layer for Vault Import

- **Branch / worktree:** `feat/vault-naming-import/b1-import-store` · `/tmp/opencode/wt/b1-import-store`
- **Base:** integration branch after wave 1. **Depends on:** O0, U5.
- **Owned files (exact):** new `backend/internal/store/vault_import.go`, new
  `backend/internal/store/vault_import_test.go`. Existing store files untouched.

**Implementation notes (new store API; names proposed, contract fixed)**

- **Readiness / duplicate / mirror helpers:**
  - readiness check: at least one enabled `arr_instances` row (the sync poller materialises a saved connection into
    it; `enabled = 1`, so a deleted/disabled connection does not count) **and** at least one `arr_library_cache`
    row (`SELECT 1 FROM arr_library_cache LIMIT 1`); does **not** inspect sync success/error
    (`last_sync_ok`, `last_sync_error`); a later failed sync with cached rows remains ready.
  - mirror lookups: movie by `tmdb_id`; episode by `tvdb_id` + `season_number` + `episode_number`; only rows
    from enabled arr instances, deterministic ordering (newest `last_seen_at`/highest `id`); return title,
    year, ids (`tmdb_id`, `tvdb_id`, `imdb_id`), `original_language_iso2`, `target_file_path`,
    `media_folder_path` for projection. Missing row = orphan.
  - mirror-only manual picker search: `SearchVaultImportTitles(ctx, q, limit)` over enabled mirror rows,
    returning `{media_type: "movie"|"series", tmdb_id, tvdb_id, series_id, title, year, imdb_id}` (series
    aggregated by `series_id`; movie one row each; no arr network call).
  - collision checks: existing audio track by stored relative path OR legacy absolute path argument; existing
    member key owner across all sets (reuse `VaultSetMemberOwner`); existing `vault_media` id by identity
    `(media_type, tmdb_id, tvdb_id)`; each returns typed/idempotent answers.
- **Per-row transactional import:**
  `ImportVaultTrack(ctx, rec VaultImportRecord) (VaultImportResult, error)`:
  - one `BeginTx` per file; inside the tx: reuse `vault_media` by identity if present (filling NULL/empty
    `imdb_id` when supplied) or insert it (including `imdb_id`, `vault_folder_path`, original language, year);
    re-check path uniqueness and member-key ownership inside the tx; create one new `vault_sets` row with
    `state = store.VaultSetActive`, fresh random `group_uuid`, `import_queue_id/source_label` NULL and the
    media/season/episode; insert one `audio_tracks` row with supplied fields, `set_id` = the new set, fresh
    `group_uuid`; commit. On any error rollback the whole row (no media/set/track left behind).
  - Track insert must use the store-owned `TrackRole` constants/validation and the existing member index;
    creation is not a transition (documented in `store/vault_sets.go`), so no transition call is needed for a
    brand-new `active` set, but state strings come from `store.VaultSetActive` (never retyped literals in
    vaultapi).
  - No new table; no update of existing tracks/sets.
- Provide nullable storage for `source_fps`/`bitrate_bps`/etc. as required by locked fields (`source_fps` NULL when
  probe reports 0/unknown; `lang_iso3`, `import_queue_id`, `source_release_name`, `notes` NULL; movie season/
  episode NULL; episode season/episode from filename).

**Tests**

- Temp SQLite store fixtures covering: readiness (no connection/no cache vs cache-only vs failed last sync with
  cache rows); movie/episode mirror lookups (enabled only, deterministic, missing = orphan; tvdb+season+episode
  required); picker search movie+series; collision queries by relative path and legacy absolute path, member
  key across set states; transactional import creates media+set+track and reuses existing media identity;
  duplicate member/path aborts row with no partial rows; unique/insert failures rollback; orphan media inserts
  IMDb and folder; matched media fills empty IMDb; fresh group_uuid each import; one set per file.

**Gate**

```bash
cd /root/dubarr/backend && go test ./internal/store -run 'TestVaultImport' -count=1 -v
cd /root/dubarr/backend && go test ./internal/store/... -count=1
```

**Acceptance criteria:** new store file surface supports readiness, mirror lookups/picker, collision checks and
one-transaction media+active-set+track import; import reuses media by identity, creates one fresh active
single-member set/group per file, rolls back the whole row on any failure, and exposes no new table; store tests
green.

**Out of scope:** HTTP handlers, file scanning/probing/hashing, naming parser, frontend, audit table.

---

### B2 — Vault Import HTTP API (vaultapi)

- **Branch / worktree:** `feat/vault-naming-import/b2-import-api` · `/tmp/opencode/wt/b2-import-api`
- **Base:** integration branch after wave 3. **Depends on:** O0, B1, U1, U5, U6.
- **Owned files (exact):** new `backend/internal/vaultapi/import.go`, new
  `backend/internal/vaultapi/import_test.go`; edit `backend/internal/vaultapi/vault.go` only to register the
  new routes and update the `RegisterRoutes` doc comment (U6 already merged; no other edit to `vault.go`).
  No `cmd/dubarr/main.go` edit: `vaultapi.Dependencies` already provides `DB`, `RequireAdmin`, `Prober`,
  `Rewriter`; Service already has `store`, `settings`, `prober`, `applyMu`.

**Routes (all admin-wrapped like existing vaultapi routes; 503 when RequireAdmin nil)**

| Route | Purpose |
|---|---|
| `GET /api/vault/import/status` | Readiness + setup info: `{ready, vault_root, reasons}`. Reasons codes: `arr_not_configured`, `library_not_synced`, `vault_not_configured`; each with human message + link hint (`settings-connections`, `library-refresh`). `vault_root` is the one configured `storage.paths.vault_dir` (resolved display); no picker. |
| `POST /api/vault/import/scan` | Read-only preview. Body optional `{overrides: [{path, media_type, tmdb_id?, tvdb_id?}]}` (manual matches). Returns `{vault_root, rows: [...]}`. 409 with reason when preconditions unmet. |
| `GET /api/vault/import/search-titles?q=` | Mirror-only manual-match picker candidates `{items: [{media_type, tmdb_id, tvdb_id, series_id, title, year, imdb_id}]}` (B1). No arr network call. |
| `POST /api/vault/import/apply` | Body `{rows: [{path, size, mtime_ns, match?: {media_type, tmdb_id?, tvdb_id?}}]}`. Re-validates preconditions (409 on failure), then per-row independent apply. Returns `{results: [{path, status: "imported"|"failed", code?, message?, track_id?, vault_media_id?, set_id?}], imported, failed}`. |

**Preconditions (status and scan/apply):** Radarr/Sonarr configured and at least one completed sync/cache row
(B1 readiness); vault root configured, existing and resolvable via `EvalSymlinks`. Scan/apply API returns 409
with the same first reason/message as status; a later failed sync does not afford a refusal when cache has rows.

**Scan contract (`import.go`)**

- Resolve vault root (EvalSymlinks) and walk recursively; skip any directory named `.trash` or starting with `.`;
  skip hidden files; skip symlinks and non-regular files; skip anything whose resolved path is outside the resolved
  root; scan only regular `.mka` files (suffix exact). Every found `.mka` gets a preview row (folder placement is
  never a blocker). Sort rows by relative path for determinism.
- Parse each basename with `naming.Parse` (U1). Unparseable → row `status: "unimportable"`, `reason` naming the
  parser refusal, `selectable: false`, no manual match, parsed fields null.
- Resolve identity:
  - apply any `overrides` entry matching this path: mirror-only candidate key resolved via B1; unknown key or
    media-kind mismatch → row `status: "manual_unresolved"`/unimportable-from-override? Use `status: "manual"`,
    `warning: "filename_disagrees"`, `selectable: false`, reason `match_not_in_mirror`.
  - otherwise mirror lookup by parsed primary ID (+ season/episode for episode): found → `status: "matched"`;
    absent → `status: "not_in_mirror"` (orphan), importable from filename fields.
  - manual override that resolves in mirror → `status: "manual"`, `warning: "filename_disagrees"` whenever the
    resolved media identity differs from parsed identity; media identity is the picked mirror media, while
    season/episode/variant/role/language stay from filename. (No coordinate remapping; the picked series need
    not contain the parsed season/episode.)
- Resolved `vault_media` preview record:
  - matched/manual: title, year, ids, `imdb_id`, `original_language_iso2` from mirror; `vault_folder_path` =
    arr projection `TitleFolder` from `vaultpath.Folder` using `arr_library_cache` target/media folder +
    `DistinctLibraryRoots` (fallback to the scanned file's relative folder when projection fails/roots absent).
  - orphan: movie `(movie, title, year(optional from filename), tmdb_id, imdb_id, original_language NULL, folder =
    file's relative folder)`; series `(series, title, year 0/NULL, tvdb_id, imdb_id, original_language NULL,
    folder = file's relative folder)`; parsed IMDb persisted so Organise keeps `[imdb-…]`.
- Duplicates/idempotence:
  - file path already represented in `audio_tracks.file_path` (relative or legacy absolute resolving to this
    file) OR member key `(vault_media identity, season, episode, lang_iso2, variant)` already owned by any
    track/set → `status: "already_in_vault"`, `selectable: false`, reason `already_in_vault`/`path_exists` or
    `member_exists`.
  - two or more scanned rows resolving to the same member key (after overrides) → each flagged
    `status: "duplicate_conflict"`, `selectable: false` (manual override can resolve one by changing identity);
    path duplicates likewise.
  - Default selection recommendation in response (`recommended: true`) only for clean automatically matched rows
    that are selectable and have no duplicate/override warning; orphans and manual overrides are selectable but
    `recommended: false`; unimportable/already/duplicate/manual-unresolved are not selectable.
- Row payload includes `path`, `size`, `mtime_ns`, `status`, `reason`, `selectable`, `recommended`, `warning`,
  `parsed` fields, resolved `vault_media` preview (and `existing_track_id` when already in vault).

**Apply contract**

- Re-run precondition check; 409 with same reason on failure.
- Sort selected rows by path; acquire `applyMu` (serialize with Organise apply in-process); process each row
  independently:
  1. reject duplicates/path collisions by re-resolving identity and checking B1 collisions inside the row tx;
  2. `Lstat` file: must exist, be regular non-symlink, be contained under resolved vault root; size and mtime_ns
     must equal the previewed values → else per-row fail `changed_since_preview` (do not insert);
  3. re-parse canonical basename with `naming.Parse` (reject non-canonical → fail);
  4. resolve identity/manual match via mirror store (picked candidate must still exist and same media kind;
     otherwise fail `match_not_in_mirror`); never rename/move/probe-write the file;
  5. compute SHA-256 over file bytes and probe with `Prober.Probe` (read-only): require at least one audio track;
     use the audio track fields (prefer one audio stream; multiple/zero audio → per-row failure, see Planner
     resolutions); `codec`, `channels` = same channel layout rule as extraction (`extract.ChannelLayout`),
     `channel_count`, `sample_rate`, `duration_ms` from ffprobe (stream duration then container fallback),
     `bitrate_bps` from ffprobe (NULL when 0/unknown), `source_fps` from probe only when >0 else NULL;
  6. build rebuilt record: `sha256`, `codec`, `channels`, `channel_count`, `bitrate_bps`, `sample_rate`,
     `duration_ms`, `source_fps`, `track_role` from parsed `[Role]`, `variant` from parsed `[Variant]`,
     `lang_iso2` from suffix, `lang_iso3` NULL, `is_original_lang = 1` iff resolved media's mirror
     `original_language_iso2` equals track language (orphans → 0), `group_uuid` fresh per file, one active
     single-member `vault_sets` row per file (fresh group_uuid; no source-group marker in filename),
     `import_queue_id/source_release_name/notes` NULL, movie season/episode NULL, episode season/episode from
     filename, `file_path` = vault-relative path (never renamed), media metadata from mirror or orphan filename
     fields, `vault_folder_path` as above, `vault_media.imdb_id` persisted;
  7. B1 `ImportVaultTrack` in its own transaction; success → `{status:"imported", track_id, vault_media_id,
     set_id}`; any failure rolls back that row only and returns `{status:"failed", code, message}`; continue
     remaining rows (earlier rows stay committed).
- Re-running scan after import reports imported files as `already_in_vault`/unselectable (idempotent).
- Log per-apply summary via `slog` (`component=vault-import`, counts, per-row path/outcome; never secrets).
  No import history table.

**Tests (`import_test.go`)**

- Status/scan/apply 409 precondition matrix (no connections, empty cache, failed-last-sync with cache rows ready,
  missing vault root); admin middleware behavior.
- Scan: hidden/.trash/symlink/non-regular excluded; every `.mka` including non-canonical/unimportable listed;
  canonical movie/episode matched; orphan movie/episode not_in_mirror; manual override changes identity, sets
  `filename_disagrees`, keeps coords; missing mirror candidate fails safely; duplicates with DB and among scan;
  recommended/selectable flags.
- Apply: per-row independent results (good row imports, changed-size/mtime row fails, colliding path/member row
  fails, unreadable/corrupt probe fails; earlier rows persist); re-check file stats; rebuild assertions for every
  field (sha256, codec/channels/channel_count/sample_rate/duration/bitrate/source_fps NULL, role, variant,
  lang_iso2/iso3 NULL, is_original_lang matched/orphan, media fields, folder path, fresh group_uuid, active
  single-member set, no import_queue/source/notes, movie null coords, episode coords from filename); no
  rename/move of file bytes; idempotent re-scan; manual match warns/re-organise later; `Prober` test fixture
  (generate tiny mka with ffmpeg or inject probe seam; never write inside vault file).
- Do not touch existing `vaultapi/*_test.go` fixtures except new file.

**Gate**

```bash
cd /root/dubarr/backend && go test ./internal/vaultapi -run 'TestVaultImport' -count=1 -v
cd /root/dubarr/backend && go test ./internal/vaultapi/... ./internal/store/... -count=1
cd /root/dubarr/backend && go vet ./internal/vaultapi/...
```

**Acceptance criteria:** all four routes registered admin-only; status/scan/apply enforce the same 409
preconditions and ignore last-sync failure when cache rows exist; scan is read-only, lists every found `.mka`
(canonical/orphan/unimportable/duplicates), skips `.trash`/hidden/symlink/outside-root; manual match is mirror-only
and keeps filename coords/variant/role/language; apply re-checks stats/uniqueness, rebuilds every locked field
per row transaction with per-row results and logs, imports nothing partially, renames nothing, and re-scan is
idempotent.

**Out of scope:** frontend; Organise/rewrite apply; re-mux/sync jobs; `.mka` metadata writes; audit/history
table; path picker; Library Import queue.

---

### B3 — Vault Import UI + Library (Vault) page entry points

- **Branch / worktree:** `feat/vault-naming-import/b3-import-ui` · `/tmp/opencode/wt/b3-import-ui`
- **Base:** integration branch after wave 4. **Depends on:** B2, U3 (and U6 merged; route contract frozen by B2).
- **Owned files (exact):**
  - new `frontend/src/pages/VaultImport.tsx`
  - new `frontend/src/lib/vault-import.ts`
  - new `frontend/src/components/vault/ImportMatchDialog.tsx` (manual match picker, if separated)
  - `frontend/src/App.tsx` (add `/vault/import` route)
  - `frontend/src/lib/api.ts` (add Vault Import types/methods; U3 already removed `VaultNaming`)
  - `frontend/src/lib/hooks.ts` (status/scan/apply/search hooks + query keys/invalidation)
  - `frontend/src/pages/Vault.tsx` (Import media empty-state CTA + persistent toolbar action with disabled
    reason; Organise copy update to fixed filename contract, remove template wording and `invalid_template`
    translation)
  - new `frontend/src/test/vault-import.test.tsx`
  - update `frontend/src/test/vault.test.tsx`, `vault-organise.test.tsx`, `vault-refresh.test.tsx`,
    `vault-layout.test.tsx`, `vault-history.test.tsx`, `vault-sets.test.tsx`, `vault-tree.test.tsx`,
    `theme-pages.test.tsx` (mock `/api/vault/import/status` as needed; Organise copy expectations)

**UI contract**

- Route `GET`-only page `/vault/import`, heading **"Import media"**, domain term **"Vault Import"** visible in
  copy/description (e.g. helper text); no new nav item (entry points are the Library page actions).
- Two-step Sonarr-style flow:
  1. Step 1: show configured vault root read-only (from status; no directory picker), disabled reason + links
     Settings → Connections and Library Refresh (arr mirror page) when not ready, **Scan** button calls
     `/api/vault/import/scan`.
  2. Step 2: preview table from scan: checkbox per row (selectable/enabled rules from server), per-row file
     path, resolved title/media/identity/status badge (`Matched`, `Not in mirror`, `Manual match`, `Already in
     vault`, `Duplicate conflict`, `Unimportable` + reason), warning **"filename disagrees — Organise will
     rename"** for manual override; manual match action on every parseable row opens mirror-only picker using
     `/api/vault/import/search-titles`, re-scans with override; Apply selected button posts selected rows with
     path/size/mtime_ns/match; per-row Apply results displayed (imported/failed + reason); refresh/invalidate
     vault queries after apply; empty scan state, load/error/409 states handled.
- Default selection follows server `recommended` (clean matched rows only; orphans/manual not preselected);
  unimportable/already-in-vault/duplicate-conflict rows cannot be selected; manual match also works on
  selectable rows; file path never changes in UI.
- Library page (`Vault.tsx`):
  - persistent toolbar action **Import media** always (links `/vault/import`); when status not ready, disabled
    with visible reason and links Settings → Connections / Library Refresh (same server reason codes).
  - when `audio_tracks` is empty (`items.length === 0`, not loading/error), empty state offers **Import media**
    with short explanation; keep existing "Vault is empty" explanation alongside.
  - Organise copy updated: no "patterns in Settings → Vault naming"; describe the fixed filename contract;
    remove `invalid_template` refusal translation case.
- Existing Library Import page/API and route untouched.

**Tests / gate**

- `vault-import.test.tsx`: route render heading/term, status not-ready disabled+reason+links, scan step 1/2,
  root displayed/read-only, rows/statuses, selection defaults + disabled rows, manual match dialog/picker/search
  and re-scan warning, apply selected payload/result rendering, apply invalidation, error/409 states.
- Update vault tests for status mock + toolbar action + empty state CTA; Organise copy tests.
- Gate (no bundle build):

```bash
cd /root/dubarr/frontend && npm ci && npx tsc -b && npm run lint
cd /root/dubarr/frontend && npm test -- src/test/vault-import.test.tsx src/test/vault.test.tsx src/test/vault-organise.test.tsx src/test/vault-refresh.test.tsx src/test/vault-layout.test.tsx src/test/vault-history.test.tsx src/test/vault-sets.test.tsx src/test/vault-tree.test.tsx src/test/theme-pages.test.tsx
```

**Acceptance criteria:** `/vault/import` renders heading "Import media"/domain Vault Import with confirm-root +
Scan then preview table/selection/manual match/Apply/per-row results; Library page has empty-state and persistent
toolbar Import media actions with disabled reason + Settings → Connections/Library Refresh links; Organise copy
describes the fixed contract and no template setting; existing Library Import untouched; frontend tests/lint/typecheck
green without writing `backend/web`.

**Out of scope:** backend changes, bundle rebuild, settings page, Library Import page, nav item.

---

### B4 — Rebuild and commit the embedded SPA bundle

- **Branch / worktree:** `feat/vault-naming-import/b4-web-bundle` · `/tmp/opencode/wt/b4-web-bundle`
- **Base:** integration branch after wave 5. **Depends on:** U3, B3 (all frontend source changes landed; no
  backend source changes needed).
- **Owned files (exact):** generated `backend/web/**` only (new hashed JS/CSS asset, updated `index.html`,
  removed stale asset as emitted; `backend/web/doc.go` unchanged). No hand-editing of generated files.

**Implementation notes / gate**

```bash
cd /root/dubarr/frontend && npm ci && npm test && npm run lint && npm run build
cd /root/dubarr && git status --porcelain -- backend/web
cd /root/dubarr/backend && go build ./cmd/dubarr && go test ./internal/webui/... -count=1
```

Commit the regenerated `backend/web` output; after commit `git status --porcelain -- backend/web` must be
empty and CI's build-drift check must pass. Do not run `npm run build` in any other unit.

**Acceptance criteria:** `backend/web` contains exactly the output of `npm run build` with all frontend changes,
no stale old asset remains, `doc.go` untouched, and the committed bundle reproduces cleanly (`git status --
backend/web` empty after build).

**Out of scope:** any source edit, lockfile change, docs/protected files.

---

## Docs phase (wave 7, orchestrator-only, after B4)

Not coder work; protected files only:

- New ADR e.g. `docs/adr/0036-vault-filename-contract-and-import.md` (next free number at implementation time):
  records the hardcoded mandatory filename contract + strict parser/round-trip + IDs/IMDb persistence +
  Vault Import rebuild semantics; **supersedes only ADR-0022's operator-editable-template clauses** (fixed
  naming replaces templates; ADR-0022's plan-gate, preflight, three-phase apply, and rollback/needs_attention
  rules remain in force). Cross-reference ADR-0014/0015/0025/0028/0029/0031.
- `GLOSSARY.md`: add **Vault Import** term (page heading "Import media", route `/vault/import`, rebuild
  semantics); update **Organise Plan** wording (fixed contract, no templates); add/define **Vault Filename**
  contract (tokens, IDs, variant/role, language suffix, strict round-trip, missing primary ID hard error).
- `AGENTS.md` and `VISION.md` touch-ups mentioning templates/naming where they still imply configurability;
  remove references to editable vault templates if present. No changes to applied migrations or `schema.sql`.
- Commit docs as a separate conventional `docs:` commit; final PR check green after docs (docs don't touch code).

---

## Edge cases and acceptance checklist

- [ ] Canonical movie/episode names render exactly as locked; omitted year/IMDb; `[Standard]` always present;
      `[Archival]`/`[Reference]` always present; variant/role token maps exact; `S100E100` and `S00E01` valid;
      missing primary ID hard error at archive and Organise preview (`name_invalid`).
- [ ] Parser rejects all non-canonical names and succeeds only when re-render is byte-identical; old template
      files are unimportable in Vault Import and `needs_organise` in listing/Organise until manually applied.
- [ ] `vault.naming` absent from settings schema/known keys/defaults/validation/normalisation/UI/tests/hooks;
      stored row deleted by migration 0029; a write with the key is refused as unknown; no shim.
- [ ] `vault_media.imdb_id` added + backfilled by migration 0029; new matched/orphan media persist IMDb;
      listing and Organise render it without stripping; `schema.sql` byte-identical to 0001.
- [ ] Vault Import entry points always on Library page (empty-state CTA + persistent toolbar action), disabled
      with reason + Settings → Connections / Library Refresh links when preconditions fail; `/vault/import`
      heading "Import media", domain term Vault Import; step 1 root read-only + Scan; step 2 preview selectable
      rows/manual match; Apply per-row results; no arbitrary path picker.
- [ ] Scan read-only, recursive `.mka`, skips `.trash`/hidden/symlinks/outside-root, includes non-canonical as
      unimportable; matching by movie tmdb / episode tvdb+season+episode; orphans importable with "Not in
      mirror"; manual match mirror-only, overrides identity, keeps coords/variant/role/language, warns
      "filename disagrees — Organise will rename"; nothing renamed by import.
- [ ] Duplicate/idempotence: DB path or member key -> already in vault/unselectable; two scanned files same
      member key -> duplicate conflict; apply re-checks uniqueness + previewed size/mtime; per-row collision/
      change fails only that row, others still import; re-scan idempotent.
- [ ] Apply rebuilt fields match every locked field (sha256, probe fields, nullable lang_iso3/queue/source/
      notes/source_fps, variants/roles, lang suffix, is_original_lang mirror comparison, fresh group_uuid, one
      active single-member set per file, media metadata/folder path matched vs orphan); per-row tx; result
      returned/logged; no new audit table.
- [ ] Existing Library Import untouched; frontend bundle regenerated once in B4 and committed; no media/secrets
      committed; Linux only.

---

## Overall verification commands

```bash
# Backend (final, after wave 6)
cd /root/dubarr/backend
go build ./cmd/dubarr
go test ./... -timeout 30m
go vet ./...

# Targeted migration/schema/store
go test ./internal/store -run 'TestMigration0029|TestSchemaSQLMirrorsMigration' -count=1 -v

# Targeted naming/vault/import
go test ./internal/naming/... ./internal/vaultpath/... ./internal/vaultapi/... ./internal/store/... ./cmd/dubarr/... -count=1

# Frontend (B4 exact, after all frontend source)
cd /root/dubarr/frontend
npm ci
npm test
npm run lint
npm run build

# Bundle drift (after B4 commit)
cd /root/dubarr && git status --porcelain -- backend/web

# No retired setting / no protected drift
cd /root/dubarr && rg -n 'vault\.naming|VaultNaming|movie_template|episode_template' backend frontend/src --glob '!backend/internal/store/migrations/0029_*' --glob '!*.md'   # expect no matches
cd /root/dubarr && git diff --name-only main -- AGENTS.md VISION.md GLOSSARY.md docs/adr LICENSE backend/schema.sql backend/internal/store/migrations/0001_initial.sql backend/internal/store/migrations/0002_auth.sql  # expect none from coder units; docs phase only touches AGENTS/VISION/GLOSSARY/docs/adr
```

Optional lab smoke (if stack available; no code changes):

```bash
dubarr-lab up   # http://127.0.0.1:8080
# Settings: no Vault naming card; Vault page empty state offers Import media; /vault/import shows configured root.
# Scan a vault with canonical + orphan + non-canonical files; preview/select/apply; re-scan shows already in vault.
# Organise preview on a manual-matched/manual/file shows canonical destination; nothing moved automatically.
dubarr-lab down
```

---

## Definition of done (PR)

1. Plan document committed with the PR; wave 0 migration `0029_vault_media_imdb_and_retire_naming.sql` present
   with exact SQL and protected files untouched by coder units.
2. All eleven coder units merged in the stated wave order into `feat/vault-naming-import`; their owned file
   lists respected; no other source files edited.
3. `cd backend && go build ./cmd/dubarr && go test ./... -timeout 30m && go vet ./...` green.
4. `cd frontend && npm ci && npm test && npm run lint && npm run build` green; `backend/web` regenerated and
   committed by B4 so CI drift check is clean.
5. `rg` finds no `vault.naming`/template/codec-in-name settings references in live backend/frontend source
   (`backend/internal/store/migrations/0029_*` delete statement and docs/plan excepted); no compatibility shim.
6. Docs phase commit adds the superseding ADR, GLOSSARY terms/wording, and AGENTS/VISION touch-ups; no applied
   migration or `schema.sql` changed; no media/secrets committed.

---

## Risks, conflicts and sequencing notes

1. **Naming API break is repo-wide.** U1 replaces `naming.Template`/`Parse`/`Validate`; `settings` (U2),
   `vaultpath` (U4), `vaultapi` (U6) and `cmd/dubarr` (U7) callers are updated in waves 1–3. The integration
   branch is intentionally not compiling between U1 landing and U6/U7 wave-3 merge; the PR head (all units)
   must be green. Do not open/review unit PRs individually; one PR per instruction.
2. **Shared-file serialization:** `vaultapi/vault.go` U6 → B2; `frontend/src/lib/api.ts` U3 → B3;
   `frontend/src/pages/Vault.tsx` B3 only; `backend/cmd/dubarr/main.go` U7 only; `backend/web/**` B4 only.
   Do not parallelize across these edges.
3. **Migration 0029 must be created by orchestrator before U5/B1/B2**; U5 adds the migration test but must not
   edit the migration. Backfill correctness relies on Sonarr episode cache rows carrying series `tvdb_id` (as
   `sonarr_sync.go` does); series/movies without matching cache rows keep NULL `imdb_id` (optional bracket).
4. **Store vs API package boundary:** B1 owns only new store files; B2 owns new vaultapi files plus the one
   route-registration edit in `vault.go`. Any needed shared helper must be added in B1's new file or duplicated
   narrowly, never in U5's files.
5. **Bundle drift:** CI rebuilds the SPA and fails if `backend/web` differs; only B4 runs `npm run build` and
   commits the exact output; no hand edits. Frontend unit gates must use `npx tsc -b` + `npm test` (not build)
   to avoid touching `backend/web`.
6. **Vault Import apply probe/hash cost and partial success:** Apply re-probes/hashes each selected file and
   commits per-row transactions; a later row failure must not roll back earlier rows. Use the same file-stat/
   path-containment checks as existing vault writers (Lstat, regular file, symlink/escape refusal) and serialize
   apply with Organise via `applyMu`.

---

## Planner resolutions (locked contract silent; implementation-level only — no reopen)

- Manual match picker offers the same media kind as the parsed row (movie↔movie, episode↔series); cross-kind
  overrides are refused as `match_media_type_mismatch`. Picked series need not contain the filename's
  season/episode (no coordinate remapping; picks change media identity only).
- Duplicate-conflict rows among scanned files are unselectable until a manual override changes one row's identity;
  apply results are emitted in sorted relative-path order so competing identities resolve deterministically.
- Apply requires a readable audio track from ffprobe (zero or multiple audio streams → per-row failure
  `probe_failed`/`ambiguous_audio`); `duration_ms` uses stream duration then container fallback, 0/unknown stored
  as 0/nullable as existing schema allows; `source_fps` NULL when 0/unknown.
- Matched media whose arr folder cannot be projected falls back to the scanned file's actual relative folder for
  `vault_media.vault_folder_path`; projection failure never blocks a row.
- Precondition "configured" uses an enabled `arr_instances` row plus `arr_library_cache` row existence; it
  deliberately ignores last sync success fields (`last_sync_ok/last_error`).
- No open questions remain: all contract details in the request are treated as locked.
