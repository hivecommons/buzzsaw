`queue shadow -head-checks` reads every page of a PR head's commit statuses
and check runs, so a named check past the first status page or the fifth
check-run page now decides whether the PR is admitted.
