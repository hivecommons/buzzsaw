- Dependabot now also monitors the `gomod` ecosystem. `.github/dependabot.yml`
  previously watched only `github-actions` and `docker`, so an advisory
  against a Go dependency (for example `gopkg.in/yaml.v3`, which parses
  configuration and webhook payloads) raised no alert and opened no automated
  update PR. The new weekly `gomod` entry matches the existing schedules and
  closes that gap.
