The queue and the loop now page when their event log stops recording the
run: `BuzzsawQueueEventLogErrors` watches
`buzzsaw_queue_event_log_errors_total` and `BuzzsawLoopEventLogErrors`
watches `buzzsaw_loop_event_log_errors_total`, both warning rules in
`deploy/buzzsaw-alerts.yaml` with runbook sections in
`runbooks/queue.md` and `runbooks/loop.md`. Before, an unwritable events
volume (full, read-only, or its fsGroup permissions lost) kept every other
signal green: ticks and rounds succeed by design while the audit trail and
`queue report` silently lose the window, so the gap surfaced only in an
incident review.
