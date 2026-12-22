`serve`: panel enrichment failures are no longer silent. The panel build
drops four best-effort lookups on the floor when they fail (the labeled
issue links behind the recommendation cards, the merged PR list behind the
scoreboard and coverage, the queue's landing comments behind the scoreboard
marking, and the merged PR count behind coverage), and the review-time path
drops the hive timings read the same way, so a fine-grained token without
issues read scope, a repo with issues disabled, or a mistyped
`BUZZSAW_HIVE_URL` degraded the dashboard indefinitely with no log line and
no metric: a missing scoreboard, coverage, issue links or review timings
was indistinguishable from absent data. Each dropped enrichment error is
now logged once per refresh as a `WARN` line (`panel enrichment failed
repo=<repo> source=<source>: <err>`) and counted in `/metrics` as
`buzzsaw_panel_enrich_failures_total{repo,source}`, where `source` is the
closed set `issues`, `merged_count`, `merged_prs`, `queue_merged`,
`review_timings` and the repo label uses the same computed-once guard as
the other panel families, so the unauthenticated `/v1/panel` cannot grow
the exposition. The panel document also carries `enrichment_degraded:
true` when a lookup failed, so a JSON consumer can tell a section that
failed to load from one the window genuinely has no data for. The panel
keeps serving without the section, and an enrichment failure does not fail
the refresh or flip `/readyz`.
