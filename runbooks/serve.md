# Runbook: buzzsaw serve failure modes

Alert rules for these failure modes ship in
[`deploy/buzzsaw-alerts.yaml`](../deploy/buzzsaw-alerts.yaml); each section
below quotes its rule's expression, so an operator without
prometheus-operator can paste it into their own stack. All series come from
the serve `/metrics` endpoint.

## BuzzsawReadyzFailing

```promql
sum(increase(buzzsaw_http_requests_total{route="GET /readyz",code="503"}[10m])) > 0
```

**Symptom.** `GET /readyz` answers 503 for more than 10 minutes: every
counted panel is stale or failing to refresh. The Kubernetes readiness probe
fails with the same answer, so the pod leaves the Service's endpoints and
`HIVE_BUZZSAW_URL` consumers see connection errors instead of panels.

**Diagnosis.** `/readyz` fails from cache state only, once every counted
panel is stale or failing. Counted panels are the `serve --repo` repos when
set (they refresh from startup, are never evicted and are exported before
their first successful refresh), otherwise every panel that has computed at
least once. Read the refresh picture from `/metrics`:

- `buzzsaw_panel_state{repo}` (0 warming, 1 fresh, 2 stale) and
  `buzzsaw_panel_last_success_seconds{repo}` name which repos are stale.
