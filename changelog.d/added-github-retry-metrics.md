`serve`: the GitHub client's retries are now counted in `/metrics`. Every
serve path funnels through the GitHub adapter, whose client silently retried
transport errors and 5xx responses up to five times with exponential backoff:
during a GitHub 5xx storm or a network partition each request burned up to
about 15 seconds of invisible backoff, `/metrics` showed nothing until
requests crossed the slow-request log threshold or surfaced as 502s, and an
operator could not tell "upstream degraded and retrying" (transient,
self-healing) from "healthy but idle". The exposition gains two label-free
counters next to the rate-budget series,
`buzzsaw_github_transport_retries_total` (connection failures, timeouts) and
`buzzsaw_github_upstream_retries_total` (5xx responses), omitted until a
retry has happened so an absent series means "never retried", matching the
serve convention the rate-budget gauges set. Each retried attempt is also
logged at debug verbosity through the leveled operational log, naming the
path, the failure and the backoff, so `BUZZSAW_LOG_LEVEL=debug` shows the
degradation as it happens. Rate-limit waits count as neither: the budget
series already covers them. This mirrors the retry signal `queue run` gained
from `forge.RetryReporter`.
