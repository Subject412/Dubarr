# Mock-first Radarr/Sonarr integration

Automated tests run against mock arr servers reproducing the pinned product contracts — Sonarr `/api/v5` and Radarr `/api/v3` (ADR-0023); no live Radarr/Sonarr exists in the dev environment. Real-instance integration is an optional later pass with keys entered through the UI only. We chose mocks so acceptance is reproducible without external infrastructure.

Status: accepted
