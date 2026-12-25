# Buzzsaw v0.5.0 release notes

The theme of this release is operability: deployment manifests, health probes,
metrics, alert rules and runbooks, and failures that are now reported instead of
silently dropped.

## Added

- Buzzsaw now ships alert rules and runbooks for the failure modes its metrics
  already expose. The repository documented many failure-signal series
  (`buzzsaw_cache_save_errors_total`, `buzzsaw_history_write_errors_total`,
  `buzzsaw_github_rate_remaining`, sustained `/readyz` 503s, queue tick errors)
  and one design doc even said "alert on" a stuck queue's gauge, but an operator
  scraping `/metrics` had nothing that paged them and no document to follow when
  a signal fired. `deploy/buzzsaw-alerts.yaml` adds a PrometheusRule with a
  small, bounded set of rules for the serve and queue failure modes (sustained
  `/readyz` 503, a spent GitHub rate budget with a distant reset, failing cache
  and history store writes, queue tick errors, a queue with no successful tick
  for 30 minutes, and a lane holding PRs while landing none for 6 hours), and
  `runbooks/serve.md` with `runbooks/queue.md` add a runbook entry per alert
  covering symptom, diagnosis and remediation, with the same expressions quoted
  for operators without prometheus-operator. No existing metric or probe
  changed.
- Tests now cover the capacity detector state file: missing, corrupt and
  unreadable loads, and failed atomic saves.
- Dependabot now also monitors the `gomod` ecosystem. `.github/dependabot.yml`
    previously watched only `github-actions` and `docker`, so an advisory
    against a Go dependency (for example `gopkg.in/yaml.v3`, which parses
    configuration and webhook payloads) raised no alert and opened no automated
    update PR. The new weekly `gomod` entry matches the existing schedules and
    closes that gap.
- The deploy manifest is now validated in CI. `deploy/buzzsaw-serve.yaml`
  pins the served image by hand (`sha-<short>` from the `publish-image` job), but
  no check ever looked at it: a pull request that broke the deployment
  artifact, an invalid manifest, or a pin to
  a tag that was never published, passed every check and only failed later at
  `kubectl apply` or as an `ImagePullBackOff` on rollout (the pin to
  `sha-e3e6378`, whose image build had failed, shipped exactly this way). The
  `ci` workflow gains a `deploy-manifest` job that validates the manifest
  against the Kubernetes schemas with kubeconform, resolves the pinned tag
  against the ghcr registry API, and verifies the pinned short sha is a
  commit reachable from `main`. No manifest content changed.
- `queue`: make the GitHub App token path observable. Minting an installation
  token had no signal, so a rotated App key or an uninstalled installation
  looked identical to a GitHub outage and was retried forever. The queue's
  `/metrics` gains `buzzsaw_token_mints_total` (label `result`, `ok` or
  `error`) and the `buzzsaw_token_expiry_seconds` gauge (measured seconds until
  the cached token expires, negative when none is cached). The first mint
  failure and the first recovery after it are logged. A 401, 403 or 404 from
  the installation endpoints now wraps the new `ghapp.ErrCredential`, so
  callers can tell a permanent credential break from a transient failure.
- `serve`: the GitHub client's retries are now counted in `/metrics`. Every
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
- `queue run -forge gitlab`: the adapter's silent waits are now visible. The
  GitLab adapter was the only forge that ran with no diagnostics hook: it
  retried refused merges and polled GitLab's asynchronous mergeability check
  with no log line and no counter, so a tick could stall for about 30 seconds
  per merge request (twice that when a rebase settles) with nothing to tell
  "GitLab is slow to compute mergeability" from "the queue is broken" until the
  generic `tick failed` line finally appeared. The adapter now takes the
  operational log the GitHub and Forgejo adapters already receive: one line per
  refused-merge retry round and one when a mergeability poll budget is spent.
  It also implements `forge.RetryReporter`, so a GitLab queue's exposition
  carries the `forge_not_found_retries_total` (refused merges retried) and
  `forge_not_found_exhausted_total` (poll budgets spent) families the Forgejo
  queue already had; their help text now names both forges' meanings. A GitLab
  429 is no longer retried against the host's backoff demand: the adapter reads
  `Retry-After`, waits it out with one log line (bounded at one minute, so a
  nonsensical header cannot stall the queue), and only then sends the next
  request.
- Published images now ship with verification safeguards. Image publishing
  built the binary and pushed to ghcr with plain `docker build` and
  `docker push`, so an operator deploying `ghcr.io/hivecommons/buzzsaw` could
  verify neither that the image was built from the claimed source revision nor
  its known-CVE status at publication time. Publishing (now the
  `publish-image` job in `ci.yml`) builds with
  `docker buildx build --provenance=mode=max --sbom=true`, so every `sha-<short>`
  and `v*` tag carries provenance and SBOM attestations an operator can inspect
  with `docker buildx imagetools inspect`, and it scans the pushed image with a
  digest-pinned trivy, failing the job when the image has a fixable
  critical CVE. The current published image scans clean (measured, trivy
  0.77.0), so the new gate does not change today's publish outcome.
- Buzzsaw now ships alert rules and a runbook for the loop deployment. The
  loop is the only component that writes to the forge, yet a stalled loop only
  showed up as a restart loop and nobody was paged. `deploy/buzzsaw-alerts.yaml`
  adds `BuzzsawLoopStale` (no successful round for 20 minutes, held for 5, under
  the 27 minute `/healthz` liveness bound so the restart cannot pre-empt it),
  `BuzzsawLoopActionFailures` and `BuzzsawLoopStateFreshStart`, each with a
  runbook link, and `runbooks/loop.md` documents symptom, diagnosis and
  remediation per alert, plus the kill switch crash loop, which has no alert
  because the loop exits instead of exposing the gauge. A test checks every
  alert's runbook anchor resolves. No existing metric, probe or rule changed.
