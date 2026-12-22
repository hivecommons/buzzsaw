package obs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq"
	"github.com/hivecommons/buzzsaw/internal/mergeq/fake"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

// Every successful write must count as one event and its bytes, so the
// audit trail's growth rate is visible from a scrape.
func TestRecorderCountsEventLogWrites(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		logs int // events written through Log
	}{
		{"no events", 0},
		{"one event", 1},
		{"many events", 7},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := fake.New("main", func() time.Time { return now }, 10*time.Minute)
			var buf bytes.Buffer
			rec := NewRecorder(f, &buf, "v")
			rec.Now = func() time.Time { return now }
			for i := 0; i < tc.logs; i++ {
				rec.Log(Event{Ev: EvStats, Detail: "line"})
			}
			if got := rec.EventLogWrites(); got != uint64(tc.logs) {
				t.Fatalf("EventLogWrites() = %d, want %d", got, tc.logs)
			}
			if got := rec.EventLogBytes(); got != uint64(buf.Len()) {
				t.Fatalf("EventLogBytes() = %d, want the buffer's %d bytes", got, buf.Len())
			}
			if got := rec.EventLogErrors(); got != 0 {
				t.Fatalf("EventLogErrors() = %d, want 0", got)
			}
			evs, _, err := Read(&buf)
			if err != nil {
				t.Fatal(err)
			}
			if len(evs) != tc.logs {
				t.Fatalf("read back %d events, want %d", len(evs), tc.logs)
			}
		})
	}
}

// A failed write counts as an error, never as an event or bytes.
func TestRecorderFailedWritesCountNothing(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	f := fake.New("main", func() time.Time { return now }, 10*time.Minute)
	w := &errWriter{err: errors.New("disk full")}
	rec := NewRecorder(f, w, "v")
	rec.Now = func() time.Time { return now }
	rec.Log(Event{Ev: EvStats})
	if got := rec.EventLogWrites(); got != 0 {
		t.Fatalf("EventLogWrites() = %d, want 0", got)
	}
	if got := rec.EventLogBytes(); got != 0 {
		t.Fatalf("EventLogBytes() = %d, want 0", got)
	}
	if got := rec.EventLogErrors(); got != 1 {
		t.Fatalf("EventLogErrors() = %d, want 1", got)
	}
}

// The exposition carries the write and byte counters per lane, next to the
// error counter, so a scrape answers how fast the event log is growing.
func TestEventLogWritesInSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	f := fake.New("main", clock, 10*time.Minute)
	var buf bytes.Buffer
	rec := NewRecorder(f, &buf, "v")
	rec.Now = clock
	q := mergeq.New(rec, mergeq.Config{Base: "main", BatchSize: 3, Depth: 2, MaxWait: time.Minute, Now: clock})
	enqueueTwo(f)
	tickFor(t, q, &now, 30*time.Minute)
	size := buf.Len() // Read drains the buffer, so capture its size first
	evs, _, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) == 0 {
		t.Fatal("the queue must have written events")
	}
	var sb strings.Builder
	q.Snapshot().WritePrometheus(&sb, "lane-1")
	for _, want := range []string{
		fmt.Sprintf("buzzsaw_queue_events_total{lane=%q} %d\n", "lane-1", len(evs)),
		fmt.Sprintf("buzzsaw_queue_event_log_bytes_total{lane=%q} %d\n", "lane-1", size),
	} {
		if !strings.Contains(sb.String(), want) {
			t.Fatalf("missing %q in\n%s", want, sb.String())
		}
	}
}

// In a multi-lane run each lane's queue sees its recorder through a lane
// wrapper; the event-log counters must survive that wrapping.
func TestEventLogWritesInPartitionedSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	f := fake.New("main", clock, 10*time.Minute)
	var buf bytes.Buffer
	rec := NewRecorder(f, &buf, "v")
	rec.Now = clock
	lanes := []mergeq.Lane{{Name: "a", Base: "main"}}
	p, err := mergeq.NewPartitionedFunc(func(mergeq.Lane) forge.Forge { return rec },
		mergeq.ByNumber(1), lanes,
		mergeq.Config{BatchSize: 3, Depth: 2, MaxWait: time.Minute, Now: clock})
	if err != nil {
		t.Fatal(err)
	}
	enqueueTwo(f)
	for i := 0; i < 30; i++ {
		now = now.Add(time.Minute)
		if err := p.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if rec.EventLogWrites() == 0 {
		t.Fatal("the queue must have written events")
	}
	var sb strings.Builder
	p.Queue(0).Snapshot().WritePrometheus(&sb, "a")
	for _, want := range []string{
		fmt.Sprintf("buzzsaw_queue_events_total{lane=%q} %d\n", "a", rec.EventLogWrites()),
		fmt.Sprintf("buzzsaw_queue_event_log_bytes_total{lane=%q} %d\n", "a", rec.EventLogBytes()),
	} {
		if !strings.Contains(sb.String(), want) {
			t.Fatalf("missing %q in\n%s", want, sb.String())
		}
	}
}
