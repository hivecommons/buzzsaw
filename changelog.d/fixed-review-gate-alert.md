A new `BuzzsawQueueReviewGateFailingOpen` alert fires when the queue has been
unable to read the review gate for 15 minutes. The queue fails open during such
an outage, so PRs land without the review check while every tick still
succeeds. Re-apply `deploy/buzzsaw-alerts.yaml` to pick up the rule.
