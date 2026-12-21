`loop` and `unstick`: the mutating watch loops are observable. `buzzsaw
loop --apply --watch` is the long-running governor: with the default interval
and round cap one invocation can run for hours, and its only signal was the
per-round JSON report on stdout plus one stderr line per failed side effect,
so an operator could not tell a productive run from a stalled or thrashing
one without parsing and diffing stdout. `buzzsaw loop` and `buzzsaw unstick
--loop` gain the two signals the merge queue already has, reusing its
machinery: `--metrics-addr ADDR` serves a Prometheus exposition at `/metrics`
(the same retried listener the queue uses) with `rounds_total`,
`actions_applied_total{action}`, `action_failures_total{action}` and
`action_warnings_total{action}` (the label set is the closed action list,
stated once so scrapes stay stable), `review_gate_errors_total` (loop only:
unstick reads no gate), a kill-switch gauge and
`last_round_success_seconds`, which grows from start until a round collects
and applies without error, the liveness signal the process never had; and
`--events FILE` appends the history as JSON lines in the queue's event
schema, one `round` event per round and one `action` event per apply result,
so the governor's history survives the process the way the queue's does.
