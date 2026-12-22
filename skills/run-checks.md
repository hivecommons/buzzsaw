# Run the repository checks

Use this before pushing a change.

1. Run `make fmt` to format Go files.
2. Run `make check` (build, gofmt, vet, duplication check, tests).
3. Fix any failure and rerun until it passes.

A duplication check failure reports new matches against `.dupl-baseline`; see
the "Duplication check" section in `CONTRIBUTING.md` for what a new match
means and how to update the baseline.
