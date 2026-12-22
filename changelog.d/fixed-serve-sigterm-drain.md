A rollout no longer aborts in-flight serve requests. The API contract lets a
request run up to 9 minutes (`requestTimeout`, which every `/v1` handler runs
under and which the memoized `/v1/unstick` and `/v1/loop` computations are
documented to need), but the SIGTERM shutdown path gave in-flight requests
only 10 seconds: the drain context given to `Shutdown` was built from
`readTimeout`, so every image rollout, node drain or eviction severed any
request still in flight and `serve` exited on `context.DeadlineExceeded`. The
drain budget is now `requestTimeout` plus a one-minute margin for writing the
response (10 minutes), `deploy/buzzsaw-serve.yaml` sets
`terminationGracePeriodSeconds: 600` to match, so the kubelet waits the drain
out instead of SIGKILLing at the 30-second default, and the command context
now also catches SIGTERM (Kubernetes never sends SIGINT), without which the
runtime's default action exited the process before the drain could run at
all. No probe, request timeout or alert changed.
