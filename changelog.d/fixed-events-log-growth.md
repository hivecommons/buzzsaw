`queue run` and `queue shadow`: the `-events` audit log no longer grows
without bound. The file is rotated to `<file>-<timestamp>` when a write would
pass `-events-max-bytes` (default 512 MiB, 0 disables) and the newest
`-events-keep` rotated files (default 5) are kept, so a run on a size-limited
volume no longer fills it and silently loses its audit trail. `queue report`
still reads the current path; feed it a rotated file by hand to see older
history. The exposition also gains `buzzsaw_queue_events_total` and
`buzzsaw_queue_event_log_bytes_total`, so the log's growth rate is visible
from a scrape and an operator can size the volume.
