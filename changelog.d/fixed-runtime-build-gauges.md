`/metrics`: every exposition (`serve`, `queue run`, `queue shadow`,
`loop --watch`, `unstick --loop`) now carries Go runtime and build gauges:
`buzzsaw_go_goroutines`, `buzzsaw_go_heap_alloc_bytes` (both measured at
scrape), `buzzsaw_process_uptime_seconds` and `buzzsaw_build_info{version}`,
so goroutine or heap growth and the serving build are visible in a scrape.
