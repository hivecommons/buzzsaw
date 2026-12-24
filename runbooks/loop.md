# Runbook: buzzsaw loop failure modes

Alert rules for these failure modes ship in
[`deploy/buzzsaw-alerts.yaml`](../deploy/buzzsaw-alerts.yaml); each section
below quotes its rule's expression, so an operator without
prometheus-operator can paste it into their own stack. All series come from
the loop's `--metrics-addr` endpoint (port 9103 in
[`deploy/buzzsaw-loop.yaml`](../deploy/buzzsaw-loop.yaml)). The same endpoint
serves `GET /healthz`, the liveness probe: it answers 200 while the last
fully successful round is within three pacing intervals and 503 after, so a
stalled loop is restarted. The alerts are the part that tells a human why.
See [docs/loop.md](../docs/loop.md) for the loop and its metrics.

## BuzzsawLoopStale

```promql
buzzsaw_loop_last_round_success_seconds > 1620
```

**Symptom.** No round has collected and applied without error for 27
minutes. The gauge grows from process start, so a loop that never succeeds
also trips it.

**Diagnosis.** The 1620 second threshold is an estimate: three pacing
intervals at the default 9 minute `--interval`, the same bound `/healthz`
uses. Tune it if you set another interval. A pod that restarts every few
minutes (liveness failing) resets the gauge, so check restarts on the
Deployment too. Then:

- `buzzsaw_loop_rounds_total` still rising means rounds run but fail; read
  the stderr log for the error (revoked token, forge outage, rate budget).
- `buzzsaw_loop_rounds_total` flat means the round is hung.
- `buzzsaw_loop_review_gate_errors_total` rising alone does not stall the
  loop; it only means branch updates are not held.

**Remediation.** Fix the named cause (rotate the `buzzsaw-loop-github`
token, wait out an outage or rate reset). A hung round is cleared by the
liveness restart, or `kubectl rollout restart deploy/buzzsaw-loop`.

## BuzzsawLoopKilled

```promql
buzzsaw_loop_killed == 1
```

**Symptom.** The kill switch was set at the last round and the loop writes
nothing.

**Diagnosis.** The switch is `BUZZSAW_LOOP_DISABLE=1`, the file named by
`BUZZSAW_LOOP_KILL_FILE`, or the unstick kill switch. Check the pod env and
whether the file exists on the mounted volume.

**Remediation.** If unplanned, find who set it and why before clearing.
To resume, unset the variable or remove the file; the next round clears the
gauge with no restart. If the pause is deliberate, silence the alert.

## BuzzsawLoopActionFailures

```promql
sum by (action) (increase(buzzsaw_loop_action_failures_total[30m])) > 0
```

**Symptom.** Applied actions of the labelled kind (`admit`, `readmit`,
`rerun-failed`, `update-branch`, `comment`, `park`) failed in the last 30
minutes, for 30 minutes running.

**Diagnosis.** Each failure is in the round report and the stderr log with
the PR and the error. Common causes: a token lacking write scope for that
action, a protected branch refusing `update-branch`, or a forge outage. If
every action fails, expect `BuzzsawLoopStale` as well.
`buzzsaw_loop_action_warnings_total` counts side-effect failures on actions
that did apply.

**Remediation.** Fix the permission or wait out the outage; failed actions
are retried on later rounds. No restart needed.

## BuzzsawLoopStateFreshStart

```promql
buzzsaw_loop_state_fresh_start == 1 and buzzsaw_process_uptime_seconds < 86400
```

**Symptom.** The loop started from a missing guard state file. Re-admit
budgets, comment and action dedupe, and the ledger were reset, so PRs may
be re-admitted past their budget and diagnosis comments repeated. The
`and` clause limits the alert to the first day, since the gauge stays 1 for
the whole run.

**Diagnosis.** On a first run this is expected. Otherwise the state file is
not on a persistent volume: check that `--cache-dir` (or `--state`) points
at the PVC mount and that the claim is bound.

**Remediation.** Fix the volume so later restarts keep state. Watch
re-admitted and commented PRs for duplicates until the budgets refill.
