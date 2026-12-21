`serve`: the request log line for a failed request now carries the cause the
handler reported, for example
`GET "/v1/measure" repo="o/r" status=502 duration=1.2s error="github: 403 rate limit spent"`,
so a 502 from a spent rate limit, a revoked token or a vanished repository is
diagnosed from the log alone. Before, the cause was written only into the
response body, which is gone the moment the caller's client disconnects.
The error text comes from the GitHub adapter or from parameter validation and
is quoted onto one bounded field; the cause of a 400 validation rejection is
logged the same way.
