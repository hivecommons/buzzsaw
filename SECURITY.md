# Security Policy

## Reporting a vulnerability

Please do not open a public issue. Use GitHub private vulnerability reporting on this repository (Security tab, "Report a vulnerability").

We aim to acknowledge reports within 5 business days.

## Handling tokens

Buzzsaw reads a GitHub token from `GH_TOKEN` or `gh auth token`. It never writes the token to the cache, logs or output. `buzzsaw serve` binds to localhost by default and only needs read access (`actions:read`, `pull_requests:read`).

That read scope is enough for the default configuration. Enabling capacity issue filing (`--capacity-file-issues` or `BUZZSAW_CAPACITY_FILE_ISSUES=true`) adds an issue-writing path: the token then needs `issues:write` on the repository named by `--capacity-issue-repo` (default `hivecommons/hive`), or a separate `BUZZSAW_CAPACITY_TOKEN` with that scope. Filing is a dry run unless enabled. See `docs/capacity-detection.md` for the full behavior and settings.
