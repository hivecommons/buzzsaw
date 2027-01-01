# Roadmap

Buzzsaw's measure of success is **runner minutes per merged PR**, and the first
place to show it moving is Hive, at a goal of 250k merged PRs per year. This
page orders the work ahead. It sets no dates. What has been measured, and what
has not, is in [`docs/results.md`](docs/results.md).

## Now: an "after" measurement on Hive

The baseline on `hivecommons/hive` exists. The comparison does not. In order:

1. Run `buzzsaw queue shadow` against Hive (read-only). See
   [`deploy/README.md`](deploy/README.md).
2. Review the `buzzsaw loop` dry run, then enable `--apply`. See
   [`docs/loop.md`](docs/loop.md).
3. Run a live queue batch on Hive's `v6` branch and compare it with any landing
   path Hive already runs on that branch.
4. Record the result in `docs/results.md`, over a window equal to the baseline's.

Steps 2 and 3 write to Hive, so a repository owner decides when they start.
The steps, and the owner decision steps 2 and 3 wait on, are tracked in
[#439](https://github.com/hivecommons/buzzsaw/issues/439).

## Alongside: releases operators can follow

Release what is on `main` and keep the deploy manifests on a build that a
release describes. The procedure is in [`docs/release.md`](docs/release.md).
This does not wait on the Hive steps above.

## Next: the Tekton adapter is complete

The Tekton `ci.Adapter` for `measure` and `diagnose` has landed
([#435](https://github.com/hivecommons/buzzsaw/issues/435),
[`docs/design-adapter-boundary.md`](docs/design-adapter-boundary.md)):
`--adapter tekton` reads PipelineRuns and TaskRuns through a kubeconfig.
What closed the remaining gaps
([#481](https://github.com/hivecommons/buzzsaw/issues/481)): PR state now
comes from the forge that hosts the repository, so a Tekton deployment on
Forgejo or Gitea (`--pr-source forgejo|gitea`) reports merged PRs and
changed files without a GitHub token, and `serve` takes the same backend
flags, so the HTTP endpoints serve a Tekton source. Run and job numbers,
merged PRs and the panel all work off Tekton now; `unstick` and `loop` on a
Tekton source run against a Forgejo host since
[#607](https://github.com/hivecommons/buzzsaw/issues/607) (`--forge
forgejo`, reading the commit statuses the CI reports back through the status
contract in `docs/ci-triggers.md`); on Gitea and GitLab they follow (see
Later).

## Next: the forge path to the 5M tier

The 5M tier's peak (1,712 merges per hour) is limited by the forge host,
not by queue logic. The chosen path is to fix the cause in Forgejo: its pull
request creation holds the per-repository issue index lock across git work.
The steps (rebase the drafted patch, post it upstream, re-run the paired
testbed on a patched forge) are in
[`docs/forgejo-tuning.md`](docs/forgejo-tuning.md#upstream-issue-draft-decided-not-yet-posted)
and tracked in [#604](https://github.com/hivecommons/buzzsaw/issues/604).
Posting needs a Codeberg account, so a maintainer does that step.
`-list-cache` and `-git-merge` stay off by default as interim mitigations.

## Later

No order between these, and none has a release target.

- `buzzsaw file` and `buzzsaw verify`: file recommendations as issues, then
  re-measure the saving after merge. Both are described in
  [`docs/design-adapter-boundary.md`](docs/design-adapter-boundary.md).
- `unstick` and `loop` on Gitea and GitLab. Forgejo ships both
  ([#607](https://github.com/hivecommons/buzzsaw/issues/607): Forgejo is the
  first non-GitHub forge for them, and what its v1 API cannot serve,
  `update-branch` and `rerun-failed`, is scoped there rather than
  approximated). Gitea shares the v1 API and follows the same adapter
  pattern once the forge-neutral interface has proved out on Forgejo; GitLab
  needs a PR source first. Serve's `/v1/unstick` and `/v1/loop` endpoints,
  which still read the GitHub forge, take a forge parameter in the same
  step.
- A PR source on GitLab (Forgejo and Gitea ship one; GitLab's merge request
  API is a separate shape).
- A queue adapter for a plain git remote, see
  [`docs/design-merge-queue.md`](docs/design-merge-queue.md).
- Evidence for the 1M and 5M tiers with real CI. Today they rest on testbed runs
  with emulated CI, which did not sustain either rate, and on simulation. For
  the 5M tier the patched-forge rerun above is the next piece of that
  evidence.

## Changing this page

Update it in the pull request that finishes or reorders an item.
