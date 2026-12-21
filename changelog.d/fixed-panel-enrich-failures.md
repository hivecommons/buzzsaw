`serve`: dropped panel enrichment lookups are no longer silent. Every
best-effort enrichment in the panel build path discarded its error, so a
degraded panel was indistinguishable from a data-poor one: a fine-grained
token without issues read scope, a repo with issues disabled, or a mistyped
`BUZZSAW_HIVE_URL` silently dropped the linked issues, the scoreboard and
merge coverage, the queue-merge marking, or the review timings on every
refresh, with no log line and no metric. Each failure is now logged once per
refresh as `panel enrichment failed repo=<repo> source=<source>: <err>` and
counted in `/metrics` as `buzzsaw_panel_enrich_failures_total{repo,source}`,
with the source label a closed set (`issues`, `merged_prs`, `queue_merged`,
`merged_count`, `review_timings`) and the repo label guarded by the same
computed-once rule as the other panel families, so the unauthenticated
`/v1/panel` cannot grow the exposition. The panel keeps serving without the
failed enrichment, and an enrichment failure does not fail the refresh or
flip `/readyz`.
