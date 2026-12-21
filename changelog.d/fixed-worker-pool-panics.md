`serve`: a panic on one of the worker-pool goroutines inside the panel
computation (review evidence, run jobs, pending jobs, PR files, merged PR
lookups) no longer crashes the whole process. `recover` is per-goroutine, so
the refresh goroutine's guard never saw these workers: one repository whose
data tripped a panic still took the dashboard down for every repository,
with only a raw stack dump, nothing in the counters and no `/readyz`
degradation. Each worker now converts the panic into its pool's ordinary
error path, so the refresh fails like any other (`last_error`, stale
`buzzsaw_panel_refresh_errors_total{repo}`, `/readyz`) while the panic is
counted in the label-free `buzzsaw_panel_refresh_panics_total` and logged at
error level with its stack. `queue` lane and shadow loops recover a panicking
tick the same way, logging it and retrying, so one bad lane can no longer
take down the process and the `-metrics-addr` endpoint with it.
