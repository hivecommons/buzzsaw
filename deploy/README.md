# Deploying and releasing buzzsaw serve

`deploy/buzzsaw-serve.yaml` pins an immutable image tag, so what runs in the
cluster is exactly the commit the pin names. This document is the operator
release loop for that manifest: first-time setup lives in the manifest's
header comment, and everything below covers upgrading to a new image,
verifying the new release is serving, and rolling back.

## Pick the image tag

The image workflow publishes `ghcr.io/hivecommons/buzzsaw` (linux/amd64
only) in two shapes:

- on every push to `main`, as `sha-<short>`, where `<short>` is the first 7
  hex characters of the commit SHA (`git rev-parse --short=7 <commit>` in
  this repository gives the tag for that commit);
- on `v*` tags, as the tag name itself (`v0.4.0` and so on).

Prefer a `v*` release tag when one exists for the code you want: it names a
reviewed release and survives `git log` greps. Between releases, use the
`sha-<short>` tag of the `main` commit being deployed. Either way the tag is
immutable, so the same pin always deploys the same bytes.

## Upgrade

1. Set the pin in `deploy/buzzsaw-serve.yaml` to the chosen tag:

   ```yaml
   image: ghcr.io/hivecommons/buzzsaw:v0.4.0
   ```

2. Commit the pin bump. The pin's git history is also how you find the
   previous tag when you need to roll back, so keep every bump as its own
   commit.

3. Apply and wait for the rollout:

   ```sh
   kubectl -n <hive-namespace> apply -f deploy/buzzsaw-serve.yaml
   kubectl -n <hive-namespace> rollout status deploy/buzzsaw
   ```

The Deployment's readiness probe polls `/readyz` every 10 seconds, so the
rollout only completes once the new pod answers ready. With `serve --repo`
configured, `/readyz` answers 503 while the configured repos' panels are
stale or failing to refresh (for example a revoked token or a spent rate
limit), so a rollout stuck in NotReady points at the token or the forge
rather than at the image.

## Verify

From a machine with cluster access, forward the service and check the
endpoints:

```sh
kubectl -n <hive-namespace> port-forward deploy/buzzsaw 8088:8088
curl -fsS localhost:8088/readyz
curl -fsS localhost:8088/metrics | grep buzzsaw_build_info
curl -fsS 'localhost:8088/v1/panel?repo=OWNER/REPO'
```

- `/readyz` answers 200 when the deployment is serving.
- `/metrics` reports the deployed release as
  `buzzsaw_build_info{version="<tag>"}` (the image workflow stamps the build
  with the same tag it publishes the image under), so the label must match
  the pin you just set.
- `/v1/panel?repo=OWNER/REPO` returns fresh panel data for a configured
  repo. The first request after a restart can answer `state: warming`; the
  background refresh (`BUZZSAW_PANEL_REFRESH`, default 10m) fills it in, and
  configured repos refresh from startup.

Also confirm the running pod actually uses the new tag:

```sh
kubectl -n <hive-namespace> get deploy buzzsaw \
  -o jsonpath='{.spec.template.spec.containers[0].image}'
```

## Roll back

Because image tags are immutable per commit, reverting the pin and
re-applying is deterministic: the previous tag deploys the exact previous
bytes.

1. Find the previous tag in the manifest's history:

   ```sh
   git log -p -- deploy/buzzsaw-serve.yaml
   ```

2. Set the pin back to that tag, commit, and re-apply:

   ```sh
   kubectl -n <hive-namespace> apply -f deploy/buzzsaw-serve.yaml
   kubectl -n <hive-namespace> rollout status deploy/buzzsaw
   ```

For an immediate mitigation before the pin revert lands, `kubectl -n
<hive-namespace> rollout undo deploy/buzzsaw` returns the Deployment to its
previous revision. Follow it with the pin revert anyway, so the manifest in
git remains the record of what is running.
