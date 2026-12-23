# Single-binary appliance: pure-Go in-process DSP, React/TypeScript frontend — no Python

Dubarr ships as a **single executable** `dubarr` — HTTP API, embedded
React/TypeScript SPA, pure-Go SQLite, job queue, arr clients, ffmpeg/mkvmerge
orchestration and the DSP. There is no second binary and no engine to resolve on
`PATH`. The runtime stack is **Go, React, TypeScript**, plus the external
`ffmpeg`, `ffprobe` and `mkvmerge` tools on `PATH`; there is no Python anywhere.

The DSP is pure Go and runs in-process (`backend/internal/dsp`: `wav`,
`correlate`): it reads WAV PCM slices and computes `offset_ms = t_target −
t_source` with `go-fft/fft` pinned exactly. Reference values live in
`backend/internal/dsp/testdata` and are checked in CI. `/api/health` does not
report an engine, because one cannot be missing. Release archives contain
`dubarr` only, and the Docker image has no Rust build stage.

The design goal for footprint is qualitative: a small **idle** footprint, in the
tens of megabytes while idle. That is explicitly **not a strict cap** — active
jobs decode and analyse media and may exceed it. What this design rejects is
background software idling at hundreds of megabytes while doing nothing.

## Consequences

- The correlator reproduces the reference offsets on the committed fixtures and
  on both reference films, and is checked in CI.
- An operator who installed `dubarr-sync` on `PATH` can delete it; nothing reads
  it.

Status: accepted
