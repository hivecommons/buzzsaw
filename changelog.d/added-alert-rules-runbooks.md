Buzzsaw now ships alert rules and runbooks for the failure modes its metrics
already expose. The repository documented many failure-signal series
(`buzzsaw_cache_save_errors_total`, `buzzsaw_history_write_errors_total`,
`buzzsaw_github_rate_remaining`, sustained `/readyz` 503s, queue tick errors)
and one design doc even said "alert on" a stuck queue's gauge, but an operator
scraping `/metrics` had nothing that paged them and no document to follow when
a signal fired. `deploy/buzzsaw-alerts.yaml` adds a PrometheusRule with a
small, bounded set of rules for the serve and queue failure modes (sustained
`/readyz` 503, a spent GitHub rate budget with a distant reset, failing cache
and history store writes, queue tick errors, a queue with no successful tick
for 30 minutes, and a lane holding PRs while landing none for 6 hours), and
`runbooks/serve.md` with `runbooks/queue.md` add a runbook entry per alert
covering symptom, diagnosis and remediation, with the same expressions quoted
for operators without prometheus-operator. No existing metric or probe
changed.
