`loop` and `unstick`: a round that could not read every PR says so. When the
API call budget, the rate floor or a failed read left PRs unexamined, the round
still succeeded and `/healthz` stayed green, with the cause visible only in
the report on stdout, so a large backlog could be skipped round after round.
Such a round now logs one `WARN` line with the count and the first cause, and
`--metrics-addr` exposes `buzzsaw_loop_unread_prs` or
`buzzsaw_unstick_unread_prs`.
