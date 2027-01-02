GitLab queue batches and landings now wait for newly created batch and scratch
branches to become visible before reading or targeting them, using the existing
retry settings. This avoids intermittent branch validation failures from GitLab
hosts that register new branches asynchronously.