- The PR title convention now names the emoji for each category (✨ feature,
  🐛 bug fix, 📖 docs, 📝 proposal, ⚠️ breaking, 🌱 other) in a table in
  `CONTRIBUTING.md`, referenced from `AGENTS.md` and the pull request
  template. The `hive` profile's title-fix proposal lists the emojis hive's
  `PR Type` gate accepts (a leading 📝 fails it), and the `default` profile
  defers to the target repository's convention, so a contributor can pick
  an emoji the check accepts instead of guessing.
- The merge queue write path now has a deployment artifact:
  `deploy/buzzsaw-queue.yaml` runs `buzzsaw queue run` as a supervised
  single-replica Deployment, so an operator applying what `deploy/` ships gets
  the merge queue, not only the read-only serve panel. The manifest carries the
  production wiring the flags already supported but no deployment guidance
  named: the forge token as a secret (write access, separate from the panel's
  read token), the GitHub App key file as a secret mount with `-app-id` and
  `-app-key-file`, the CI trigger secret for the webhook and tekton
  `-trigger` kinds, `-metrics-addr` on a port the queue alert rules in
  `deploy/buzzsaw-alerts.yaml` already match, and the `-events` audit trail on
  a PersistentVolumeClaim bounded by the existing `-events-rotate-bytes` and
  `-events-rotate-keep` flags (512 MiB times 2 kept files, so a 2Gi claim).
  `restartPolicy: Always` answers how a run that never exits on its own
  (`-duration 0`) is supervised: the queue is stateless, a replaced pod's next
  tick rebuilds from forge state. The same manifest runs the read-only
  `queue shadow` variant first, so the wiring can be soaked without mutating
  the repository; `deploy/README.md` gained the setup, soak, metrics and
  pause procedure for the queue alongside the serve release loop it already
  documented.
- `queue run` and `queue shadow`: the `-events` audit log is now bounded and
  reports its growth. The log is opened append-only and a long-lived run writes
  one event per admit, build, result, land, eject, cancel and conflict plus a
  stats line per lane every minute, so on a busy or multi-lane queue it grew
  without bound for weeks: an operator could not see the growth rate from a
  scrape, and a run against a size-limited volume eventually hit write
  failures, after which the audit trail stopped silently and `queue report`
  degraded with it. The exposition now carries
  `buzzsaw_queue_events_total` and `buzzsaw_queue_event_log_bytes_total`
  (measured) per lane, next to the existing error counter, so the growth rate
  is one scrape away and the volume can be sized for it. The file itself
  rotates on a size cap: `-events-rotate-bytes` (default 512 MiB, 0 disables)
  renames the current file to `FILE-TIMESTAMP` and continues in a fresh file,
  keeping `-events-rotate-keep` old files (default 2, oldest deleted beyond
  that). `queue report` keeps reading the current file, and a rotated file can
  be fed to it by hand; a rotation that fails leaves writing in the old file,
  so the audit trail never loses its writer. The `loop` and `unstick` event
  histories rotate at the same defaults.
- The queue process now serves `GET /healthz` on its `-metrics-addr` listener,
  next to `/metrics`. The endpoint answers 200 while every lane (and with
  `-integrate` the integration lane) completes a successful reconcile tick at
  least once every 3 poll intervals, and 503 once the longest stretch without
  one passes that bound, so a queue that fails every tick (a revoked token, a
  forge outage) or a hung loop gives an orchestrator's probe something to act
  on. Before this, the queue's only HTTP surface was opt-in `/metrics`, and
  tick panics are recovered by design precisely so they do not kill the
  process, so a pod whose queue had been failing for hours still passed any
  check that only connected to it. The bound scales with `-poll`, so a healthy
  idle queue never trips it. Set `-metrics-addr` for any supervised queue run,
  since the probe target exists only on that listener; `/metrics` keeps
  answering while the probe fails, because that is where the diagnosis lives.
  The reference Deployment (`deploy/buzzsaw-queue.yaml`) wires a
  `livenessProbe` to it.
- `queue run`: the GitHub rate budget is observable. The queue spends a shared
  token budget (a human token, or the App installation budget with `-app-id`),
  and a spent limit was its primary stall mode: `waitRateLimit` silently blocks
  inside every API call for up to 15 minutes, so the queue looked idle or hung
  with only `buzzsaw_queue_last_tick_success_seconds` creeping up, and an
  operator could not distinguish "rate-limited until reset at T" from "forge is
  down" without hand-checking the token. The adapter already parsed the budget
  off every response and threw it away. The `-metrics-addr` exposition now
  carries two label-free gauges, `buzzsaw_queue_forge_rate_remaining` and
  `buzzsaw_queue_forge_rate_reset_seconds` (omitted until a response has
  carried the rate-limit headers, so an absent series means "never observed",
  not "budget spent", matching the serve convention from `buzzsaw_github_rate_*`),
  and a wait longer than 30 seconds logs one line naming the wait duration and
  the reset time, so a stall announces itself instead of only delaying ticks.
- Releases: changelog fragments now have an assembly step, and `v*` tags cut
  a GitHub release. `make changelog VERSION=vX.Y.Z` folds every
  `changelog.d/` fragment into `docs/release-notes-vX.Y.md` (grouped into
  Added, Changed and Fixed sections; a patch release gets its own
  `docs/release-notes-vX.Y.Z.md`) and deletes the fragments it consumed,
  so the notes an operator reads between releases can no longer rot unseen in
  the fragment directory. `make lint` now fails when a fragment is misnamed,
  empty, or still present from before the latest `v*` tag, which keeps
  unconsumed notes visible in CI instead of silent. Pushing a `v*` tag now
  also creates the GitHub release for it: the body is the checked-in notes
  file when the release PR landed before the tag, and otherwise the same
  assembly run on the fragments in the tag, and the job fails when neither
  exists. The procedure is documented in `docs/release.md`.
