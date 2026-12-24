The queue process now serves `GET /healthz` on its `-metrics-addr` listener,
next to `/metrics`. The endpoint answers 200 while every lane (and with
`-integrate` the integration lane) completes a successful reconcile tick at
least once every 3 poll intervals, and 503 once the longest stretch without
one passes that bound, so a queue that fails every tick (a revoked token, a
forge outage) or a hung loop gives an orchestrator's probe something to act
on. Before this, the queue's only HTTP surface was opt-in `/metrics`, and
tick panics are recovered by design precisely so they do not kill the
process, so a pod whose queue had been failing for hours still passed any
check that only connected to it. The bound scales with `-poll`, so a healthy
idle queue never trips it. Set `-metrics-addr` for any supervised queue run,
since the probe target exists only on that listener; `/metrics` keeps
answering while the probe fails, because that is where the diagnosis lives.
The reference Deployment (`deploy/buzzsaw-queue.yaml`) wires a
`livenessProbe` to it.
