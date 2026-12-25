`queue`: the GitHub adapter now reads every page of a commit's status and
check-run listings before ruling a batch green. `RefStatus` fetched the
combined commit status with GitHub's default page size (30 statuses, no page
parameter) and the check-run listing without a page parameter (at most 100
runs), so on a commit with a large matrix a failing or still-running signal
past the first page was never seen: a batch whose page one was all green was
reported Success and landed, and a required check that sat on a later page
kept its batch pending forever. Both listings, and the check-suite listing
behind the cancelled-run rule, are now paged to the end; the combined state
GitHub rolls up over every status is consulted as the last word on the status
half of a verdict; and a listing too long to read within the page cap is a
tick error instead of a green verdict, so the queue retries rather than
landing on a partial read.
