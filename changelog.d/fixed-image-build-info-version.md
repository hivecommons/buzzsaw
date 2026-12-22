The image workflow now stamps the binary it builds with the same version
the image tag carries (the `v*` tag name on tag builds, `sha-<short>` on
main pushes), via `-X` on `internal/version.Version`. Every published image
previously reported `0.1.0-dev` in `buzzsaw_build_info{version}`, because
the build step passed no `-X`, so a scrape could not tell which release was
serving and a silent stale-image deploy was undetectable from inside the
cluster. An operator applying a new pinned image can now verify the rollout
landed by scraping `/metrics` and checking the version label matches the
tag applied; `deploy/buzzsaw-serve.yaml` documents the port-forward steps.
