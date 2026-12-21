# Contributing to Buzzsaw

Thanks for helping cut CI minutes.

## Workflow

1. Fork or branch from `main`. Never commit directly to `main`.
2. Keep pull requests small and focused. Titles start with an emoji: feature, bug fix, docs, proposal, breaking, other.
3. Sign every commit with the Developer Certificate of Origin: `git commit -s`.
4. Run `make check` (build, gofmt, vet, duplication check, tests) before pushing.
5. Add table-driven tests for new behavior. Use golden files under `testdata/` for output formats, and fake the GitHub client rather than calling the network.

## Conventions

- Go 1.24, standard library first.
- No magic numbers: name constants, and make tunables flags or environment variables with defaults.
- Estimates must be labeled `estimate` and measurements `measured` in all output.
- Do not use em or en dashes in code, docs or commit messages.

## Changelog fragments

Each user-visible change gets one changelog fragment in `changelog.d/`. Changes that users or operators cannot see do not get one.

- File name: `<category>-<slug>.md`. The categories in use are `added`, `changed` and `fixed`. The slug is lowercase words joined by hyphens, for example `fixed-history-write-errors.md`.
- Body: prose in the style of the existing fragments. Start with the component the change affects in backticks and a colon (for example ``serve`: `` or ``queue shadow`: ``). Say what changed and why, and name new flags, environment variables and metrics exactly as they appear in the code.
- Add the fragment in the same pull request as the change.

`buzzsaw unstick` classifies a missing or misnamed fragment as an `own-trivial` fault (see `docs/unstick.md`).

## Duplication check

`make lint` runs the pinned `dupl` tool on Go files, including tests, with a
30 AST token threshold. It reports new matches with their file and line ranges.
`.dupl-baseline` records existing matches by file path and source hash so
unrelated line shifts do not invalidate them.

When removing an existing duplicate, run `go run ./tools/checkdupl -print-baseline`
and remove the obsolete entries from `.dupl-baseline`. Fix any newly reported
matches by sharing the implementation where appropriate. Review baseline changes
alongside the source to make sure they only remove obsolete entries.

## Conduct

This project follows the [Code of Conduct](CODE_OF_CONDUCT.md).
