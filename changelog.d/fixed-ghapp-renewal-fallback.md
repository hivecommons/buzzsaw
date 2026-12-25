`queue`: a failed early token renewal no longer discards a still-valid
installation token. `ghapp` starts renewing 10 minutes before the cached
token expires, and one transient failure on the mint endpoint inside that
window (a 5xx or a network timeout) was returned as an error even though
the cached token was still valid for up to 10 minutes, failing the queue's
GitHub calls the margin exists to absorb. A non-credential renewal failure
now serves the cached token until it expires; the failure is still counted
in `buzzsaw_token_mints_total{result="error"}` and logged. A 401, 403 or
404 still wraps `ghapp.ErrCredential` and is returned as an error, as is
any failure once the cached token has expired.
