`serve`: history store write failures are no longer silent. Every panel
refresh records its stats into the per-repo history store on the cache
volume, and that series is what the dashboard trend renders; when the write
failed (volume full or read-only, lost permissions after a restart), the
panel just lost its history section with no log line and no metric, so a
dashboard showing "no history" was indistinguishable from a fresh deploy.
History write failures (stat records, throttle samples, backfills) are now
logged once per refresh as `history write failed repo=<repo>: <err>` and
counted in `/metrics` as `buzzsaw_history_write_errors_total{repo}`,
emitted only for repos that have computed at least once (the same guard the
other panel families use, so the unauthenticated `/v1/panel` cannot grow
the exposition). When `history.Open` discards an existing store file it
cannot read or parse, or one holding data at a wrong version, it now logs
one line naming the file and cause, so a crash that corrupts the store no
longer deletes the whole retained trend with no signal. The panel itself
keeps serving without its history series, and a history failure does not
fail the refresh or flip `/readyz`.
