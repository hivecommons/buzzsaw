The deploy manifest is now validated in CI. `deploy/buzzsaw-serve.yaml`
pins the served image by hand (`sha-<short>` from the image workflow), but
no check ever looked at it: a pull request that broke the deployment
artifact, an invalid manifest, a renamed `serve` flag in `args`, or a pin to
a tag that was never published, passed every check and only failed later at
`kubectl apply` or as an `ImagePullBackOff` on rollout (the pin to
`sha-e3e6378`, whose image build had failed, shipped exactly this way). The
`ci` workflow gains a `deploy-manifest` job that validates the manifest
against the Kubernetes schemas with kubeconform, resolves the pinned tag
against the ghcr registry API, and verifies the pinned short sha is a
commit reachable from `main`. No manifest content changed.
