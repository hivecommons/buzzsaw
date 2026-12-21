`queue run -forge forgejo|gitea`: the forge rate series now reach a scrape.
The Forgejo/Gitea adapter was the only restclient user that never read the
rate-limit headers, so `buzzsaw_queue_forge_rate_remaining` and
`buzzsaw_queue_forge_rate_reset_seconds` were absent on every Forgejo and
Gitea run (including Codeberg and self-hosted instances with rate limiting
enabled) and a spent shared token budget looked like a hung queue, surfacing
only as a bare 429 tick error. The adapter now reads the
`X-RateLimit-Remaining` and `X-RateLimit-Reset` headers off each response
and implements `forge.RateReporter`; the series stay omitted until a
response has carried the headers, so a host with rate limiting disabled
reports nothing rather than a zero budget.
