# Opt-in audio transcode rules override the no-lossy-re-encode default

Users may define ordered Transcode Rules that change the codec, channels, bitrate or sample rate of the track injected into the Target MKV. Rules are evaluated against the temp-folder copy of the vault track before muxing, first match wins, and an empty rule list preserves the lossless-copy behaviour (ADR-0002).

Transcoding is an explicit user opt-in: the Audio Vault stays write-once and lossless (ADR-0002), and tempo adjustment plus transcoding fold into a single ffmpeg encode to avoid a second generation loss. Reference-only tracks may be stored compressed at ingest outside the transcode rules (ADR-0031). The default remains no transcoding.

Status: accepted
