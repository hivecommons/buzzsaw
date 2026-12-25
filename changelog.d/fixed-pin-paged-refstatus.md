The deploy manifests now pin `sha-9c5e8c0`. The previous pin, `sha-105b2f2`,
and every release tag through `v0.5.0` run a queue that reads only the first
page of a commit's statuses and check runs, so it can land a batch with a
failing check on a later page. Re-apply the manifests to pick up the fix.
