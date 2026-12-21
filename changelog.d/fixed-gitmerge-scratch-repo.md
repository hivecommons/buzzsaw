`queue run -git-merge` no longer leaves its scratch bare repository behind.
The temporary repository it creates is now logged once when created, removed
on shutdown, and its size is exposed on `-metrics-addr` as the label-free
gauge `buzzsaw_gitmerge_scratch_bytes`, so unbounded growth (the repository
runs with `gc.auto 0`) shows up in a scrape. A repository supplied with an
operator `GitDir` is measured but never deleted.
