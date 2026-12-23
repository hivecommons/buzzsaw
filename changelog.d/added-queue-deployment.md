The merge queue write path now has a deployment artifact:
`deploy/buzzsaw-queue.yaml` runs `buzzsaw queue run` as a supervised
single-replica Deployment, so an operator applying what `deploy/` ships gets
the merge queue, not only the read-only serve panel. The manifest carries the
production wiring the flags already supported but no deployment guidance
named: the forge token as a secret (write access, separate from the panel's
read token), the GitHub App key file as a secret mount with `-app-id` and
`-app-key-file`, the CI trigger secret for the webhook and tekton
`-trigger` kinds, `-metrics-addr` on a port the queue alert rules in
`deploy/buzzsaw-alerts.yaml` already match, and the `-events` audit trail on
a PersistentVolumeClaim bounded by the existing `-events-rotate-bytes` and
`-events-rotate-keep` flags (512 MiB times 2 kept files, so a 2Gi claim).
`restartPolicy: Always` answers how a run that never exits on its own
(`-duration 0`) is supervised: the queue is stateless, a replaced pod's next
tick rebuilds from forge state. The same manifest runs the read-only
`queue shadow` variant first, so the wiring can be soaked without mutating
the repository; `deploy/README.md` gained the setup, soak, metrics and
pause procedure for the queue alongside the serve release loop it already
documented.
