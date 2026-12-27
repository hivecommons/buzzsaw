# Buzzsaw v0.5.1 release notes

The theme of this release is a merge queue that cannot land a red batch:
every forge adapter now reads every page of a commit's statuses and check
runs before ruling a batch green, which makes v0.5.1 the first release tag
safe to run the queue on. The release also fixes the queue's label admission
on GitHub, an isolation loop, a GitLab merge refusal and a token renewal
fallback, and adds alerts for a queue failing open on the review gate, a
stalled integration lane and a stale panel.

## Added

- Tests for the unstick GitHub adapter: head pinning on writes, pagination,
  fork and bot detection, and check conclusions.

## Fixed

- `queue`: a failed early token renewal no longer discards a still-valid
  installation token. `ghapp` starts renewing 10 minutes before the cached
  token expires, and one transient failure on the mint endpoint inside that
  window (a 5xx or a network timeout) was returned as an error even though
  the cached token was still valid for up to 10 minutes, failing the queue's
  GitHub calls the margin exists to absorb. A non-credential renewal failure
  now serves the cached token until it expires; the failure is still counted
  in `buzzsaw_token_mints_total{result="error"}` and logged. A 401, 403 or
  404 still wraps `ghapp.ErrCredential` and is returned as an error, as is
  any failure once the cached token has expired.
- `queue run` and `queue shadow` on `-forge github` (the default) now honor
  `-admit-any-labels` and `-label-profile hive`. The GitHub adapter dropped the
  admit-any label set on the floor and admitted on the `queue` label instead, so
  those flags had no effect on which PRs were queued, while the Forgejo, Gitea
  and GitLab adapters admitted on them. A PR carrying only a Hive stage label is
  now admitted on GitHub as well, matching what the flag help and the merge
  queue design document already promised.
- `queue`: the GitLab adapter now retries a merge refused with HTTP 422. Current
  GitLab answers `Branch cannot be merged` with a 422 where older versions used a
  406, and it can do so for a moment after reporting the merge request as
  mergeable. The adapter retried only 405 and 406, so on a current GitLab that
  brief refusal failed building or landing the batch. A 422 that outlasts the
  retries is now handled like the other refusals: a conflict for the member, or
  a moved base when landing.
- `queue shadow -head-checks` reads every page of a PR head's commit statuses
  and check runs, so a named check past the first status page or the fifth
  check-run page now decides whether the PR is admitted.
- `BuzzsawQueueTickErrors` and `BuzzsawQueueStuck` now also watch the
  integration lane (`queue run -integrate`). A failing integration lane
  previously raised no alert while lanes kept landing on their own branches and
  nothing reached the trunk. Re-apply `deploy/buzzsaw-alerts.yaml` to pick up
  the new expressions.
- `queue run -isolate-failures` no longer loops forever on PRs that each pass
  CI alone but fail together. Every green isolation group used to return its
  members straight to the pool, so the pair was batched together again and
  split again: one red batch plus two isolation builds per cycle, with neither
  PR landing or being ejected, and every other PR in the red batch pulled off
  the critical path each time. When every group of a split now builds green
  alone, the members are stacked like a legacy bisect, so one lands and the
  other fails on top of it and is ejected.
- The deploy manifests now pin `sha-9c5e8c0`. The previous pin, `sha-105b2f2`,
  and every release tag through `v0.5.0` run a queue that reads only the first
  page of a commit's statuses and check runs, so it can land a batch with a
  failing check on a later page. Re-apply the manifests to pick up the fix.
- `queue`: the GitHub adapter now reads every page of a commit's status and
  check-run listings before ruling a batch green. `RefStatus` fetched the
  combined commit status with GitHub's default page size (30 statuses, no page
  parameter) and the check-run listing without a page parameter (at most 100
  runs), so on a commit with a large matrix a failing or still-running signal
  past the first page was never seen: a batch whose page one was all green was
  reported Success and landed, and a required check that sat on a later page
  kept its batch pending forever. Both listings, and the check-suite listing
  behind the cancelled-run rule, are now paged to the end; the combined state
  GitHub rolls up over every status is consulted as the last word on the status
  half of a verdict; and a listing too long to read within the page cap is a
  tick error instead of a green verdict, so the queue retries rather than
  landing on a partial read.
- A new `BuzzsawQueueReviewGateFailingOpen` alert fires when the queue has been
  unable to read the review gate for 15 minutes. The queue fails open during such
  an outage, so PRs land without the review check while every tick still
  succeeds. Re-apply `deploy/buzzsaw-alerts.yaml` to pick up the rule.
- A new `BuzzsawPanelStale` alert fires when one repo's panel stays stale,
  which `/readyz` does not report while another repo is fresh. A configured repo
  that has never computed now exports `buzzsaw_panel_state` and
  `buzzsaw_panel_refresh_errors_total` too. Re-apply
  `deploy/buzzsaw-alerts.yaml` to pick up the rule.
- `queue`, `unstick`: the Forgejo and GitLab adapters and the unstick GitHub
  adapter now read every page of a commit's status or pipeline listing before
  ruling on it. The Forgejo `RefStatus` read the combined commit status with the
  server's default page, the GitLab `RefStatus` read one page of pipelines, and
  the unstick `Checks` read one page each of check runs and statuses, so on a
  commit with more checks than one page a failing or still-running signal past
  that page was never seen: a merge queue batch whose first page was green could
  be reported Success and land red, and the unstick rules could act on a partial
  picture of a PR's checks. All three reads now page to the end of the listing,
  and a listing too long to read within the page cap is an error instead of a
  partial verdict, so the queue or the unstick round retries rather than ruling
  on an incomplete read. The shared forge conformance suite gained a paging case
  (`RefStatusReadsEveryStatusPage`) that serves a failing entry on page two of
  the status listing, so every adapter, including a new one, must report it.
