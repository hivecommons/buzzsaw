Buzzsaw now ships alert rules and a runbook for the loop deployment. The
loop is the only component that writes to the forge, yet a stalled loop only
showed up as a restart loop and nobody was paged. `deploy/buzzsaw-alerts.yaml`
adds `BuzzsawLoopStale` (no successful round for 27 minutes, an estimate of
three default pacing intervals), `BuzzsawLoopKilled`,
`BuzzsawLoopActionFailures` and `BuzzsawLoopStateFreshStart`, each with a
runbook link, and `runbooks/loop.md` documents symptom, diagnosis and
remediation per alert. A test checks every alert's runbook anchor resolves.
No existing metric, probe or rule changed.
