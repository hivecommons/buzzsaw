`deploy/buzzsaw-queue.yaml` and `deploy/buzzsaw-loop.yaml` now carry a
`readinessProbe` on `/healthz`, so `kubectl rollout status` reports success
only after the first successful reconcile tick (queue) or round (loop)
instead of as soon as the container is Running. `deploy/README.md`'s Verify
section gains queue and loop checks (`buzzsaw_build_info`,
`buzzsaw_queue_last_tick_success_seconds`,
`buzzsaw_loop_last_round_success_seconds`).
