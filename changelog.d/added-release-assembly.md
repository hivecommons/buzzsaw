Releases: changelog fragments now have an assembly step, and `v*` tags cut
a GitHub release. `make changelog VERSION=vX.Y.Z` folds every
`changelog.d/` fragment into `docs/release-notes-vX.Y.md` (grouped into
Added, Changed and Fixed sections; a patch release gets its own
`docs/release-notes-vX.Y.Z.md`) and deletes the fragments it consumed,
so the notes an operator reads between releases can no longer rot unseen in
the fragment directory. `make lint` now fails when a fragment is misnamed,
empty, or still present from before the latest `v*` tag, which keeps
unconsumed notes visible in CI instead of silent. Pushing a `v*` tag now
also creates the GitHub release for it: the body is the checked-in notes
file when the release PR landed before the tag, and otherwise the same
assembly run on the fragments in the tag, and the job fails when neither
exists. The procedure is documented in `docs/release.md`.
