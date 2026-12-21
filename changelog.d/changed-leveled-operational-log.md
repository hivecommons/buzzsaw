Every command: the operational log is leveled. All log lines used to be
un-leveled stdlib `log` output, so in a serve deployment an operator (or a
log pipeline) could not tell an error line (panel refresh failed, event-log
write failed, metrics bind retrying) from lifecycle noise, could not route
or alert on severity, and could not raise verbosity when diagnosing without
editing code. Every operational logger now writes `log/slog` text lines to
stderr: same `key=value` style, plus a severity. Failures (refresh, listen,
tick, event-log and merge-notice writes, history and cache writes) are
`level=ERROR`, degraded-but-serving states (slow computes, rate-limit waits,
retried responses, 4xx request lines) are `level=WARN`, lifecycle is
`level=INFO`. The new `BUZZSAW_LOG_LEVEL` environment variable (`debug`,
`info` the default, `warn`, `error`) sets the verbosity; `debug` also logs
one line per served request in `serve`, which was the main ask when
diagnosing a slow endpoint. In `serve`, request lines are now structured
(`msg=request method=... path=... repo=... status=... duration=...`) instead
of one preformatted string, so fields survive any log shipper's parsing; a
scraper of the old `GET "/v1/panel" ... status=...` shape must switch to the
new fields. The existing log injection points (`Client.Logf`,
`capacity.Manager.Log`, `obs.ErrLog`, loop `Config.Log`) keep their
signatures and wrap the leveled logger, so embedders see no API change
beyond the loop's `Config.Log`, which is now the same
`func(format string, args ...any)` shape the other injection points already
use.
