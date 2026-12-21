`queue run` and `queue shadow`: event log write failures are no longer
silent. The event log (`-events`) is the mutating queue's only durable
record of what it did and the input to `queue report`; when the file became
unwritable mid-run (disk full, volume unmounted, operator log rotation),
every write error was discarded and the queue kept landing and ejecting PRs
while its audit trail silently stopped, so a later `queue report`
under-reported the run with no way to know the log had a hole in it. Event
write failures are now counted per lane in `/metrics` as
`buzzsaw_queue_event_log_errors_total`, next to `tick_errors_total` with the
lane label the exposition already applies, and the first failure is logged
to stderr, rate-limited to once a minute, naming the variant and the error,
so a full disk is visible even without scraping metrics.
