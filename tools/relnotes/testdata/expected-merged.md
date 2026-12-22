# Buzzsaw v0.5.0 release notes

## Added

- `serve`: an example gauge is exported. This fixture stands in for a real
  user-visible change description: what changed, and why an operator cares.

- `serve`: a second example gauge is exported. The fixture extends the first
  one, to exercise merging a new entry into an existing category section.

## Fixed

- `serve`: an example cache bug is fixed. The fixture describes the operator
  visible symptom and the fix, as a real fragment would.

## Changed

- Every command: an example log line changed shape. The fixture documents a
  behavior change an operator must react to, in the wrapped prose style of
  the real fragments.
