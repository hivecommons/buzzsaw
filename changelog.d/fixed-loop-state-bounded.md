`loop`: the persisted guard state is bounded and measured. The state file
kept an entry for every PR it had ever seen and an append-only ledger of
every applied unstick action, so a long-lived loop grew it without limit and
nothing reported its size. Each round now drops entries for PRs that are no
longer open once their last activity is more than 30 days old (a merge is
still credited, because the ledger is separate), and ages the ledger out
after 90 days with a cap of 5000 entries. The file format is unchanged. The
`-metrics-addr` exposition gains three label-free gauges,
`buzzsaw_loop_state_entries`, `buzzsaw_loop_state_ledger_entries` and
`buzzsaw_loop_state_file_bytes`, present once a round has recorded them.
