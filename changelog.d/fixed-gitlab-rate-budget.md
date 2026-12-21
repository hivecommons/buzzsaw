`queue run -forge gitlab`: the forge rate series now reach a scrape. GitLab
was the only forge adapter that reported nothing to the queue exposition, so
`buzzsaw_queue_forge_rate_remaining` and
`buzzsaw_queue_forge_rate_reset_seconds` were absent on every GitLab run and
a spent API budget looked like a hung queue. The adapter now reads the
`RateLimit-Remaining` and `RateLimit-Reset` headers off each response and
implements `RateReporter`; the series stay omitted until a response has
carried the headers.
