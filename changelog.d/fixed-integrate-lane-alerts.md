`BuzzsawQueueTickErrors` and `BuzzsawQueueStuck` now also watch the
integration lane (`queue run -integrate`). A failing integration lane
previously raised no alert while lanes kept landing on their own branches and
nothing reached the trunk. Re-apply `deploy/buzzsaw-alerts.yaml` to pick up
the new expressions.
