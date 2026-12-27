Unit tests now cover review-time clock building (`ReviewClocks`,
`fetchEvidence` and `clocksFor` in `internal/app`): per-head event
matching, exclusion of the review's own check, superseded heads, the
per-refresh fetch budget, cached evidence reuse, failed reads staying
out of the cache, and hive timing overriding local throttle history,
which previously had no direct tests.
