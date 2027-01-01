Added `buzzsaw file` and `buzzsaw verify` to close the recommendation loop:
`file` creates or updates deduplicated GitHub issues for `diagnose`
recommendations using the `<!-- buzzsaw:id=bz-... -->` marker, and `verify`
re-measures runner minutes per head after a fix merges over at least 20 heads.
