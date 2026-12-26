A new `BuzzsawPanelStale` alert fires when one repo's panel stays stale,
which `/readyz` does not report while another repo is fresh. A configured repo
that has never computed now exports `buzzsaw_panel_state` and
`buzzsaw_panel_refresh_errors_total` too. Re-apply
`deploy/buzzsaw-alerts.yaml` to pick up the rule.