- Every `/metrics` exposition now carries the Go runtime and build gauges the
  process never exposed: `buzzsaw_go_goroutines`,
  `buzzsaw_go_heap_alloc_bytes`, `buzzsaw_process_uptime_seconds` and
  `buzzsaw_build_info{version}` (the value is always 1; the single version
  label is a closed one-value set taken from the build version), all measured
  at exposition. The family is emitted by one shared helper called from the
  serve handler and from the `-metrics-addr` endpoint that `queue run`,
  `queue shadow`, `loop --watch` and `unstick --loop` serve, so every
  exposition carries the same series, and all of them are label-free or carry
  that one fixed label, so scrape cardinality does not grow. This closes two
  operational blind spots: `buzzsaw serve` runs the panel cache under a 512Mi
  memory cap with single-flight refresh goroutines, and a leak showed up only
  as an OOM kill because nothing in a scrape showed goroutine or heap growth
  beforehand; and deployments serve `sha-<short>` image tags where only
  `buzzsaw version` knew the running build, so after a restart a scrape could
  not tell which build was serving, exactly when panel history series restart
  and can be mistaken for a fresh deployment.
- `serve`: ship a scrape path for the deployed `/metrics` exposition. The
  serve manifest deployed a pod with a rich metrics endpoint and no way for a
  collector to find it: no `prometheus.io` annotations, no ServiceMonitor and
  no documented collection path, so every failure-signal series the README
  documents was emitted into the void unless the target cluster happened to
  discover the pod by some other convention, and the shipped alert rules had
  nothing evaluating them. The pod template in `deploy/buzzsaw-serve.yaml`
  now carries the standard `prometheus.io/scrape`, `prometheus.io/port` and
  `prometheus.io/path: /metrics` annotations, so annotation-based Prometheus
  discovery and most cluster collectors scrape the endpoint with no extra
  setup, hitting the pod directly (what `BuzzsawReadyzFailing` needs to hold
  through an outage). A test in `internal/server` pins the annotation port to
  the manifest's own `http` container port so the two cannot drift, and the
  README Deploy section names the mechanism and the ServiceMonitor
  alternative for Prometheus Operator clusters.
- `loop` and `unstick`: a round that could not read every PR says so. When the
  API call budget, the rate floor or a failed read left PRs unexamined, the round
  still succeeded and `/healthz` stayed green, with the cause visible only in
  the report on stdout, so a large backlog could be skipped round after round.
  Such a round now logs one `WARN` line with the count and the first cause, and
  `--metrics-addr` exposes `buzzsaw_loop_unread_prs` or
  `buzzsaw_unstick_unread_prs`.
- Tests now cover the unstick environment knobs: integer and duration parsing
  fallbacks, interval resolution order and the result cache lifetime.
- Unit tests now cover the unstick PR rule matcher (fork, bot, draft, label,
  author and mergeable-state rules, including which rule wins when several
  match), the changed-files rule and its glob matching, the ownership
  acknowledgement guard, and profile and rules-file resolution.
- `loop` and `unstick`: the watch governors have a health endpoint. `buzzsaw
  loop --apply --watch` and `buzzsaw unstick --apply --loop` can run for hours,
  and their only HTTP surface was Prometheus `/metrics`, served only when the
  operator passed the opt-in `--metrics-addr`. A run whose rounds fail or hang
  every time left the process alive, so any liveness check that merely connected
  passed while nothing was being governed. The `--metrics-addr` listener now
  also serves `GET /healthz`: 200 while the last fully successful round is
  within three pacing intervals of `--interval` (so a healthy idle cycle never
  trips it) and 503 with a one-line reason once that is older, the same signal
  `last_round_success_seconds` exposes, on a path an orchestrator can point a
  probe at without scraping metrics. The queue's listener gets its own
  `/healthz`, described above. The docs now say to pass `--metrics-addr` on
  any supervised watch run so the probe target always exists.

## Changed

