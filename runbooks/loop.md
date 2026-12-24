# Runbook: buzzsaw loop failure modes

The alert rule for this failure mode ships in
[`deploy/buzzsaw-alerts.yaml`](../deploy/buzzsaw-alerts.yaml); the section
below quotes its expression, so an operator without prometheus-operator can
paste it into their own stack. The series come from the loop's
`--metrics-addr` endpoint (see [`docs/loop.md`](../docs/loop.md),
Observability).

## BuzzsawLoopStale

```promql
buzzsaw_loop_last_round_success_seconds > 3600
```

**Symptom.** No watch round has collected and applied without error for an
hour. The loop is not governing its repository: no admits, re-admits, reruns,
branch updates or comments land, though the process may still be up.

**Diagnosis.** The gauge grows from process start until a round succeeds, so
a freshly restarted loop that keeps failing climbs again from zero. In order:

- `buzzsaw_loop_rounds_total` not moving means the round itself hangs; the
  process is wedged on a call. Growing means rounds complete but fail.
- `buzzsaw_loop_action_failures_total{action}` growing names the failing
  action; `buzzsaw_loop_review_gate_errors_total` growing means the review
  gate cannot be read.
- `buzzsaw_loop_killed` at 1 means the kill switch is engaged
  (`BUZZSAW_LOOP_DISABLE`, the file named by `BUZZSAW_LOOP_KILL_FILE`, or the
  unstick kill switch). Rounds are then expected to stop applying; clear the
  switch if it was not deliberate.
- `buzzsaw_loop_state_fresh_start` at 1 means the guard state was lost on a
  restart; check that the state volume is mounted at `/state`.
- The stderr log lines and `kubectl -n <hive-namespace> logs
  deploy/buzzsaw-loop` name the error: a revoked or expired token, a spent
  rate budget or a forge outage are the usual causes.

The 3600 second threshold is an estimate (about 7 pacing intervals at the
default 9 minutes); tune it to the `--interval` your run uses. `GET /healthz`
on the same endpoint already answers 503 once the last success is older than
three intervals, so the shipped liveness probe restarts a hung or failing
loop within minutes. The probe acts, the alert explains: this alert paging
means restarts did not clear the cause.

**Remediation.** Fix the named cause: recreate the `buzzsaw-loop-github`
secret and restart the Deployment for a bad token, wait out the reset for a
spent rate budget, free or grow the state volume if writes fail. Do not
delete the state claim to clear a failure: it holds the re-admit budgets and
action dedupe. The next successful round resets the gauge without a restart.
