The `deploy/buzzsaw-serve.yaml` manifest now passes `--repo hivecommons/hive`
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
on the new args instead of serving.
