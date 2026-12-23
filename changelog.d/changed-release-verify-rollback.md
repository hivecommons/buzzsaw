The pinned-image deploy now has a documented release loop:
`deploy/README.md` covers picking the image tag (a `v*` release tag when
one exists, else the `sha-<short>` tag of the `main` commit), bumping the
pin in `deploy/buzzsaw-serve.yaml`, applying and waiting for the rollout,
verifying the new release is serving, and rolling back by reverting the
pin. To make that verification meaningful, the `publish-image` job now stamps
the built binary's version with the same tag it publishes the image under,
so `/metrics` reports `buzzsaw_build_info{version="<tag>"}` for the
deployed release instead of the build default; `buzzsaw version` inside the
image reports the same.
