The `--forge` flag of `buzzsaw unstick` and `buzzsaw loop` now lists only
`github`, the host those commands actually serve, and a forge a command
cannot serve is rejected at flag validation with the gap named (for example
`--forge gitlab is not supported by unstick yet (supported: github); the
merge queue supports it`) instead of passing flag parsing on the merge
queue's wider list and failing later at the adapter switch. The accepted
names come from one per-forge capability registry in
`internal/mergeq/forges`, which the tekton adapter's `--pr-source`
validation and flag help also read, so the merge queue's forge list, the
unstick and loop flags and the PR source names can no longer drift apart.
