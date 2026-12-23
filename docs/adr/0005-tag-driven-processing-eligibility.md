# Tag-driven processing eligibility for targets

The Processing Gate decides which **target** files Dubarr acts on. It is a user-configured tag filter, not a coupling to any third-party tool: the operator chooses which filename tags mark a file as ready for processing. Tdarr (or any other tool) is only one possible producer of such tags, and it appears here solely as an example marker format.

**Criteria.** Required/excluded filename tags with ANY / ALL / REGEX match mode and case-sensitivity (`settings.target.tag_filter`), plus the optional arr criterion: Radarr/Sonarr tags matched by label and root folders matched by canonical path, AND-ed with the filename criterion and failing closed with `waiting_for_tags` when an arr criterion is active and no library row exists. Arr tag metadata is refreshed on the settled 300 s arr poll, so eligibility can lag an arr tag edit by up to one poll interval. Enforcement is unconditional: the former enforce toggle is retired, its setting key and any stored value are preserved and ignored rather than migrated, and every settings-sourced rule is built through `RuleFromTagFilter`, so no read path can produce a non-enforcing rule. The section that configures the criterion is called **Target selection**.

**REGEX entries are Go regular expressions (RE2) matched against the file's own name**, not its folder and not a shell glob: there are no backreferences and no lookaround, and a pattern that does not compile matches nothing. The settings page shows an example that the same compile path is tested against, so the illustrated dialect cannot drift from the one that runs.

**Targets are gated; sources are never tag-gated.** Source ingestion follows the Export Policy and Vault rules of ADR-0002 — every file dropped into `WATCH_DIR` or imported through the GUI is processed as a source (probe, arr identification with automatic then manual fallback, approval queue, export-policy extraction into the Audio Vault), regardless of its filename tags. Nothing in this gate may be read as source gating.

A target without the configured criteria is left completely alone: no sync, no Studio preview, no mux — even when matching source tracks are already available in the Vault. Coverage spans **all** jobs that consume the target, so an ineligible target is rejected at sync-job creation, at mux re-check and in Studio preview alike.

An ineligible target reports `waiting_for_tags`. The only bypass is the existing force override (`security.options.allow_force_tag_override`), and it concerns **targets only** — it can never admit a source.

An empty required-tag list is neutral (ADR-0012): nothing is blocked until the operator configures a criterion.

We accept that eligibility depends on metadata another tool writes, rather than owning that processing step. Filename tags keep the gate dependency-free and testable, and they let any external pipeline drive eligibility by renaming, without Dubarr importing another product's API.

Note: the tag has two roles. It is a **policy selector** — which targets dubarr may touch at all — and in the reference deployment it doubles as a **pipeline-stage marker**, meaning the upstream video pipeline has finished with the file. Eligibility may come from a filename tag or from arr tags on the title. Muxing before the upstream stage is not destructive (a well-built pipeline keeps the tracks the operator wants), but it is wasted: the pipeline replaces the file, so the mux goes with it. The gate is therefore enforced for policy and for a sane sequence rather than to prevent data loss (ADR-0017).

Status: accepted
