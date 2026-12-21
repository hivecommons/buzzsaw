The integration lane no longer leaks its temporary branches forever when the
process restarts mid-build, and its counters now reach `/metrics`. The
`buzzsaw/integrate/<runid>-<n>` branch of a build in flight lives only in
memory, so after a crash, OOM kill or redeploy nothing ever listed or deleted
it again (on Forgejo and Gitea each leaked ref could also be a leaked open
scratch pull request). The integrator now runs the same first-tick sweep the
queue runs, under its own prefix: refs from earlier runs are deleted and
counted in `buzzsaw_queue_integrate_orphans_removed_total`. The four counters
the lane already kept in memory (`integrations_total`, `builds_total`,
`conflicts_total`, `failures_total`) are now written by the exposition too, so
an operator scraping `-metrics-addr` during a partitioned run can tell an
integration lane landing lane tips from one that is dead but not erroring.
The rollback delete of a temp branch whose CI dispatch failed discarded its
error with `_ =` on both the queue and integrator build-start paths; a failed
delete is now counted in `buzzsaw_queue_cleanup_errors_total` (and the
`buzzsaw_queue_integrate_` counterpart) and named in the logged tick error,
while the trigger error still propagates, so a leaked branch is visible
instead of silent.
