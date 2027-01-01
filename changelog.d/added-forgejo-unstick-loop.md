`buzzsaw unstick` and `buzzsaw loop` run on Forgejo, the first non-GitHub
forge for the backlog tooling: `--forge forgejo --api-url https://host/api/v1`
with `FORGEJO_TOKEN`. The whole classification runs there (open pull
requests, mergeability, the combined commit status of a commit, changed
files) plus paced merges, comments and the loop's label writes, so the
circuit between the classifier and the merge queue closes on a self-hosted
forge too. Two actions the v1 API has no endpoint for, `update-branch` and
`rerun-failed`, are refused with the gap named instead of approximated, and
Forgejo's one-bit mergeability verdict maps to `clean`, `dirty` or `unknown`
rather than GitHub's finer states; the full list of what that API cannot
serve is in `docs/forges.md` and #607. Gitea shares the v1 API and follows
the same adapter pattern; GitLab needs a PR source first.
