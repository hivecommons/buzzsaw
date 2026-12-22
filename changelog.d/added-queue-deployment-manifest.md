Buzzsaw now ships a deployment artifact for the merge queue write path.
`deploy/` had a manifest only for `buzzsaw serve`, the read-only panel, so an
operator who applied what the repository shipped got a dashboard but no merge
queue, and nothing documented how `buzzsaw queue run` is supervised in
production: where the write token or GitHub App key comes from, how the CI
trigger secret is supplied, or where the `-events` audit log lives, whose
rotation flags only help when the file outlives the process.
`deploy/buzzsaw-queue.yaml` adds a Deployment for the queue carrying the
wiring the serve manifest already has (non-root, read-only root filesystem,
dropped capabilities, resource limits) plus the queue's own: the forge token
as a secret, an optional App key mount (`-app-id` with `-app-key-file`),
`-metrics-addr` on a scrapeable port, and `-events` on a bounded volume with
explicit rotation sized under the volume cap. The README Deploy section links
it and states the supervision contract: the queue is stateless, exposes no
probe endpoints, and is supervised by the restart policy plus the existing
alert rules. The read-only `queue shadow` variant runs from the same manifest
by swapping the args.