- `buzzsaw_panel_refresh_errors_total{repo}` counts failed refreshes.
- `buzzsaw_github_rate_remaining` near zero points at a spent rate budget
  (see [BuzzsawGitHubRateExhausted](#buzzsawgithubrateexhausted)); an absent
  series means the budget was never observed, not that it is spent.
- The request log lines (`level=ERROR ... status=503`) and the refresh error
  log lines name the failure cause; `kubectl -n <hive-namespace> logs
  deploy/buzzsaw` shows them.

**Remediation.** Fix the named cause: a revoked or expired token means
recreating the `buzzsaw-github` secret and restarting the Deployment; a spent
rate budget means waiting out the reset (the gauge
`buzzsaw_github_rate_reset_seconds` names it) or moving the serve instance to
a less-shared token. Panels recover on the next refresh
(`BUZZSAW_PANEL_REFRESH`, default 10m); readiness follows without a restart.

**Scraping caveat.** While the pod is unready a Prometheus scraping through
the Service loses the target, so this alert holds only when the pods are
scraped directly (see the header comment in
[`deploy/buzzsaw-alerts.yaml`](../deploy/buzzsaw-alerts.yaml)). The kubelet's
readiness probes keep the 503 counter growing either way, because they hit
the pod, not the Service.

## BuzzsawPanelStale

```promql
buzzsaw_panel_state == 2
```

**Symptom.** The labelled repo's panel has been stale or failing to refresh
for more than 15 minutes (longer than one default refresh interval). Its
`/v1/panel` consumers see old data, or an empty warming panel if it never
computed. Other repos may be healthy, so `/readyz` can stay 200.

**Diagnosis.** The panel's `last_error` (`/v1/panel?repo=OWNER/REPO`) and the
`panel refresh failed` log lines name the cause;
`buzzsaw_panel_refresh_errors_total{repo}` shows whether refreshes are still
failing. A flat counter with an old `buzzsaw_panel_last_success_seconds`
means refreshes are too slow for the interval. No
`buzzsaw_panel_last_success_seconds` series for the repo means it has not
computed since startup: check the `--repo` spelling and the token's access to
it.

**Remediation.** Fix the named cause; a spent rate budget is covered under
[BuzzsawGitHubRateExhausted](#buzzsawgithubrateexhausted). For slow
refreshes, lower `BUZZSAW_JOB_BUDGET`, serve fewer repos from one instance or
lengthen `BUZZSAW_PANEL_REFRESH`. The alert clears on the next successful
refresh without a restart.

## BuzzsawGitHubRateExhausted

```promql
(buzzsaw_github_rate_remaining < 100
  and buzzsaw_github_rate_reset_seconds > 600)
or
(buzzsaw_queue_forge_rate_remaining < 100
  and buzzsaw_queue_forge_rate_reset_seconds > 600)
```

**Symptom.** The shared GitHub core rate budget is at or below the rate floor
(`BUZZSAW_RATE_FLOOR`, default 100) for more than 10 minutes with the reset
more than 10 minutes away. Every API call waits for the reset, so panels go
stale and the queue's ticks stall without an error.

**Diagnosis.** The two gauges are measured from response headers and omitted
until a response has carried the rate-limit headers: an absent series means
the budget has not been observed, not that it is spent. A wait longer than 30
seconds logs one line naming the wait and the reset time, so a grep for
`rate` on the log confirms the stall. The second pair of series is
the queue's own budget (a different process and token when `-app-id` is
used), which is why the rule covers both.

**Remediation.** Wait out the reset when it is close; the
`_reset_seconds` gauge names it. Reduce the budget's spend: lower
`BUZZSAW_JOB_BUDGET` (default 300 job fetches per refresh) or serve fewer
repos from one instance. For a budget shared with other automation, move
buzzsaw to its own token. Do not raise the rate floor to make the alert
quieter; the floor protects the budget.

## BuzzsawCacheSaveErrors

```promql
increase(buzzsaw_cache_save_errors_total[30m]) > 0
```

**Symptom.** Disk cache writes have been failing for more than 15 minutes.
Served panels keep working but every request pays a fresh computation, so
latency rises and the rate budget spends faster.

**Diagnosis.** The counter is label-free and counts every failed write; the
log line is rate-limited to one per minute and names the directory
(`--cache-dir`, `/cache` in
[`deploy/buzzsaw-serve.yaml`](../deploy/buzzsaw-serve.yaml)). Check the
volume: the manifest provisions the cache as a `PersistentVolumeClaim`
(`buzzsaw-cache`, 1Gi, ReadWriteOnce) writable through the pod's `fsGroup`,
and the cache itself caps entries at `BUZZSAW_DIR_CACHE_MAX` (default 4096),
so sustained errors mean the volume is full, read-only or lost its `fsGroup`
permissions, not that the entry cap was hit.

**Remediation.** Free or repair the volume. On the shipped manifest the cache
survives pod replacement on the `buzzsaw-cache` claim, including the history
store that lives under `<cache-dir>/history/`; the Deployment's `Recreate`
strategy trades a short outage on rollout for that survival. An operator who
swapped the volume for an `emptyDir` (the manifest's commented alternative)
loses the cache with the pod instead: restarting the pod clears it. If trend
continuity matters, keep the persistent volume (see
[BuzzsawHistoryWriteErrors](#buzzsawhistorywriteerrors)).
Cache contents are disposable; history is not.

## BuzzsawHistoryWriteErrors

```promql
sum by (repo) (increase(buzzsaw_history_write_errors_total[30m])) > 0
```

**Symptom.** Trend-store writes for the labelled repo have been failing for
more than 15 minutes. Its panels serve without the history section, so the
dashboard loses the trend lines.

**Diagnosis.** The store is `<cache-dir>/history/<repo>@<branch>.json`; a
failed write (full or read-only volume) is logged once per refresh and
counted here. A store file discarded at startup because it cannot be read or
parsed is logged once; that loss is visible in the log, not in this counter.

**Remediation.** Free or repair the volume, as for
[BuzzsawCacheSaveErrors](#buzzsawcachesaveerrors). On restart the store
backfills from merged PRs and run data (a 24h window value per hour), so a
short outage costs the buckets in between, not the whole trend; queue and
review stats are backfilled only where derivable. The shipped manifest keeps
the cache dir on the `buzzsaw-cache` claim so the trend survives pod
replacement; on an `emptyDir` volume every pod deletion instead wipes the
store, and the next refresh re-backfills it over the whole retention span
(`BUZZSAW_HISTORY_RETENTION`, default 7d) spending GitHub rate budget.
Throttle samples recorded live are not derivable from GitHub data, so a wipe
loses them permanently.

## BuzzsawServe5xx

```promql
sum by (route) (
  (last_over_time(buzzsaw_http_requests_total{code=~"5..",route!="GET /readyz"}[10m])
    unless present_over_time(buzzsaw_http_requests_total{code=~"5..",route!="GET /readyz"}[10m] offset 10m))
  or increase(buzzsaw_http_requests_total{code=~"5..",route!="GET /readyz"}[10m])
) > 0
```

**Symptom.** A route other than `/readyz` answered 5xx at least once in the
last 10 minutes, held for 5 minutes. The `route` label names the endpoint,
and the hive's consumers (`HIVE_BUZZSAW_URL`) get an error response instead
of a panel or report. `/readyz` is excluded because its 503 is deliberate
and covered by [BuzzsawReadyzFailing](#buzzsawreadyzfailing).

The first 5xx for a route and status code creates a counter at 1. The rule
checks for a series that appeared in the last 10 minutes and was absent
in the preceding 10 minutes. For an existing series, `increase` catches
new errors and lets the alert clear when the counter stays flat.

**Diagnosis.** Run `kubectl -n <hive-namespace> logs deploy/buzzsaw` and
look for `level=ERROR` and `msg=request`. Match the alert's `route` to the
log's `method` and `path`. Each line also gives the `repo`, `status` and
`duration`. Two shapes to tell apart:

- A `status=502` with an `error` field is a failed computation the handler
  reported through `fail`: the cause names the GitHub error (a spent rate
  budget, a revoked token, a vanished repository). On `/v1/unstick`,
  `/v1/loop`, `/v1/measure` and `/v1/diagnose` a cold or TTL-expired request
  waits on GitHub by design, so a forge outage or a rate wait turns into 502s
  here; check `buzzsaw_github_rate_remaining` (see
  [BuzzsawGitHubRateExhausted](#buzzsawgithubrateexhausted)).
- A `status=500` with a `panic` field is a handler panic the instrument
  middleware recovered, recorded as a 500 and re-panicked, so net/http still
  aborted the connection. The field carries the panic value. Look below the
  request line for `http: panic serving` and the stack trace. Note the route
  and the panic value before restarting.

**Remediation.** Fix the named cause; a spent rate budget follows
[BuzzsawGitHubRateExhausted](#buzzsawgithubrateexhausted) and a stale-panel
cause follows [BuzzsawPanelStale](#buzzsawpanelstale). The counter needs no
restart to clear: the alert resolves once no new 5xx lands in the window.
For a `panic` line, capture the log (the stack trace and the panic value)
and file it against the repository, because no remediation on the deployment
side removes a handler bug.

## BuzzsawPanelEnrichFailures

```promql
sum by (repo, source) (
  (last_over_time(buzzsaw_panel_enrich_failures_total[30m])
    unless present_over_time(buzzsaw_panel_enrich_failures_total[30m] offset 30m))
  or increase(buzzsaw_panel_enrich_failures_total[30m])
) > 0
```

**Symptom.** A best-effort enrichment lookup for the labelled repo has been
failing for more than 15 minutes. The panel stays fresh
(`buzzsaw_panel_state` is 1), so [BuzzsawPanelStale](#buzzsawpanelstale) and
[BuzzsawReadyzFailing](#buzzsawreadyzfailing) stay green, but it serves
without the data the `source` label names: `issues` (issue links),
`merged_prs` (the scoreboard), `merged_count` (merge coverage),
`queue_merged` (queue-merge marking) or `review_timings`.

A series appears only once a lookup has failed, so the first failure creates
a counter at 1. The rule checks for a series that appeared in the last 30
minutes and was absent in the preceding 30 minutes; for an existing series,
`increase` catches new failures and lets the alert clear when the counter
stays flat.

**Diagnosis.** Run `kubectl -n <hive-namespace> logs deploy/buzzsaw` and
look for the warning lines that name the failed lookup and its error. The
usual causes are a fine-grained token without the scopes the source needs, a
mistyped `BUZZSAW_HIVE_URL`, or a spent rate budget (see
[BuzzsawGitHubRateExhausted](#buzzsawgithubrateexhausted)).

**Remediation.** Fix the named cause: grant the token the missing scopes or
correct `BUZZSAW_HIVE_URL`, then restart the deployment to pick up the
change. The counter needs no reset; the alert resolves once no new failure
lands in the window.

## BuzzsawCapacityFilingErrors

```promql
sum by (repo) (increase(buzzsaw_capacity_filing_errors_total[30m])) > 0
```

**Symptom.** Filing a capacity issue for the labelled repo has failed
repeatedly for more than 15 minutes. Each failed attempt (open, comment,
recover, or no token) leaves a capacity shortfall unreported on the forge,
and the filing failure is itself the loss of the reporting channel, so
nothing else notices.

**Diagnosis.** Run `kubectl -n <hive-namespace> logs deploy/buzzsaw` and
look for the capacity filing error lines, which name the step that failed.
Check that a token is configured, that it may create and comment on issues
in the repo, and that the rate budget is not spent (see
[BuzzsawGitHubRateExhausted](#buzzsawgithubrateexhausted)).

**Remediation.** Fix the named cause, then confirm the counter stops
growing. Until it does, read the capacity figures from the panel directly,
because no issue will report a shortfall.
