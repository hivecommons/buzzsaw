`loop`: a restart that loses the guard state file no longer resets the
guards silently. The documented production invocation
(`loop --apply --watch`) runs for hours, and its state file, the only thing
that makes re-admit budgets, comment and action dedupe and the ledger hold
across restarts, defaulted to the user cache directory: inside a container
that is container-local storage, so a pod restart gave every PR a fresh
re-admit budget, re-posted the same diagnosis comment on the same head,
repeated the same unstick action and lost the ledger, with nothing in the
logs to distinguish that from a first run. Three changes close the gap, all
wired to what already exists. A mutating run that starts from a missing
state file now logs one warning at start naming the path and reports
`buzzsaw_loop_state_fresh_start` 1 on `/metrics` for the rest of the run
(`LoadStateFresh` reports the missing file; `LoadState` is unchanged).
`docs/loop.md` states the state contract: the file must live on storage
that survives the process, via `--state`, `BUZZSAW_LOOP_STATE` or
`--cache-dir`, and names exactly what a lost file resets. And
`deploy/buzzsaw-loop.yaml` ships the supervised-run example the loop lacked:
a one-replica Deployment (`restartPolicy: Always`, `Recreate` strategy for
the ReadWriteOnce claim) with the `/healthz` liveness probe on
`--metrics-addr` and the state file and event log on a PersistentVolumeClaim,
mirroring the serve manifest's security context and resource limits, with
`fsGroup: 65532` (`fsGroupChangePolicy: OnRootMismatch`) so the nonroot image
can write the state file and event log to a root-owned volume, the same
pattern the serve and queue manifests use.
