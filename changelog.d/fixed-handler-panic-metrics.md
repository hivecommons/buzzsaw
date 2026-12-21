`serve`: a panic in an HTTP handler is now counted in `/metrics` as a 500
in `buzzsaw_http_requests_total` and logged with the panic value. net/http
recovers handler panics and drops the connection, so the request used to
reach no counter and no log line, and a crashing route looked healthy to
anything scraping metrics. The connection is still aborted as before.
