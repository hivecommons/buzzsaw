`queue run` with `-hive-url`: a review gate that could not be read (missing or
invalid dashboard token, hive down, a per-page timeout) made the queue fail
open, and the only signal was the `buzzsaw_queue_review_gate_errors_total`
counter rising; the cause was discarded, so an operator watching a queue
silently merge unreviewed PRs overnight could not tell a revoked token from
hive downtime from slowness without attaching a debugger. The read error is
now reported the same way tick errors are: one leveled stderr line at warn
severity naming the lane and the cause ("review gate unreadable, queue failed
open"), rate-limited to the first failure of a run and then at most one per
minute, and one `gate` event with ok false and the cause in the `-events`
audit log, which `queue report` folds into a new "Gate fail-open" column next
to "Comments lost". The counter stays the alerting signal; no new metric
family was added. The fail-open contract itself is unchanged: a broken review
source still never stalls the queue.
