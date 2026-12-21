`serve`: bound the on-disk cache and make it report. The disk cache behind
every endpoint (`--cache-dir`) was the one cache in the service with neither
a bound nor a metric: it wrote one JSON file per completed run, closed PR,
PR file list and unstick check result, never removed anything, and `Save`
swallowed every failure, so an unwritable cache directory silently converted
each request into full GitHub API spend on the shared token. The cache now
holds at most `BUZZSAW_DIR_CACHE_MAX` entries per directory (default 4096),
evicting the oldest by file modification time, and only ever touches files
with its own name shape, so unrelated files sharing the directory (the loop
state) are left alone. `/metrics` gains a cache family:
`buzzsaw_cache_hits_total` and `buzzsaw_cache_misses_total` per surface (a
closed label set: `jobs`, `pr`, `files`, `run`, `unstick_checks`), and the
label-free gauges `buzzsaw_cache_entries` and `buzzsaw_cache_bytes` measured
from the directories in use, so an operator scraping `/metrics` can answer
whether the cache is working and whether the volume is filling up.
Persistent `Save` failures are now logged, rate-limited to one line per
minute. `deploy/buzzsaw-serve.yaml` also sets `sizeLimit: 1Gi` on the cache
`emptyDir` so the volume cannot consume node disk without limit.
