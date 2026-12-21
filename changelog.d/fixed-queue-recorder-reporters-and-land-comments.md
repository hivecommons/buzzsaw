`queue run`: the forge rate-budget and retry series now reach the
`-metrics-addr` exposition in real runs. Every live wiring wraps the adapter
in the event recorder, which hid the adapter's optional reporters, so
`buzzsaw_queue_forge_rate_remaining`, `buzzsaw_queue_forge_rate_reset_seconds`
and the not-found retry counters were never emitted; the queue now looks
through the recorder to find them. Separately, a failed "Merged by buzzsaw
queue" comment was silently discarded, leaving a closed PR with no
explanation and no trace. It is now counted in
`buzzsaw_queue_land_comment_errors_total` and recorded as a `comment` event
in the `-events` log, while the landing itself still stands.
