# Restart Dubarr in place by graceful shutdown and re-exec

Some settings are wired when Dubarr starts, not read per job: the watch,
vault and work paths each back a running subsystem (the scanner, the extract
worker, the sync worker), and swapping a root under a live worker is not safe.
Saving a changed value therefore does not take effect immediately; the supervisor
cannot apply it to a running subsystem, and the app needs an operator action to
restart plus an API telling the UI that a restart is pending.

A restart cannot assume an external supervisor. The Docker entrypoint `exec`s
the binary as PID 1, and a deployment (including the test lab) may set
`restart: "no"`; a native run has no supervisor either. Exiting and waiting for
Docker to bring the container back would leave those deployments stopped.

## The decision

The backend is the single source of truth for "restart pending". The supervisor
already holds the paths each running subsystem was built with; it compares them
with the saved settings and returns the restart-required setting keys.
`GET /api/settings` and `PUT /api/settings` carry that list as
`restart_required` (always an array, fixed order: `storage.paths.watch_dir`,
`storage.paths.vault_dir`, `storage.paths.work_dir`). A subsystem started after
boot adopts the saved value and is not pending. The list is derived, never
persisted — no migration.

The Settings page renders from that list, and restart is available on two
surfaces. The **System** page always shows a **Restart Dubarr** control whose
confirmation dialog lists the restart-required fields when any are pending and
uses generic confirmation copy when none are. On the Settings page a save that
newly creates or changes a pending value opens a popout with **Restart now** and
**Later**; **Later** leaves a persistent banner naming the affected fields with a
working **Restart** button and a link to the System page. The banner survives
reload and disappears when the value is reverted or the app restarts.

An admin-only `POST /api/system/restart` performs the restart. It is refused
with `409` while any sync job is in a non-terminal status (derived from the sync
job transition table — finish or cancel it first), and a second concurrent call
is refused the same way. On success it moves to `restarting`, acknowledges with
`202` (`Connection: close`) and flushes that response before shutdown begins. It
then cancels the serving context so HTTP drains (bounded), stops the supervised
workers, closes the logger, closes SQLite last so the WAL is released, and
finally calls `syscall.Exec` on the same executable with the same arguments and
environment.

`Exec` (not fork) keeps the same PID — PID 1 in the container — along with
arguments, environment, working directory and stdio; the entrypoint is not
re-run. A failure to close or exec logs the cause to stderr and exits 1 rather
than executing over an unclean database.

## Why not fork or a supervisor loop

Forking without exec is unsafe in the Go runtime. Fork+exec would need a parent
supervisor for signal forwarding, waiting and reaping, and a second process,
while still not changing PID-1 semantics in the container. A shell restart loop
in the entrypoint fixes Docker only and leaves native installs with no restart
path. Re-exec is Linux-only, which matches ADR-0016.

## Consequences

- Sessions, secrets, the database and settings survive because they live in
  DATA_DIR; the new process re-seeds idempotently and rebinds the closed
  listener. Brief downtime is covered by the frontend polling `/api/health` and
  reloading settings until `restart_required` clears, with a timeout and retry.
- A restart is refused while a sync job is active; extraction and other workers
  are drained by their existing `Stop`. A job created by extraction in the gap
  between the guard check and worker stop is a residual race, bounded because
  the worker is stopped before the database closes.
- Failure exits the process; under `restart: "no"` the operator or container
  policy must intervene, and the UI shows the couldn't-reconnect guidance.
- A native `--desktop` run reopens the browser after re-exec because the flags
  are preserved.
- No individual subsystem restart, no global restart indicator outside the System
  page and the Settings pending banner/popout, no entrypoint/compose change, no
  auto-restart, no Windows support.

Status: accepted
