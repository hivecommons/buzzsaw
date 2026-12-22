Releases: changelog fragments are now assembled by a real procedure instead
of accumulating with no consumer. `make release-notes VERSION=vX.Y.Z` folds
every `changelog.d/` fragment into `docs/release-notes-vX.Y.md` (grouped as
Added, Changed and Fixed) and deletes the consumed fragments, so a fragment
exists only between the PR that adds it and the release that consumes it; a
`vX.Y.Z` tag now also opens a GitHub release carrying those notes, and the
release job fails when the notes file is missing, so a tag cannot be cut
silently without notes. CI keeps the pipeline honest two ways: malformed
fragments (wrong name shape, unknown category, empty body) fail the build,
and any fragment that already existed at the latest `v*` tag fails it too,
because that means a release was cut without consuming it. An operator
running a `sha-<short>` image can finally read what changed since the last
release instead of finding an ever-growing `changelog.d/` and no notes. The
procedure, including who tags and what the tag triggers, is documented in
`docs/release.md`.
