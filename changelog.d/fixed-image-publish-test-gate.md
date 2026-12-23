Container images are now published only after CI passes. The separate `image`
workflow ran in parallel with `ci` on every push to `main`, so a commit with
failing tests still got a `sha-<short>` image, and `v*` tag pushes did not run
`ci` at all, so release images were never tested. Publishing now lives in the
`ci` workflow as the `publish-image` job, which needs `build-test-lint` to
succeed on the same ref, and `ci` now also runs on `v*` tag pushes. Image tags
and the registry (`ghcr.io/hivecommons/buzzsaw`) are unchanged.
