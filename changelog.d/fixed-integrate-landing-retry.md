The integration lane (`queue run -integrate`) no longer abandons a green build
when landing it on the trunk fails for a reason other than a moved trunk, such
as a 5xx answer or a Forgejo mergeability check that is still computing. It
keeps the temporary branch and retries the landing on the next tick, as the
queue does, instead of leaking the branch until the next restart and spending
another CI build on the same lane tips.
