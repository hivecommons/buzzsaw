`queue run -integrate`: the integration lane no longer leaks state across
restarts and its counters are now scrapeable. A restart while an integration
build was in flight left its `buzzsaw/integrate/<runid>-<n>` branch behind
for good (and on Forgejo and Gitea a scratch pull request with it), because
only the in-memory build was ever deleted. The first tick now deletes every
branch under the integration prefix from earlier runs on forges that can list
branches. The lane's counters are exposed at `-metrics-addr` as
`buzzsaw_queue_integrate_integrations_total`, `_builds_total`,
`_conflicts_total`, `_failures_total` and `_orphans_removed_total`, so a lane
that is landing tips can be told apart from one whose builds all go red. A
failed delete of the branch after a CI trigger error is no longer discarded:
it is logged and counted in `buzzsaw_queue_integrate_cleanup_errors_total`,
and the trigger error still propagates.
