Buzzsaw now alerts when its supervised loop stops completing rounds. The loop
exposed `buzzsaw_loop_last_round_success_seconds` and a `/healthz` probe, but
the shipped alert rules covered only serve and queue, so a loop whose
restarts did not clear a revoked token or a spent rate budget paged nobody.
`deploy/buzzsaw-alerts.yaml` adds `BuzzsawLoopStale` (no successful round for
an hour) and `runbooks/loop.md` gives its symptom, diagnosis and remediation.
No existing metric, probe or rule changed.
