A review gate the `queue run` queue could not read now says why it failed
open. Every tick with `-hive-url` reads the gate before batching, and a read
failure (a 401 or 403 from a bad dashboard token, the hive being down, a
timeout) deliberately fails open so a broken review source never stalls the
queue, but the only signal was the `buzzsaw_queue_review_gate_errors_total`
counter: the error itself was discarded, so an operator watching a queue
silently merge unreviewed PRs overnight saw a rising number with nothing in
the leveled stderr log, nothing in the `-events` audit log and no gate status
on the per-minute `stats` event, and telling a revoked token from hive
downtime required attaching a debugger. The failure is now visible the way
the neighbouring failure paths are: the first failure is logged to stderr at
error severity, at most once a minute (the same rate limit the event log
write failure lines use), naming the variant and the error; the event log
records a `gate` event (ok false, the error) with each reported failure;
`queue report` folds them into a new "Gate errors" column; and the
per-minute `stats` event carries `gate_errors`. The counter still counts
every failed tick, and the loop command's own gate logging is unchanged.
