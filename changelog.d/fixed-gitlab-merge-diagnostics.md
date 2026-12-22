`queue run -forge gitlab`: the adapter's merge retries and mergeability
polls are no longer silent. The GitLab adapter ran with no diagnostics hook,
so a tick could stall for about 30 seconds per merge request (twice that
when a rebase settles) while GitLab computed mergeability, with no log line
and no counter, and an operator could not tell a slow host from a broken
queue until the error surfaced as a generic `tick failed`. The adapter now
takes the queue's diagnostics log: one line per refused merge retry round,
one when a poll budget is spent, and one at the start of a long throttle
wait. Its retries reach `/metrics` through the existing
`buzzsaw_queue_forge_not_found_retries_total` and
`buzzsaw_queue_forge_not_found_exhausted_total` families (their help text
now names the GitLab phenomena alongside the Forgejo ones). An HTTP 429 with
`Retry-After` is waited out (bounded at 15 minutes) instead of failing the
tick and retrying at the `-poll` interval against a host that asked the
queue to back off.
