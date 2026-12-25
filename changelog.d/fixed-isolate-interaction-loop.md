`queue run -isolate-failures` no longer loops forever on PRs that each pass
CI alone but fail together. Every green isolation group used to return its
members straight to the pool, so the pair was batched together again and
split again: one red batch plus two isolation builds per cycle, with neither
PR landing or being ejected, and every other PR in the red batch pulled off
the critical path each time. When every group of a split now builds green
alone, the members are stacked like a legacy bisect, so one lands and the
other fails on top of it and is ejected.
