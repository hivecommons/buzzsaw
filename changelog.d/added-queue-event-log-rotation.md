`queue run` and `queue shadow`: the `-events` audit log is now bounded and
reports its growth. The log is opened append-only and a long-lived run writes
one event per admit, build, result, land, eject, cancel and conflict plus a
stats line per lane every minute, so on a busy or multi-lane queue it grew
without bound for weeks: an operator could not see the growth rate from a
scrape, and a run against a size-limited volume eventually hit write
failures, after which the audit trail stopped silently and `queue report`
degraded with it. The exposition now carries
`buzzsaw_queue_events_total` and `buzzsaw_queue_event_log_bytes_total`
(measured) per lane, next to the existing error counter, so the growth rate
is one scrape away and the volume can be sized for it. The file itself
rotates on a size cap: `-events-rotate-bytes` (default 512 MiB, 0 disables)
renames the current file to `FILE-TIMESTAMP` and continues in a fresh file,
keeping `-events-rotate-keep` old files (default 2, oldest deleted beyond
that). `queue report` keeps reading the current file, and a rotated file can
be fed to it by hand; a rotation that fails leaves writing in the old file,
so the audit trail never loses its writer. The `loop` and `unstick` event
histories rotate at the same defaults.
