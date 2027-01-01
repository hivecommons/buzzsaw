The deploy manifests pin `v0.6.0`, the first release built after the
first-reconcile readiness fix (PR #470). On the previous pin,
`sha-7cccb60`, `/healthz` could return 200 before any reconcile
succeeded, so a queue or loop rollout could look ready while nothing had
reconciled, and `deploy/README.md` told an operator to bump the pin by
hand before applying either manifest. The pin now names a reviewed
release, as the ROADMAP's release lane asks, and the Hive shadow soak
that [#439](https://github.com/hivecommons/buzzsaw/issues/439) starts
with can apply `deploy/buzzsaw-queue.yaml` as pinned.
`TestDeployManifestsPinOneImage` rejects `sha-7cccb60` as a pin, so a
rollback cannot re-commit it silently; the roll-back steps in
`deploy/README.md` route it to the set-image path instead.
