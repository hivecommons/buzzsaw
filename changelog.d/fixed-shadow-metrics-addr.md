`queue shadow`: serve the metrics endpoint `-metrics-addr` promises. The
shadow path registered the flag but never read it, so a shadow run had no
endpoint, no error and no log line, and its only telemetry was the JSONL
event log and stderr tick errors: a shadow queue could tick-fail for hours
with nothing scrapeable, even though `tick_errors_total` exists precisely
for that. Shadow now serves every variant's snapshot on the requested
address through the same bind-retry listener `queue run` uses, one sample
per variant with the variant name as the `lane` label and each metric
family stated once, so all variants share one endpoint.
