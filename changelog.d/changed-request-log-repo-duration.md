`serve`: the request log line now carries the `repo` query value (quoted)
and the measured request duration, for example
`GET "/v1/panel" repo="o/r" status=502 duration=8m59.912s`, so a 502 that
burned the full request timeout is told apart from one that failed fast on a
GitHub error, and a failing request names the repository it was computing.
Successful requests slower than 30 seconds are now logged too, so responses
served just under the timeout are visible.
