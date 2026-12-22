`loop` and `unstick`: the watch governors have a health endpoint. `buzzsaw
loop --apply --watch` and `buzzsaw unstick --apply --loop` can run for hours,
and their only HTTP surface was Prometheus `/metrics`, served only when the
operator passed the opt-in `--metrics-addr`. A run whose rounds fail or hang
every time left the process alive, so any liveness check that merely connected
passed while nothing was being governed. The `--metrics-addr` listener now
also serves `GET /healthz`: 200 while the last fully successful round is
within three pacing intervals of `--interval` (so a healthy idle cycle never
trips it) and 503 with a one-line reason once that is older, the same signal
`last_round_success_seconds` exposes, on a path an orchestrator can point a
probe at without scraping metrics. The queue's listener is unchanged (its
probe is tracked separately). The docs now say to pass `--metrics-addr` on
any supervised watch run so the probe target always exists.
