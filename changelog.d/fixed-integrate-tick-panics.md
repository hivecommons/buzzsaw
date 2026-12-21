`queue run -integrate`: a panic in the integration lane's tick no longer
kills the whole process. The lane loops already recovered panics per tick,
logged them with their stack and retried; the integration lane's goroutine
was left out of that guard, so one panic in its reconcile path (start, build,
check, blame or the orphan sweep) crashed every lane mid-flight and took the
`-metrics-addr` endpoint down with it, with only the Go runtime's raw stderr
dump as a trace. The integration loop now recovers each panic the same way,
logs it at error level with its stack through the leveled logger, and retries
at the next poll. Recovered panics are counted in
`buzzsaw_queue_integrate_tick_panics_total`, separate from
`buzzsaw_queue_integrate_tick_errors_total`, so a scrape can tell a
reconcile-path bug from a failing forge. The lane's in-flight temp refs are
still only cleaned at the next run's start, as before.
