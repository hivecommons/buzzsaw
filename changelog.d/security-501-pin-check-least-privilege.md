The `pin-check` workflow no longer holds `issues: write` on its
`pull_request` runs. The workflow level grant is now `contents: read`
only, and the drift-filing `gh issue` calls moved into a separate
`file-drift` job that carries `issues: write` at the job level and is
gated to the `schedule` and `workflow_dispatch` triggers, so no run
started by a pull request can write issues even if a future edit adds a
step ahead of the event guard (#501).
