`queue`, `unstick`: the Forgejo and GitLab adapters and the unstick GitHub
adapter now read every page of a commit's status or pipeline listing before
ruling on it. The Forgejo `RefStatus` read the combined commit status with the
server's default page, the GitLab `RefStatus` read one page of pipelines, and
the unstick `Checks` read one page each of check runs and statuses, so on a
commit with more checks than one page a failing or still-running signal past
that page was never seen: a merge queue batch whose first page was green could
be reported Success and land red, and the unstick rules could act on a partial
picture of a PR's checks. All three reads now page to the end of the listing,
and a listing too long to read within the page cap is an error instead of a
partial verdict, so the queue or the unstick round retries rather than ruling
on an incomplete read. The shared forge conformance suite gained a paging case
(`RefStatusReadsEveryStatusPage`) that serves a failing entry on page two of
the status listing, so every adapter, including a new one, must report it.
