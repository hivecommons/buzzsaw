`queue run` and `queue shadow`: a merge notice that fails to post is no
longer silent. A queue landing is a fast-forward of the base branch, not a
PR merge, so the "Merged by buzzsaw queue in <sha>." comment is the only
trace the queue leaves on the pull request. When posting that one comment
failed (forge hiccup, permissions change, rate limit), the error was
discarded, the tick stayed green and no counter, log line or event recorded
it, so a PR could be merged with no explanation on it and nothing anywhere
to show why. The merge still stands, because a failed notice must never roll
back a landing, but the failure is now counted per lane in `/metrics` as
`buzzsaw_queue_land_comment_errors_total`, recorded in the event log as a
`comment` event with the outcome (ok false and the error for a lost one) and
folded by `queue report` into a "Comments lost" column, and one timestamped
stderr line names the variant, the PR and the error, matching the tick error
lines.
