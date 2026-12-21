The `-events` audit log's rotation now fails loudly instead of silently.
Rotation bounds the log for `queue run`, `queue shadow` and the `loop` and
`unstick` watch governors, but both of its failure paths returned without a
signal: a failed rename and a failed fresh-file open were retried on every
write past the cap with no log line and no counter, and prune likewise
ignored delete and list errors. When rotation persistently failed (for
example the directory is not writable while the event file itself is, so
`openEvents` succeeds but every rename fails) the current file grew without
bound past `-events-rotate-bytes` (default 512 MiB) with zero operator
signal, and when prune could not delete, rotated files accumulated past
`-events-rotate-keep`. Writing still continues in the old file, so the audit
trail never loses its writer, but the failure is now visible the way every
neighbouring failure path is: the exposition carries
`buzzsaw_events_rotate_failures_total` (label-free, one event log per
process), counting every failed rotation, prune and prune listing, and the
first failure is logged to stderr at error severity, at most once a minute,
the same rate limit the recorder's event write failure lines use.
