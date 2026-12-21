`serve`: capacity issue-filing failures are now counted in `/metrics` as
`buzzsaw_capacity_filing_errors_total{repo}`. A failed open, comment or
recover (forge error, or filing enabled with no token) was only logged and
shown as `last_error` in the panel JSON, so a shortfall that never reached
an issue could go unnoticed by anything scraping metrics. The series uses
the same computed-once repo guard as `buzzsaw_history_write_errors_total`,
so unauthenticated `/v1/panel` requests cannot grow the exposition.