- `serve`: keep the panel history and dir cache on a persistent volume. The
  shipped Deployment stored `/cache` on an `emptyDir`, which survives
  container restarts but is wiped on pod deletion, and every image rollout,
  node drain or eviction creates a new pod. Each wipe lost the trend series
  under `/cache/history` and the Actions dir cache; the next panel refresh
  then re-backfilled the trend over the whole retention span
  (`BUZZSAW_HISTORY_RETENTION`, default 7d) of merged PRs and runs from
  GitHub, spending rate budget the `/readyz` probe depends on, and throttle
  samples recorded live, which the backfill cannot re-derive, were lost
  permanently. `deploy/buzzsaw-serve.yaml` now provisions a
  `PersistentVolumeClaim` (`buzzsaw-cache`, 1Gi, ReadWriteOnce, keeping the
  old `sizeLimit` bound as the claim's request) for `/cache`, sets the
  Deployment strategy to `Recreate` so the ReadWriteOnce volume never blocks
  a rollout on Multi-Attach, and adds `fsGroup: 65532` with
  `fsGroupChangePolicy: OnRootMismatch` so the non-root process can write the
  root-owned mount without paying a recursive chown of the cached files on
  every pod start. Operators in a namespace without dynamic provisioning can
  swap the volume back to the commented `emptyDir` alternative; the manifest
  header names that tradeoff.
- `serve`: bound the on-disk cache and make it report. The disk cache behind
  every endpoint (`--cache-dir`) was the one cache in the service with neither
  a bound nor a metric: it wrote one JSON file per completed run, closed PR,
  PR file list and unstick check result, never removed anything, and `Save`
  swallowed every failure, so an unwritable cache directory silently converted
  each request into full GitHub API spend on the shared token. The cache now
  holds at most `BUZZSAW_DIR_CACHE_MAX` entries per directory (default 4096),
  evicting the oldest by file modification time, and only ever touches files
  with its own name shape, so unrelated files sharing the directory (the loop
  state) are left alone. `/metrics` gains a cache family:
  `buzzsaw_cache_hits_total` and `buzzsaw_cache_misses_total` per surface (a
  closed label set: `jobs`, `pr`, `files`, `run`, `unstick_checks`), and the
  label-free gauges `buzzsaw_cache_entries` and `buzzsaw_cache_bytes` measured
  from the directories in use, so an operator scraping `/metrics` can answer
  whether the cache is working and whether the volume is filling up.
  Persistent `Save` failures are now logged, rate-limited to one line per
  minute. `deploy/buzzsaw-serve.yaml` also sets `sizeLimit: 1Gi` on the cache
  `emptyDir` so the volume cannot consume node disk without limit (the volume
  has since become a claim of the same size, see the persistent volume entry
  above).
- `serve`: `/metrics` now reports per-route traffic and latency. The
  `buzzsaw_http_requests_total` counter gains a `route` label keyed on the
  registered mux pattern (a fixed set: the `/v1` endpoints plus `/healthz`,
  `/readyz`, `/metrics` and `/openapi.json`), never the raw path, so
  cardinality stays bounded even though the `/v1` endpoints are
  unauthenticated; requests that match no pattern (404 or 405) are counted
  under `route="unmatched"`. A new summary-style family,
  `buzzsaw_http_request_duration_seconds`, accumulates a count and sum of the
  request duration per route, which is enough to derive the average latency
  and the total time spent per endpoint. The endpoints differ enormously in
  cost (`/v1/size` is local, while `/v1/measure`, `/v1/diagnose` and
  `/v1/panel` walk the forge and can run for minutes), so an operator scraping
  `/metrics` can now tell which endpoint is receiving traffic and how slow its
  successful responses are. Queries that selected
  `buzzsaw_http_requests_total` by `code` alone keep working with
  `sum by (code)`.
- Every command: the operational log is leveled. All log lines used to be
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
- `loop`: a restart that loses the guard state file no longer resets the
  guards silently. The documented production invocation
  (`loop --apply --watch`) runs for hours, and its state file, the only thing
  that makes re-admit budgets, comment and action dedupe and the ledger hold
  across restarts, defaulted to the user cache directory: inside a container
  that is container-local storage, so a pod restart gave every PR a fresh
  re-admit budget, re-posted the same diagnosis comment on the same head,
  repeated the same unstick action and lost the ledger, with nothing in the
  logs to distinguish that from a first run. Three changes close the gap, all
  wired to what already exists. A mutating run that starts from a missing
  state file now logs one warning at start naming the path and reports
  `buzzsaw_loop_state_fresh_start` 1 on `/metrics` for the rest of the run
  (`LoadStateFresh` reports the missing file; `LoadState` is unchanged).
  `docs/loop.md` states the state contract: the file must live on storage
  that survives the process, via `--state`, `BUZZSAW_LOOP_STATE` or
  `--cache-dir`, and names exactly what a lost file resets. And
  `deploy/buzzsaw-loop.yaml` ships the supervised-run example the loop lacked:
  a one-replica Deployment (`restartPolicy: Always`, `Recreate` strategy for
  the ReadWriteOnce claim) with the `/healthz` liveness probe on
  `--metrics-addr` and the state file and event log on a PersistentVolumeClaim,
  mirroring the serve manifest's security context and resource limits, with
  `fsGroup: 65532` (`fsGroupChangePolicy: OnRootMismatch`) so the nonroot image
  can write the state file and event log to a root-owned volume, the same
  pattern the serve and queue manifests use.
- `loop` and `unstick`: the mutating watch loops are observable. `buzzsaw
  loop --apply --watch` is the long-running governor: with the default interval
  and round cap one invocation can run for hours, and its only signal was the
  per-round JSON report on stdout plus one stderr line per failed side effect,
  so an operator could not tell a productive run from a stalled or thrashing
  one without parsing and diffing stdout. `buzzsaw loop` and `buzzsaw unstick
  --loop` gain the two signals the merge queue already has, reusing its
  machinery: `--metrics-addr ADDR` serves a Prometheus exposition at `/metrics`
  (the same retried listener the queue uses) with `rounds_total`,
  `actions_applied_total{action}`, `action_failures_total{action}` and
  `action_warnings_total{action}` (the label set is the closed action list,
  stated once so scrapes stay stable), `review_gate_errors_total` (loop only:
  unstick reads no gate), a kill-switch gauge and
  `last_round_success_seconds`, which grows from start until a round collects
  and applies without error, the liveness signal the process never had; and
  `--events FILE` appends the history as JSON lines in the queue's event
  schema, one `round` event per round and one `action` event per apply result,
  so the governor's history survives the process the way the queue's does.
- The pinned-image deploy now has a documented release loop:
  `deploy/README.md` covers picking the image tag (a `v*` release tag when
  one exists, else the `sha-<short>` tag of the `main` commit), bumping the
  pin in `deploy/buzzsaw-serve.yaml`, applying and waiting for the rollout,
  verifying the new release is serving, and rolling back by reverting the
  pin. To make that verification meaningful, the `publish-image` job now stamps
  the built binary's version with the same tag it publishes the image under,
  so `/metrics` reports `buzzsaw_build_info{version="<tag>"}` for the
  deployed release instead of the build default; `buzzsaw version` inside the
  image reports the same.
- `serve`: the request log line now carries the `repo` query value (quoted)
  and the measured request duration, for example
  `GET "/v1/panel" repo="o/r" status=502 duration=8m59.912s`, so a 502 that
  burned the full request timeout is told apart from one that failed fast on a
  GitHub error, and a failing request names the repository it was computing.
  Successful requests slower than 30 seconds are now logged too, so responses
  served just under the timeout are visible.

## Fixed

- `serve`: count disk cache write failures. A persistently failing disk-cache
  write (an unwritable or full `--cache-dir` volume) was visible only as one
  rate-limited error line per minute on stderr: existing entries kept hitting,
  new keys missed and were never saved, and the entry and byte gauges kept
  reporting the frozen old footprint, so an operator scraping `/metrics` could
  not tell a broken cache from a healthy one serving a growing query window,
  and every request silently became full GitHub API spend on the shared token.
  Every failed `Save` is now counted as the label-free counter
  `buzzsaw_cache_save_errors_total` (the counter is not rate-limited; only the
  stderr line is), so the failure is scrapeable and alertable next to the
  existing hit, miss, entry and byte series.
- `serve`: capacity issue-filing failures are now counted in `/metrics` as
  `buzzsaw_capacity_filing_errors_total{repo}`. A failed open, comment or
  recover (forge error, or filing enabled with no token) was only logged and
  shown as `last_error` in the panel JSON, so a shortfall that never reached
  an issue could go unnoticed by anything scraping metrics. The series uses
  the same computed-once repo guard as `buzzsaw_history_write_errors_total`,
  so unauthenticated `/v1/panel` requests cannot grow the exposition.
- A CI dispatch that failed was indistinguishable from a forge outage and read
  as build progress. The merge queue now counts every failed CI trigger in
  `buzzsaw_queue_trigger_errors_total` (and
  `buzzsaw_queue_integrate_trigger_errors_total` on the integration lane)
  instead of folding it into `tick_errors_total`, and `builds_total` counts a
  batch only once its dispatch started a build, so a batch whose CI was never
  triggered no longer inflates it and build outcome rates stay meaningful while
  the trigger is broken (a misconfigured workflow file, a flaky EventListener).
  The GitHub Actions and Tekton triggers also quote a bounded prefix (300
  bytes) of the error response body in the tick's error log, so the host's
  reason (a workflow that does not declare `workflow_dispatch`, a missing
  input, an unknown ref) is visible instead of only the status line; each
  credential the adapter sent is redacted first, because a misbehaving endpoint
  can echo what it was given. The GitLab trigger keeps dropping the body: its
  host can quote the private token in prose.
- The queue and loop manifests no longer crash-loop as shipped. Both pinned
  `sha-12bdfad`, an image older than the `loop` command and the queue's
  event-rotation and metrics flags. All three manifests under `deploy/` now
  pin `sha-105b2f2`, a test fails when their pins differ, and
  `deploy/README.md` covers upgrading and rolling back the loop. If you set
  your own repo in a manifest's args, keep that edit when you re-apply.
- The `-events` audit log's rotation now fails loudly instead of silently.
  Rotation bounds the log for `queue run`, `queue shadow` and the `loop` and
  `unstick` watch governors, but both of its failure paths returned without a
  signal: a failed rename and a failed fresh-file open were retried on every
  write past the cap with no log line and no counter, and prune likewise
  ignored delete and list errors. When rotation persistently failed (for
  example the directory is not writable while the event file itself is, so
  `openEvents` succeeds but every rename fails) the current file grew without
  bound past `-events-rotate-bytes` (default 512 MiB) with zero operator
  signal, and when prune could not delete, rotated files accumulated past
  `-events-rotate-keep`. Writing still continues in the old file, so the audit
  trail never loses its writer, but the failure is now visible the way every
  neighbouring failure path is: the exposition carries
  `buzzsaw_events_rotate_failures_total` (label-free, one event log per
  process), counting every failed rotation, prune and prune listing, and the
  first failure is logged to stderr at error severity, at most once a minute,
  the same rate limit the recorder's event write failure lines use.
- `queue run -forge forgejo|gitea`: the forge rate series now reach a scrape.
  The Forgejo/Gitea adapter was the only restclient user that never read the
  rate-limit headers, so `buzzsaw_queue_forge_rate_remaining` and
  `buzzsaw_queue_forge_rate_reset_seconds` were absent on every Forgejo and
  Gitea run (including Codeberg and self-hosted instances with rate limiting
  enabled) and a spent shared token budget looked like a hung queue, surfacing
  only as a bare 429 tick error. The adapter now reads the
  `X-RateLimit-Remaining` and `X-RateLimit-Reset` headers off each response
  and implements `forge.RateReporter`; the series stay omitted until a
  response has carried the headers, so a host with rate limiting disabled
  reports nothing rather than a zero budget.
- `queue run -forge gitlab`: the forge rate series now reach a scrape. GitLab
  was the only forge adapter that reported nothing to the queue exposition, so
  `buzzsaw_queue_forge_rate_remaining` and
  `buzzsaw_queue_forge_rate_reset_seconds` were absent on every GitLab run and
  a spent API budget looked like a hung queue. The adapter now reads the
  `RateLimit-Remaining` and `RateLimit-Reset` headers off each response and
  implements `RateReporter`; the series stay omitted until a response has
  carried the headers.
- `queue run -git-merge` no longer leaves its scratch bare repository behind.
  The temporary repository it creates is now logged once when created, removed
  on shutdown, and its size is exposed on `-metrics-addr` as the label-free
  gauge `buzzsaw_gitmerge_scratch_bytes`, so unbounded growth (the repository
  runs with `gc.auto 0`) shows up in a scrape. A repository supplied with an
  operator `GitDir` is measured but never deleted.
- `serve`: a panic in an HTTP handler is now counted in `/metrics` as a 500
  in `buzzsaw_http_requests_total` and logged with the panic value. net/http
  recovers handler panics and drops the connection, so the request used to
  reach no counter and no log line, and a crashing route looked healthy to
  anything scraping metrics. The connection is still aborted as before.
- `serve`: history store write failures are no longer silent. Every panel
  refresh records its stats into the per-repo history store on the cache
  volume, and that series is what the dashboard trend renders; when the write
  failed (volume full or read-only, lost permissions after a restart), the
  panel just lost its history section with no log line and no metric, so a
  dashboard showing "no history" was indistinguishable from a fresh deploy.
  History write failures (stat records, throttle samples, backfills) are now
  logged once per refresh as `history write failed repo=<repo>: <err>` and
  counted in `/metrics` as `buzzsaw_history_write_errors_total{repo}`,
  emitted only for repos that have computed at least once (the same guard the
  other panel families use, so the unauthenticated `/v1/panel` cannot grow
  the exposition). When `history.Open` discards an existing store file it
  cannot read or parse, or one holding data at a wrong version, it now logs
  one line naming the file and cause, so a crash that corrupts the store no
  longer deletes the whole retained trend with no signal. The panel itself
  keeps serving without its history series, and a history failure does not
  fail the refresh or flip `/readyz`.
- Container images are now published only after CI passes. The separate `image`
  workflow ran in parallel with `ci` on every push to `main`, so a commit with
  failing tests still got a `sha-<short>` image, and `v*` tag pushes did not run
  `ci` at all, so release images were never tested. Publishing now lives in the
  `ci` workflow as the `publish-image` job, which needs `build-test-lint` to
  succeed on the same ref, and `ci` now also runs on `v*` tag pushes. Image tags
  and the registry (`ghcr.io/hivecommons/buzzsaw`) are unchanged.
- The integration lane no longer leaks its temporary branches forever when the
  process restarts mid-build, and its counters now reach `/metrics`. The
  `buzzsaw/integrate/<runid>-<n>` branch of a build in flight lives only in
  memory, so after a crash, OOM kill or redeploy nothing ever listed or deleted
  it again (on Forgejo and Gitea each leaked ref could also be a leaked open
  scratch pull request). The integrator now runs the same first-tick sweep the
  queue runs, under its own prefix: refs from earlier runs are deleted and
  counted in `buzzsaw_queue_integrate_orphans_removed_total`. The four counters
  the lane already kept in memory (`integrations_total`, `builds_total`,
  `conflicts_total`, `failures_total`) are now written by the exposition too, so
  an operator scraping `-metrics-addr` during a partitioned run can tell an
  integration lane landing lane tips from one that is dead but not erroring.
  The rollback delete of a temp branch whose CI dispatch failed discarded its
  error with `_ =` on both the queue and integrator build-start paths; a failed
  delete is now counted in `buzzsaw_queue_cleanup_errors_total` (and the
  `buzzsaw_queue_integrate_` counterpart) and named in the logged tick error,
  while the trigger error still propagates, so a leaked branch is visible
  instead of silent.
- `queue run -integrate`: a panic in the integration lane's tick no longer
  kills the whole process. The lane loops already recovered panics per tick,
  logged them with their stack and retried; the integration lane's goroutine
  was left out of that guard, so one panic in its reconcile path (start, build,
  check, blame or the orphan sweep) crashed every lane mid-flight and took the
  `-metrics-addr` endpoint down with it, with only the Go runtime's raw stderr
  dump as a trace. The integration loop now recovers each panic the same way,
  logs it at error level with its stack through the leveled logger, and retries
  at the next poll. Recovered panics are counted in
  `buzzsaw_queue_integrate_tick_panics_total`, separate from
  `buzzsaw_queue_integrate_tick_errors_total`, so a scrape can tell a
  reconcile-path bug from a failing forge. The lane's in-flight temp refs are
  still only cleaned at the next run's start, as before.
- CI now validates every Deployment manifest under `deploy/` against the
  Kubernetes schemas. The `deploy-manifest` job ran kubeconform on
  `deploy/buzzsaw-serve.yaml` only, so a pull request that broke
  `deploy/buzzsaw-queue.yaml` or `deploy/buzzsaw-loop.yaml` passed every check
  and failed later at `kubectl apply`. No manifest content changed.
- `loop`: the persisted guard state is bounded and measured. The state file
  kept an entry for every PR it had ever seen and an append-only ledger of
  every applied unstick action, so a long-lived loop grew it without limit and
  nothing reported its size. Each round now drops entries for PRs that are no
  longer open once their last activity is more than 30 days old (a merge is
  still credited, because the ledger is separate), and ages the ledger out
  after 90 days with a cap of 5000 entries. The file format is unchanged. The
  `-metrics-addr` exposition gains three label-free gauges,
  `buzzsaw_loop_state_entries`, `buzzsaw_loop_state_ledger_entries` and
  `buzzsaw_loop_state_file_bytes`, present once a round has recorded them.
- `serve`: bound the `/v1/unstick` and `/v1/loop` memo caches. Both endpoints
  are unauthenticated, so a caller polling distinct repos could grow the memo
  entry map for the life of the process (the TTL only gated serving; nothing
  was ever deleted), with each held report a full PR-backlog classification.
  Each memo now holds at most `BUZZSAW_MEMO_CACHE_MAX` entries (default 256, or
  `--memo-cache-max`), evicting the least recently used and dropping entries
  past the TTL, which can never be served again, and the held counts are
  exported as `buzzsaw_unstick_cache_entries` and `buzzsaw_loop_cache_entries`
  so the cap being hit is visible in `/metrics`.
- `serve`: bound the `/metrics` panel-health series and the panel cache. The
  `repo` label cardinality of `buzzsaw_panel_refresh_errors_total`,
  `buzzsaw_panel_state` and `buzzsaw_panel_last_success_seconds` is now limited
  to repos that have computed at least once, the same guard the business series
  use, so repos requested through the unauthenticated `/v1/panel` that never
  resolve add no series. The cache itself is capped at `BUZZSAW_PANEL_CACHE_MAX`
  entries (default 256, or `--panel-cache-max`), evicting the least recently
  requested, and the current count is exported as `buzzsaw_panel_cache_entries`
  so the cap being hit is visible.
- `serve`: dropped panel enrichment lookups are no longer silent. Every
  best-effort enrichment in the panel build path discarded its error, so a
  degraded panel was indistinguishable from a data-poor one: a fine-grained
  token without issues read scope, a repo with issues disabled, or a mistyped
  `BUZZSAW_HIVE_URL` silently dropped the linked issues, the scoreboard and
  merge coverage, the queue-merge marking, or the review timings on every
  refresh, with no log line and no metric. Each failure is now logged once per
  refresh as `panel enrichment failed repo=<repo> source=<source>: <err>` and
  counted in `/metrics` as `buzzsaw_panel_enrich_failures_total{repo,source}`,
  with the source label a closed set (`issues`, `merged_prs`, `queue_merged`,
  `merged_count`, `review_timings`) and the repo label guarded by the same
  computed-once rule as the other panel families, so the unauthenticated
  `/v1/panel` cannot grow the exposition. The panel keeps serving without the
  failed enrichment, and an enrichment failure does not fail the refresh or
  flip `/readyz`.
- `serve`: a panic in a background panel refresh no longer crashes the whole
  process. The refresh goroutine had no recover, so one repository whose data
  tripped a panic took the dashboard down for every repository, left only a raw
  stack dump on stderr, and could crash-loop the pod. The panic is now treated
  as a failed refresh: the entry reads as failing (`last_error`, stale
  `buzzsaw_panel_state`, `/readyz`), an error-level `panel refresh panicked`
  line names the repo and phase with the stack, and it is counted in
  `buzzsaw_panel_refresh_errors_total{repo}` and the new label-free
  `buzzsaw_panel_refresh_panics_total`. The refresh ticker is guarded the same
  way and restarts on the next `/v1/panel` request.
- `queue run` and `queue shadow`: event log write failures are no longer
  silent. The event log (`-events`) is the mutating queue's only durable
  record of what it did and the input to `queue report`; when the file became
  unwritable mid-run (disk full, volume unmounted, operator log rotation),
  every write error was discarded and the queue kept landing and ejecting PRs
  while its audit trail silently stopped, so a later `queue report`
  under-reported the run with no way to know the log had a hole in it. Event
  write failures are now counted per lane in `/metrics` as
  `buzzsaw_queue_event_log_errors_total`, next to `tick_errors_total` with the
  lane label the exposition already applies, and the first failure is logged
  to stderr, rate-limited to once a minute, naming the variant and the error,
  so a full disk is visible even without scraping metrics.
- `queue run` and `queue shadow`: a merge notice that fails to post is no
  longer silent. A queue landing is a fast-forward of the base branch, not a
  PR merge, so the "Merged by buzzsaw queue in <sha>." comment is the only
  trace the queue leaves on the pull request. When posting that one comment
  failed (forge hiccup, permissions change, rate limit), the error was
  discarded, the tick stayed green and no counter, log line or event recorded
  it, so a PR could be merged with no explanation on it and nothing anywhere
  to show why. The merge still stands, because a failed notice must never roll
  back a landing, but the failure is now counted per lane in `/metrics` as
  `buzzsaw_queue_land_comment_errors_total`, recorded in the event log as a
  `comment` event with the outcome (ok false and the error for a lost one) and
  folded by `queue report` into a "Comments lost" column, and one timestamped
  stderr line names the variant, the PR and the error, matching the tick error
  lines.
- `queue report`: a truncated event log is now visible in the report. The
  reader of the JSON-lines audit trail silently dropped every line it could
  not parse, so a torn trailing write (a run killed mid-write), a partially
  copied rotated file or rotated files joined by hand produced a report that
  understated merges and builds with no signal, exactly for the run that
  crashed and got checked. `obs.Read` now returns how many lines it skipped,
  `queue report` prints a footer naming the file and the skipped count, and
  the queueload testbed no longer discards the reader's error.
- `queue run`: the forge rate and retry series reach a scrape. Every production
  wiring wraps the adapter in the event recorder before handing it to the
  queue, and the recorder's method set hid the adapter's optional
  `RateReporter` and `RetryReporter` interfaces, so the probes in `Snapshot`
  always failed and six adapter-wide families were dead series in every real
  run: `buzzsaw_queue_forge_rate_remaining` and
  `buzzsaw_queue_forge_rate_reset_seconds` (the visibility the #197 fix added
  for the queue's primary stall mode, a spent GitHub rate limit silently
  blocking API calls for up to 15 minutes) and the four
  `forge_not_found_retries_total` / `forge_not_found_exhausted_total` /
  `forge_unnumbered_pulls_total` / `forge_reused_pulls_total` retry counters
  (Forgejo and Gitea 404-retry visibility). The readings existed in the
  adapter but never reached the exposition; the tests passed because they
  passed the fakes straight to the queue without the recorder. The recorder
  now forwards both readings to the forge it wraps (zero retries, unknown
  budget when the adapter reports none, so the rate series still stays omitted
  until a response has carried the budget headers), and the shadow forge
  forwards its source's budget the same way, so shadow runs report the GitHub
  budget they spend.
- `serve`: the request log line for a failed request now carries the cause the
  handler reported, for example
  `GET "/v1/measure" repo="o/r" status=502 duration=1.2s error="github: 403 rate limit spent"`,
  so a 502 from a spent rate limit, a revoked token or a vanished repository is
  diagnosed from the log alone. Before, the cause was written only into the
  response body, which is gone the moment the caller's client disconnects.
  The error text comes from the GitHub adapter or from parameter validation and
  is quoted onto one bounded field; the cause of a 400 validation rejection is
  logged the same way.
- `queue run` with `-hive-url`: a review gate that could not be read (missing or
  invalid dashboard token, hive down, a per-page timeout) made the queue fail
  open, and the only signal was the `buzzsaw_queue_review_gate_errors_total`
  counter rising; the cause was discarded, so an operator watching a queue
  silently merge unreviewed PRs overnight could not tell a revoked token from
  hive downtime from slowness without attaching a debugger. The read error is
  now reported the same way tick errors are: one leveled stderr line at warn
  severity naming the lane and the cause ("review gate unreadable, queue failed
  open"), rate-limited to the first failure of a run and then at most one per
  minute, and one `gate` event with ok false and the cause in the `-events`
  audit log, which `queue report` folds into a new "Gate fail-open" column next
  to "Comments lost". The counter stays the alerting signal; no new metric
  family was added. The fail-open contract itself is unchanged: a broken review
  source still never stalls the queue.
- The `deploy/buzzsaw-serve.yaml` manifest now passes `--repo hivecommons/hive`
  to `serve`. Without a configured repo, `serve` pins no panel and `/readyz`
  answers 200 unconditionally, so the Deployment's readinessProbe never checked
  the one dependency serve needs to serve traffic: GitHub API access through
  `GH_TOKEN`. A pod whose token was revoked, rate-limit-exhausted or
  misconfigured from the start still reported ready and received requests it
  could not answer. With the repo pinned, its first panel refresh runs from
  startup and `/readyz` fails on that refresh failing, exactly as the
  manifest's header comment already promised. To serve another repo, change
  `--repo` and give the `buzzsaw-github` token secret read access to that
  repo's Actions. The manifest's image pin also rolls from `sha-12bdfad` to
  `sha-814a592`: the `--repo` flag landed after `sha-12bdfad` was built, and
  `serve` exits on an unknown flag, so the older image would crash-loop the pod
  on the new args instead of serving. The manifests have since moved on to
  `sha-105b2f2`, see the crash-loop entry above.
- A rollout no longer aborts in-flight serve requests. The API contract lets a
  request run up to 9 minutes (`requestTimeout`, which every `/v1` handler runs
  under and which the memoized `/v1/unstick` and `/v1/loop` computations are
  documented to need), but the SIGTERM shutdown path gave in-flight requests
  only 10 seconds: the drain context given to `Shutdown` was built from
  `readTimeout`, so every image rollout, node drain or eviction severed any
  request still in flight and `serve` exited on `context.DeadlineExceeded`. The
  drain budget is now `requestTimeout` plus a one-minute margin for writing the
  response (10 minutes), `deploy/buzzsaw-serve.yaml` sets
  `terminationGracePeriodSeconds: 600` to match, so the kubelet waits the drain
  out instead of SIGKILLing at the 30-second default, and the command context
  now also catches SIGTERM (Kubernetes never sends SIGINT), without which the
  runtime's default action exited the process before the drain could run at
  all. No probe, request timeout or alert changed.
- `queue shadow`: serve the metrics endpoint `-metrics-addr` promises. The
  shadow path registered the flag but never read it, so a shadow run had no
  endpoint, no error and no log line, and its only telemetry was the JSONL
  event log and stderr tick errors: a shadow queue could tick-fail for hours
  with nothing scrapeable, even though `tick_errors_total` exists precisely
  for that. Shadow now serves every variant's snapshot on the requested
  address through the same bind-retry listener `queue run` uses, one sample
  per variant with the variant name as the `lane` label and each metric
  family stated once, so all variants share one endpoint.
- `loop`/`unstick`: watch event log write failures are no longer silent. The
  `--events` history behind `buzzsaw loop --watch` and `buzzsaw unstick --loop`
  discarded every write failure, so when the events file became unwritable
  mid-run (disk full, volume unmounted, quota hit) the mutating run kept going
  while its durable history silently stopped: no log line, no metric, and
  `rounds_total` kept counting healthy rounds next to a dead audit trail. Each
  failed write is now counted in the prefixed `event_log_errors_total` family
  on `/metrics` and reported to stderr through the leveled logger, the first
  failure at once and then at most one a minute, the same rate limit and shape
  the merge queue's event log uses. Events are also marshalled and written one
  per line instead of through a json.Encoder, which keeps the first write error
  and returns it from every later Encode, so one transient failure no longer
  ends the history for the rest of the run: once the volume returns, later
  events are written again.
- `serve`: a panic on one of the worker-pool goroutines inside the panel
  computation (review evidence, run jobs, pending jobs, PR files, merged PR
  lookups) no longer crashes the whole process. `recover` is per-goroutine, so
  the refresh goroutine's guard never saw these workers: one repository whose
  data tripped a panic still took the dashboard down for every repository,
  with only a raw stack dump, nothing in the counters and no `/readyz`
  degradation. Each worker now converts the panic into its pool's ordinary
  error path, so the refresh fails like any other (`last_error`, stale
  `buzzsaw_panel_refresh_errors_total{repo}`, `/readyz`) while the panic is
  counted in the label-free `buzzsaw_panel_refresh_panics_total` and logged at
  error level with its stack. `queue` lane and shadow loops recover a panicking
  tick the same way, logging it and retrying, so one bad lane can no longer
  take down the process and the `-metrics-addr` endpoint with it.
