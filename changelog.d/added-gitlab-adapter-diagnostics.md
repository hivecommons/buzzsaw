`queue run -forge gitlab`: the adapter's silent waits are now visible. The
GitLab adapter was the only forge that ran with no diagnostics hook: it
retried refused merges and polled GitLab's asynchronous mergeability check
with no log line and no counter, so a tick could stall for about 30 seconds
per merge request (twice that when a rebase settles) with nothing to tell
"GitLab is slow to compute mergeability" from "the queue is broken" until the
generic `tick failed` line finally appeared. The adapter now takes the
operational log the GitHub and Forgejo adapters already receive: one line per
refused-merge retry round and one when a mergeability poll budget is spent.
It also implements `forge.RetryReporter`, so a GitLab queue's exposition
carries the `forge_not_found_retries_total` (refused merges retried) and
`forge_not_found_exhausted_total` (poll budgets spent) families the Forgejo
queue already had; their help text now names both forges' meanings. A GitLab
429 is no longer retried against the host's backoff demand: the adapter reads
`Retry-After`, waits it out with one log line (bounded at one minute, so a
nonsensical header cannot stall the queue), and only then sends the next
request.
