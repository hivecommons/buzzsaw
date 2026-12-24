The queue and loop manifests no longer crash-loop as shipped. Both pinned
`sha-12bdfad`, an image older than the `loop` command and the queue's
event-rotation and metrics flags. All three manifests under `deploy/` now
pin `sha-105b2f2`, a test fails when their pins differ, and
`deploy/README.md` covers upgrading and rolling back the loop. If you set
your own repo in a manifest's args, keep that edit when you re-apply.
