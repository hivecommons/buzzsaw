`queue report`: a truncated event log is now visible in the report. The
reader of the JSON-lines audit trail silently dropped every line it could
not parse, so a torn trailing write (a run killed mid-write), a partially
copied rotated file or rotated files joined by hand produced a report that
understated merges and builds with no signal, exactly for the run that
crashed and got checked. `obs.Read` now returns how many lines it skipped,
`queue report` prints a footer naming the file and the skipped count, and
the queueload testbed no longer discards the reader's error.
