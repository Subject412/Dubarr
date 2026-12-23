// Package arrgate provides one request-pacing gate per arr instance.
//
// It owns scheduling, backoff pause state, the lookup cache, lookup
// single-flight and the interactive-priority context marker. It uses only the
// standard library and imports neither arr, store nor settings.
//
// Every request path for an arr instance (library polls, parse, identify
// lookups, rescans, test connection) shares the gate. Normal requests share a
// 60 requests/min token bucket (burst 5); lookups get their own 10 requests/min
// bucket (burst 1, concurrency 1) with a successful-result cache (TTL 10 min,
// at most 1024 entries). Rates are fixed central defaults, not settings.
//
// Wait blocks for a token in the requested class. Interactive callers mark
// their context with WithPriority so their waiters are dispatched before
// background waiters in the same bucket, still paced. Observe records an HTTP
// outcome and pauses the instance after a 429 or 5xx: it honours the
// caller-parsed Retry-After up to the 5 min cap, otherwise uses a short
// exponential pause (1s, 2s, 4s, ... capped at 30s) cleared by a non-429/5xx
// outcome. DoLookup serves cached lookup results and runs cache misses under
// the lookup class, the per-instance concurrency slot and single-flight;
// DoLookup acquires the lookup token and concurrency slot itself, so fn
// performs only the HTTP exchange and calls Observe (it must not call Wait
// again for that request).
//
// The gate is safe for concurrent use. Tests can inject a tiny Config and a
// Clock/Timer seam through New so no wall-clock sleeps are needed.
package arrgate
