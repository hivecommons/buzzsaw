`queue run` and `queue shadow` on `-forge github` (the default) now honor
`-admit-any-labels` and `-label-profile hive`. The GitHub adapter dropped the
admit-any label set on the floor and admitted on the `queue` label instead, so
those flags had no effect on which PRs were queued, while the Forgejo, Gitea
and GitLab adapters admitted on them. A PR carrying only a Hive stage label is
now admitted on GitHub as well, matching what the flag help and the merge
queue design document already promised.
