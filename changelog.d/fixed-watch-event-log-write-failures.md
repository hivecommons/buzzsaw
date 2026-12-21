`loop`/`unstick`: watch event log write failures are no longer silent. The
`--events` history behind `buzzsaw loop --watch` and `buzzsaw unstick --loop`
discarded every write failure, so when the events file became unwritable
mid-run (disk full, volume unmounted, quota hit) the mutating run kept going
while its durable history silently stopped: no log line, no metric, and
`rounds_total` kept counting healthy rounds next to a dead audit trail. Each
failed write is now counted in the prefixed `event_log_errors_total` family
on `/metrics` and reported to stderr through the leveled logger, the first
failure at once and then at most one a minute, the same rate limit and shape
the merge queue's event log uses. Events are also marshalled and written one
per line instead of through a json.Encoder, which keeps the first write error
and returns it from every later Encode, so one transient failure no longer
ends the history for the rest of the run: once the volume returns, later
events are written again.
