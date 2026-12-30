`queue run`, `queue shadow` and `queue report` on GitHub now resolve their
token through the same contract as `measure`, `serve` and `unstick`:
`GITHUB_TOKEN` first (so a queue inside GitHub Actions keeps the workflow
token), then `GH_TOKEN`, then `gh auth token`. Before, they read only
`GITHUB_TOKEN`, so a shell set up by the README quickstart
(`export GH_TOKEN=$(gh auth token)`) ran the queue unauthenticated, with no
error, until it hit the 60 requests an hour limit or a private repository's
404. A queue command that still finds no token now logs a warning at startup.
An explicit `--token-env` is read on its own, as before. The `gh auth token`
fallback now names the host the command calls (`--hostname`, the host of
`--api-url`, default github.com) and ignores `GH_HOST`, so a credential stored
for another instance can no longer be sent to the wrong host.
