`buzzsaw serve` and the `--metrics-addr` listener of `queue`, `loop --watch`
and `unstick --loop` now close a keep-alive connection that stays idle for
two minutes. Before this change neither server set an idle timeout, and Go's
header timeout only starts once the next request begins, so any caller that
could reach the unauthenticated API could send one cheap request and then
hold the connection's file descriptor and goroutine forever. Enough of them
exhausted the process's descriptors and took the API, the readiness probe
and the panel refreshes down together, without moving
`buzzsaw_http_requests_total`. Two minutes is well above the scrape and
dashboard polling intervals, so legitimate clients keep their connections.
