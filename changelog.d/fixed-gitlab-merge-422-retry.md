`queue`: the GitLab adapter now retries a merge refused with HTTP 422. Current
GitLab answers `Branch cannot be merged` with a 422 where older versions used a
406, and it can do so for a moment after reporting the merge request as
mergeable. The adapter retried only 405 and 406, so on a current GitLab that
brief refusal failed building or landing the batch. A 422 that outlasts the
retries is now handled like the other refusals: a conflict for the member, or
a moved base when landing.
