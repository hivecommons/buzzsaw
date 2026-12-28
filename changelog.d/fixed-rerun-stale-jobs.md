A re-run workflow run is no longer reported with the jobs of its first attempt.
The jobs cache was keyed by run id, which a re-run keeps, so job conclusions and
timings stayed stale in memory and in the cache directory. Later attempts now
have their own entries and are fetched once each; first-attempt entries already
on disk are still used.
