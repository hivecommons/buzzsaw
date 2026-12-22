A CI dispatch that failed was indistinguishable from a forge outage and read
as build progress. The merge queue now counts every failed CI trigger in
`buzzsaw_queue_trigger_errors_total` (and
`buzzsaw_queue_integrate_trigger_errors_total` on the integration lane)
instead of folding it into `tick_errors_total`, and `builds_total` counts a
batch only once its dispatch started a build, so a batch whose CI was never
triggered no longer inflates it and build outcome rates stay meaningful while
the trigger is broken (a misconfigured workflow file, a flaky EventListener).
The GitHub Actions and Tekton triggers also quote a bounded prefix (300
bytes) of the error response body in the tick's error log, so the host's
reason (a workflow that does not declare `workflow_dispatch`, a missing
input, an unknown ref) is visible instead of only the status line; each
credential the adapter sent is redacted first, because a misbehaving endpoint
can echo what it was given. The GitLab trigger keeps dropping the body: its
host can quote the private token in prose.
