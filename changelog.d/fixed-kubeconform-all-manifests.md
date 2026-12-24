CI now validates every Deployment manifest under `deploy/` against the
Kubernetes schemas. The `deploy-manifest` job ran kubeconform on
`deploy/buzzsaw-serve.yaml` only, so a pull request that broke
`deploy/buzzsaw-queue.yaml` or `deploy/buzzsaw-loop.yaml` passed every check
and failed later at `kubectl apply`. No manifest content changed.
