Every `/metrics` exposition now carries the Go runtime and build gauges the
process never exposed: `buzzsaw_go_goroutines`,
`buzzsaw_go_heap_alloc_bytes`, `buzzsaw_process_uptime_seconds` and
`buzzsaw_build_info{version}` (the value is always 1; the single version
label is a closed one-value set taken from the build version), all measured
at exposition. The family is emitted by one shared helper called from the
serve handler and from the `-metrics-addr` endpoint that `queue run`,
`queue shadow`, `loop --watch` and `unstick --loop` serve, so every
exposition carries the same series, and all of them are label-free or carry
that one fixed label, so scrape cardinality does not grow. This closes two
operational blind spots: `buzzsaw serve` runs the panel cache under a 512Mi
memory cap with single-flight refresh goroutines, and a leak showed up only
as an OOM kill because nothing in a scrape showed goroutine or heap growth
beforehand; and deployments serve `sha-<short>` image tags where only
`buzzsaw version` knew the running build, so after a restart a scrape could
not tell which build was serving, exactly when panel history series restart
and can be mistaken for a fresh deployment.
