`queue`: an explicit `-exclude-branches=""` on the GitHub forge now disables
the prefix list, as the flag help documents. The flag wiring collapsed an
empty value to a nil list, which the adapter read as "use the defaults"
(`sync/`, `topup/`), so an operator who asked for no excluded prefixes still
got forward-merge PRs silently skipped. An unset flag keeps the defaults.
