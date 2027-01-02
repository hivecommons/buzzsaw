The serve-side retained stores (panel history, repo-stats and the capacity
detector state) are now written with an fsync of the temp file before the
rename and a sync of the directory after it, the treatment the loop state
file already had. Before this change a node-level crash (power loss,
kernel panic, hypervisor failure) could drop the page cache before a
freshly renamed store file's data blocks reached the cache PVC's backing
storage, leaving a zero-length or partial file that the next start
discards as unreadable: the retained seven-day trend and the live throttle
samples, the part the documented backfill cannot re-derive, were lost
even though the PVC existed to keep them. All persisted stores now share
one durable write helper (internal/durable), so a future store cannot
silently miss the guarantee.
