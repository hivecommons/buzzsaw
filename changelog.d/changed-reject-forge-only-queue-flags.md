`queue run` and `queue shadow` now reject a per-forge flag the chosen
`-forge` ignores, with an error naming the flag, instead of running with the
option silently dropped: `-exclude-branches` and `-allow-forks` are GitHub
only, `-list-cache` and `-git-merge` are Forgejo and Gitea only, and GitHub
App auth stays GitHub only. A queue manifest carried from another forge (for
example `-git-merge` kept from a Forgejo deployment on a GitLab one) now
fails at startup instead of building batches differently from what was
asked. Runs that never set the mismatched flag are unchanged: an unset field
keeps meaning "forge default".
