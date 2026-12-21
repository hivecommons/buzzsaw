`serve`: count disk cache write failures. A persistently failing disk-cache
write (an unwritable or full `--cache-dir` volume) was visible only as one
rate-limited error line per minute on stderr: existing entries kept hitting,
new keys missed and were never saved, and the entry and byte gauges kept
reporting the frozen old footprint, so an operator scraping `/metrics` could
not tell a broken cache from a healthy one serving a growing query window,
and every request silently became full GitHub API spend on the shared token.
Every failed `Save` is now counted as the label-free counter
`buzzsaw_cache_save_errors_total` (the counter is not rate-limited; only the
stderr line is), so the failure is scrapeable and alertable next to the
existing hit, miss, entry and byte series.
