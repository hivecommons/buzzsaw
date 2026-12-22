# Release procedure

This is how a Buzzsaw release is cut, who does what, and what the tag
triggers. Every user-visible change carries a fragment under `changelog.d/`
(see `CONTRIBUTING.md`); a release assembles those fragments into notes,
tags the tree, and the tag workflows publish the image and the GitHub
release.

## Cutting a release

A maintainer cuts a release from `main`:

1. Pick the version `vX.Y.Z` (semver: breaking change raises X, new
   behavior raises Y, fixes only raise Z).
2. Run `make release-notes VERSION=vX.Y.Z`. The `tools/relnotes` command
   folds every `changelog.d/` fragment into `docs/release-notes-vX.Y.md`,
   grouped as Added, Changed and Fixed, and deletes the consumed
   fragments. A `.0` patch release names the file after the release line
   (`v0.5.0` folds into `release-notes-v0.5.md`, like the existing v0.3
   and v0.4 notes); a patch release such as `v0.5.1` keeps the full
   version in the file name. Use `-dry-run` to preview the plan.
3. Read the assembled notes, edit them for flow if needed (the fragments
   are grouped, not rewritten), and commit the notes file together with
   the fragment deletions.
4. If more fragments land before the tag, run the target again on the
   same version: the new fragments merge into the existing sections, so
   nothing is lost. Re-read and commit as before.
5. Tag and push: `git tag vX.Y.Z && git push origin vX.Y.Z`.

## What the tag triggers

- The image workflow builds and pushes `ghcr.io/hivecommons/buzzsaw:X.Y.Z`
  alongside the `sha-<short>` image.
- The image workflow's release job opens the GitHub release for the tag
  with `docs/release-notes-vX.Y.md` as its body. The job fails when the
  notes file is missing, so a tag cannot be cut silently without notes:
  assemble first, then tag.

## Safeguards

- `go run ./tools/relnotes -check` (CI, and `make check-fragments`)
  rejects malformed fragments: wrong file name shape, an unknown
  category, or an empty body.
- `go run ./tools/relnotes -drift` (CI, and `make check-fragments`)
  fails when a fragment already existed at the latest `v*` tag. Assembling
  a release deletes every fragment, so a fragment present in a tag's tree
  survived that release unconsumed, and the next release must fold it in.
