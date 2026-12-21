`serve`: a panic in a background panel refresh no longer crashes the whole
process. The refresh goroutine had no recover, so one repository whose data
tripped a panic took the dashboard down for every repository, left only a raw
stack dump on stderr, and could crash-loop the pod. The panic is now treated
as a failed refresh: the entry reads as failing (`last_error`, stale
`buzzsaw_panel_state`, `/readyz`), an error-level `panel refresh panicked`
line names the repo and phase with the stack, and it is counted in
`buzzsaw_panel_refresh_errors_total{repo}` and the new label-free
`buzzsaw_panel_refresh_panics_total`. The refresh ticker is guarded the same
way and restarts on the next `/v1/panel` request.
