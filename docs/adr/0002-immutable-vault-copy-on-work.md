# Immutable Audio Vault with Copy-on-Work

Extracted tracks are written once into a separate Vault and never modified by the
processing pipeline; every job copies them into the temp folder and verifies
SHA-256 before processing. We accept the extra disk/IO cost so that Radarr/Sonarr
or any external processing pipeline deleting or replacing a video can never
destroy archived dubbing, and so sync/mux bugs cannot corrupt the archive.

The only vault writes other than archiving are operator-initiated removal and
replacement to the Vault Trash (ADR-0015). Reference-only tracks may be stored
compressed at ingest instead of as byte copies (ADR-0031).

Status: accepted
