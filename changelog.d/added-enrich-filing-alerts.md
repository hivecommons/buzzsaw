The `buzzsaw.serve` alert group now ships `BuzzsawPanelEnrichFailures` and
`BuzzsawCapacityFilingErrors`, which fire when best-effort panel enrichment
lookups or capacity issue filing keep failing. Serve SLO objective 6
(`docs/slo.md`) already named both counters, but no rule keyed on them, so a
token without the needed scopes or a mistyped `BUZZSAW_HIVE_URL` left a
fresh panel serving without its scoreboard and issue links, and a failed
filing left a capacity shortfall unreported, with nobody paged. The runbook
(`runbooks/serve.md`) gains the matching sections.
