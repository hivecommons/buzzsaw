`queue`: make the GitHub App token path observable. Minting an installation
token had no signal, so a rotated App key or an uninstalled installation
looked identical to a GitHub outage and was retried forever. The queue's
`/metrics` gains `buzzsaw_token_mints_total` (label `result`, `ok` or
`error`) and the `buzzsaw_token_expiry_seconds` gauge (measured seconds until
the cached token expires, negative when none is cached). The first mint
failure and the first recovery after it are logged. A 401, 403 or 404 from
the installation endpoints now wraps the new `ghapp.ErrCredential`, so
callers can tell a permanent credential break from a transient failure.
