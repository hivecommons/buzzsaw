`serve`: `/metrics` now reports per-route traffic and latency. The
`buzzsaw_http_requests_total` counter gains a `route` label keyed on the
registered mux pattern (a fixed set: the `/v1` endpoints plus `/healthz`,
`/readyz`, `/metrics` and `/openapi.json`), never the raw path, so
cardinality stays bounded even though the `/v1` endpoints are
unauthenticated; requests that match no pattern (404 or 405) are counted
under `route="unmatched"`. A new summary-style family,
`buzzsaw_http_request_duration_seconds`, accumulates a count and sum of the
request duration per route, which is enough to derive the average latency
and the total time spent per endpoint. The endpoints differ enormously in
cost (`/v1/size` is local, while `/v1/measure`, `/v1/diagnose` and
`/v1/panel` walk the forge and can run for minutes), so an operator scraping
`/metrics` can now tell which endpoint is receiving traffic and how slow its
successful responses are. Queries that selected
`buzzsaw_http_requests_total` by `code` alone keep working with
`sum by (code)`.
