Buzzsaw now ships alert rules and a runbook for the loop deployment. The
loop is the only component that writes to the forge, yet a stalled loop only
showed up as a restart loop and nobody was paged. `deploy/buzzsaw-alerts.yaml`
adds `BuzzsawLoopStale` (no successful round for 20 minutes, held for 5, under
the 27 minute `/healthz` liveness bound so the restart cannot pre-empt it),
`BuzzsawLoopActionFailures` and `BuzzsawLoopStateFreshStart`, each with a
runbook link, and `runbooks/loop.md` documents symptom, diagnosis and
remediation per alert, plus the kill switch crash loop, which has no alert
because the loop exits instead of exposing the gauge. A test checks every alert's runbook anchor resolves.
No existing metric, probe or rule changed.
