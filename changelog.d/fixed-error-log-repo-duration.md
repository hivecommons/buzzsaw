`serve`: the request log line for responses with status >= 300 now includes
the target repository and the elapsed duration, for example
`GET "/v1/panel" repo="o/r" status=502 duration=1.2s`. A 502 that failed fast
on a GitHub error can now be told apart from one that used the full request
timeout, and a failing request can be traced to the repo it was computing.
The repo value is quoted and is empty on routes that take no repo.
