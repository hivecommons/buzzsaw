The `buzzsaw.queue` alert group now ships `BuzzsawQueueStuckAcrossRestarts`,
which fires when the time since the last successful queue tick has crossed
the `/healthz` bound (90 seconds, three times the default 30 second poll
interval; scale it with `-poll`) for at least ten 30 second samples inside
an hour. Under the shipped `deploy/buzzsaw-queue.yaml` liveness probe a
wedged queue restarts roughly every 3 minutes and the gauge resets at every
process start, so the existing `BuzzsawQueueStuck` (30 minutes without a
successful tick) could never fire; the new rule counts past-bound samples
instead of the gauge value, so the restart loop cannot hide the stall.
The `/metrics` exposition no longer waits for a running tick either: a tick
holds the queue's lock for its whole run, so a hung forge call or a rate wait
inside it could starve the scrape of samples; the snapshot is now served
from the last finished tick, with the tick health gauge recomputed without
the lock.
Closes hivecommons/buzzsaw#393.
