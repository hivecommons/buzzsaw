The new `BuzzsawQueueTickPanics` alert fires when a queue lane's tick panics
and is recovered. Such a panic kept every other queue signal green, so an
intermittent lane bug paged nobody; `runbooks/queue.md` now says how to
read the stack and report it.
