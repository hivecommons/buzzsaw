The `tekton-live` CI job now runs its kind node image and the test recipe's
`busybox` step image pinned by digest, and the weekly `pin-check` watch
re-resolves both, reading `test/live/tekton.yaml` alongside the workflow
files. Whoever can move an upstream tag on Docker Hub could otherwise change
what the job runs on pull requests without the change appearing in a reviewed
diff: the node image relied on kind's built-in default and the recipe's step
image was pulled by mutable tag.
