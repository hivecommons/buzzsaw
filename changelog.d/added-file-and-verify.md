Added `buzzsaw file` and `buzzsaw verify` to close the recommendation loop:
`file` creates or updates deduplicated GitHub issues for `diagnose`
recommendations using the `<!-- buzzsaw:id=bz-... -->` marker (reopening a
closed issue whose recommendation fires again, on github.com or the source's
GitHub Enterprise `--api-url`), and `verify` re-measures runner minutes per
head after a fix merges, reporting `insufficient data` until both the after
and baseline windows hold the minimum heads and noting when the after window
fell back to the default window instead of the merge time.
