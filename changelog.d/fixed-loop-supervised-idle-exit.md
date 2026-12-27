`loop --apply --watch` with `--metrics-addr` now keeps watching when nothing
is planned. It used to exit 0, so the shipped `deploy/buzzsaw-loop.yaml`
Deployment restarted it over and over on an idle repository: `/metrics` was
down between restarts, the loop counters reset each time and
`BuzzsawLoopStale` had no series to fire on. Without `--metrics-addr` the run
still ends when nothing more is planned.
