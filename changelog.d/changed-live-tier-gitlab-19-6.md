The live conformance tier now runs against GitLab CE 19.6 instead of GitLab
CE 17.11, which no longer receives security fixes. The image is pinned by
tag and digest (19.6.4-ce.0, measured from Docker Hub on 2026-12-30), and the
tested-version table in docs/forges.md names the new line.
