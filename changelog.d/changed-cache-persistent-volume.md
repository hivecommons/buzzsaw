`serve`: keep the panel history and dir cache on a persistent volume. The
shipped Deployment stored `/cache` on an `emptyDir`, which survives
container restarts but is wiped on pod deletion, and every image rollout,
node drain or eviction creates a new pod. Each wipe lost the trend series
under `/cache/history` and the Actions dir cache; the next panel refresh
then re-backfilled the trend over the whole retention span
(`BUZZSAW_HISTORY_RETENTION`, default 7d) of merged PRs and runs from
GitHub, spending rate budget the `/readyz` probe depends on, and throttle
samples recorded live, which the backfill cannot re-derive, were lost
permanently. `deploy/buzzsaw-serve.yaml` now provisions a
`PersistentVolumeClaim` (`buzzsaw-cache`, 1Gi, ReadWriteOnce, keeping the
old `sizeLimit` bound as the claim's request) for `/cache`, sets the
Deployment strategy to `Recreate` so the ReadWriteOnce volume never blocks
a rollout on Multi-Attach, and adds `fsGroup: 65532` with
`fsGroupChangePolicy: OnRootMismatch` so the non-root process can write the
root-owned mount without paying a recursive chown of the cached files on
every pod start. Operators in a namespace without dynamic provisioning can
swap the volume back to the commented `emptyDir` alternative; the manifest
header names that tradeoff.
