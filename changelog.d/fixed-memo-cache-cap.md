`serve`: bound the `/v1/unstick` and `/v1/loop` memo caches. Both endpoints
are unauthenticated, so a caller polling distinct repos could grow the memo
entry map for the life of the process (the TTL only gated serving; nothing
was ever deleted), with each held report a full PR-backlog classification.
Each memo now holds at most `BUZZSAW_MEMO_CACHE_MAX` entries (default 256, or
`--memo-cache-max`), evicting the least recently used and dropping entries
past the TTL, which can never be served again, and the held counts are
exported as `buzzsaw_unstick_cache_entries` and `buzzsaw_loop_cache_entries`
so the cap being hit is visible in `/metrics`.
