package mergeq_test

import (
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq"
	"github.com/hivecommons/buzzsaw/internal/mergeq/fake"
)

// WriteSnapshots states each metric family once and writes one labelled
// sample per queue, so independent queues can share one endpoint the way a
// partitioned queue's lanes do. Concatenated single-queue expositions would
// repeat every HELP and TYPE line, which the Prometheus text parser rejects.
func TestWriteSnapshotsSharesOneEndpoint(t *testing.T) {
	cases := []struct {
		name  string
		names []string
	}{
		{name: "one queue", names: []string{"B6D5f0"}},
		{name: "two queues", names: []string{"B6D5f0", "B1D4f0"}},
		{name: "three queues", names: []string{"B6D5f0", "B1D4f0", "B6D5f0.02"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var snaps []mergeq.NamedSnapshot
			for _, name := range tc.names {
				c := &clock{t: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
				f := fake.New(base, c.now, ciDelay)
				q := mergeq.New(f, mergeq.Config{Base: base, BatchSize: 1, Depth: 1, MaxWait: time.Minute, Now: c.now})
				addQueued(f, 1, map[string]string{"f": "x"}, 0)
				run(t, q, c, 20*time.Minute)
				if s := q.Stats(); s.Landed != 1 {
					t.Fatalf("queue %s landed %d PRs, want 1", name, s.Landed)
				}
				snaps = append(snaps, mergeq.NamedSnapshot{Name: name, Snap: q.Snapshot()})
			}
			var sb strings.Builder
			mergeq.WriteSnapshots(&sb, snaps...)
			out := sb.String()
			if n := strings.Count(out, "# HELP buzzsaw_queue_landed_total"); n != 1 {
				t.Errorf("landed_total HELP stated %d times, want 1:\n%s", n, out)
			}
			for _, name := range tc.names {
				if !strings.Contains(out, `buzzsaw_queue_landed_total{lane="`+name+`"} 1`) {
					t.Errorf("missing sample for queue %q in:\n%s", name, out)
				}
			}
		})
	}
}
