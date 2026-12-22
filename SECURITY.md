# Security Policy

## Reporting a vulnerability

Please do not open a public issue. Use GitHub private vulnerability reporting on this repository (Security tab, "Report a vulnerability").

We aim to acknowledge reports within 5 business days.

## Handling tokens

Buzzsaw reads a GitHub token from `GH_TOKEN` or `gh auth token`. It never writes the token to the cache, logs or output. `buzzsaw serve` binds to localhost by default and only needs read access (`actions:read`, `pull_requests:read`).

## Published images

The image workflow publishes `ghcr.io/hivecommons/buzzsaw` with provenance and SBOM attestations (`docker buildx build --provenance=mode=max --sbom=true`), and scans the pushed image with trivy before finishing, failing on fixable critical CVEs. To verify a tag yourself, check its attestations and source revision with `docker buildx imagetools inspect ghcr.io/hivecommons/buzzsaw:<tag>`, and scan the digest it reports with `trivy image ghcr.io/hivecommons/buzzsaw@sha256:<digest>`.
