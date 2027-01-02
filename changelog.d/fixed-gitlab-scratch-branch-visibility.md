GitLab queue batches and landings now wait for a new scratch branch to become
visible before opening its merge request, using the existing mergeability retry
budget. This avoids intermittent source branch validation failures from GitLab
hosts that register new branches asynchronously.
