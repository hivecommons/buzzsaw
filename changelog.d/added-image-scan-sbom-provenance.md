Published images now ship with verification safeguards. Image publishing
built the binary and pushed to ghcr with plain `docker build` and
`docker push`, so an operator deploying `ghcr.io/hivecommons/buzzsaw` could
verify neither that the image was built from the claimed source revision nor
its known-CVE status at publication time. Publishing (now the
`publish-image` job in `ci.yml`) builds with
`docker buildx build --provenance=mode=max --sbom=true`, so every `sha-<short>`
and `v*` tag carries provenance and SBOM attestations an operator can inspect
with `docker buildx imagetools inspect`, and it scans the pushed image with a
digest-pinned trivy, failing the job when the image has a fixable
critical CVE. The current published image scans clean (measured, trivy
0.77.0), so the new gate does not change today's publish outcome.
