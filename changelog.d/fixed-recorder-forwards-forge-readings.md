`queue run`: the forge rate and retry series reach a scrape. Every production
wiring wraps the adapter in the event recorder before handing it to the
queue, and the recorder's method set hid the adapter's optional
`RateReporter` and `RetryReporter` interfaces, so the probes in `Snapshot`
always failed and six adapter-wide families were dead series in every real
run: `buzzsaw_queue_forge_rate_remaining` and
`buzzsaw_queue_forge_rate_reset_seconds` (the visibility the #197 fix added
for the queue's primary stall mode, a spent GitHub rate limit silently
blocking API calls for up to 15 minutes) and the four
`forge_not_found_retries_total` / `forge_not_found_exhausted_total` /
`forge_unnumbered_pulls_total` / `forge_reused_pulls_total` retry counters
(Forgejo and Gitea 404-retry visibility). The readings existed in the
adapter but never reached the exposition; the tests passed because they
passed the fakes straight to the queue without the recorder. The recorder
now forwards both readings to the forge it wraps (zero retries, unknown
budget when the adapter reports none, so the rate series still stays omitted
until a response has carried the budget headers), and the shadow forge
forwards its source's budget the same way, so shadow runs report the GitHub
budget they spend.
