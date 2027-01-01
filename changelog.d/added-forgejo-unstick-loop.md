`buzzsaw unstick` and `buzzsaw loop` run on Forgejo, the first non-GitHub
forge for the backlog tooling: `--forge forgejo --api-url https://host/api/v1`
with `FORGEJO_TOKEN`. The whole classification runs there (open pull
requests, mergeability, the combined commit status of a commit, changed
files) plus paced merges, comments and the loop's label writes, so the
circuit between the classifier and the merge queue closes on a self-hosted
forge too. Two actions the v1 API has no endpoint for, `update-branch` and
`rerun-failed`, are refused with the gap named instead of approximated.
Forgejo's one-bit mergeability verdict maps to `clean`, `dirty` or `unknown`
rather than GitHub's finer states, and a mergeable pull request whose merge
base has moved past the base tip reads `behind`, so a green but stale pull
request no longer classifies merge-ready on checks that ran against the old
base; the merge guard re-reads the pull request and its ancestry one call
before the merge (the v1 merge endpoint takes no expected head SHA) and
refuses to land one whose head or base moved since it was classified. The
full list of what that API cannot serve is in `docs/forges.md` and #607.
Gitea shares the v1 API and follows the same adapter pattern; GitLab needs a
PR source first.
