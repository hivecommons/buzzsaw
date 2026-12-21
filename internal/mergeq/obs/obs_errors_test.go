package obs

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq"
	"github.com/hivecommons/buzzsaw/internal/mergeq/fake"
)

// errWriter accepts ok writes and then fails every write with err, counting
// every call, so a test can tell attempted writes from failed ones.
type errWriter struct {
	ok     int
	writes int
	err    error
}

func (w *errWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.ok > 0 {
		w.ok--
		return len(p), nil
	}
	return 0, w.err
}

func TestRecorderCountsEventLogWriteErrors(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name    string
		ok      int // writes that succeed before the writer fails
		logs    int // events written through Log
		wantErr uint64
	}{
		{"every write fails", 0, 3, 3},
		{"fails after the first event", 1, 3, 2},
		{"nothing fails", 3, 3, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := fake.New("main", func() time.Time { return now }, 10*time.Minute)
			w := &errWriter{ok: tc.ok, err: errors.New("disk full")}
			rec := NewRecorder(f, w, "v")
			rec.Now = func() time.Time { return now }
			for i := 0; i < tc.logs; i++ {
				rec.Log(Event{Ev: EvStats, Detail: "line"})
			}
			if w.writes != tc.logs {
				t.Fatalf("writer saw %d writes, want %d", w.writes, tc.logs)
			}
			if got := rec.EventLogErrors(); got != tc.wantErr {
				t.Fatalf("EventLogErrors() = %d, want %d", got, tc.wantErr)
			}
		})
	}
}

// A failed write must not end the log: once the writer recovers, later events
// are written again (a json.Encoder would keep returning the first error).
func TestRecorderEventLogRecoversAfterWriteError(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	f := fake.New("main", func() time.Time { return now }, 10*time.Minute)
	w := &flakyWriter{fail: true}
	rec := NewRecorder(f, w, "v")
	rec.Now = func() time.Time { return now }
	rec.Log(Event{Ev: EvStats, Detail: "lost"})
	w.fail = false
	rec.Log(Event{Ev: EvStats, Detail: "kept"})
	if got := rec.EventLogErrors(); got != 1 {
		t.Fatalf("EventLogErrors() = %d, want 1", got)
	}
	evs, err := Read(&w.buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || evs[0].Detail != "kept" {
		t.Fatalf("the event after the failure must be written, got %+v", evs)
	}
}

// flakyWriter fails every write while fail is set and buffers the rest.
type flakyWriter struct {
	fail bool
	buf  bytes.Buffer
}

func (w *flakyWriter) Write(p []byte) (int, error) {
	if w.fail {
		return 0, errors.New("disk full")
	}
	return w.buf.Write(p)
}

func TestRecorderEventLogErrorRateLimit(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	f := fake.New("main", clock, 10*time.Minute)
	w := &errWriter{err: errors.New("disk full")}
	rec := NewRecorder(f, w, "v")
	rec.Now = clock
	var lines []string
	rec.ErrLog = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	rec.Log(Event{Ev: EvStats}) // first failure: reported at once
	rec.Log(Event{Ev: EvStats}) // within a minute: counted, not reported
	if len(lines) != 1 || !strings.Contains(lines[0], "v") || !strings.Contains(lines[0], "disk full") {
		t.Fatalf("first failure must report variant and error once, got %q", lines)
	}
	now = now.Add(eventErrEvery) // past the window: the next failure reports again
	rec.Log(Event{Ev: EvStats})
	if len(lines) != 2 {
		t.Fatalf("a failure after the window must report again, got %d lines: %q", len(lines), lines)
	}
	if got := rec.EventLogErrors(); got != 3 {
		t.Fatalf("EventLogErrors() = %d, want 3 (every failure counts)", got)
	}
}

func TestEventLogErrorsInSnapshot(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	f := fake.New("main", clock, 10*time.Minute)
	w := &errWriter{err: errors.New("disk full")}
	rec := NewRecorder(f, w, "v")
	rec.Now = clock
	q := mergeq.New(rec, mergeq.Config{Base: "main", BatchSize: 3, Depth: 2, MaxWait: time.Minute, Now: clock})
	for i := 1; i <= 2; i++ {
		f.AddPR(i, "main", map[string]string{fmt.Sprintf("f%d", i): "x"}, 0)
		f.Enqueue(i)
	}
	tickFor(t, q, &now, 30*time.Minute)
	if w.writes == 0 {
		t.Fatal("the queue must have attempted event writes")
	}
	if got := rec.EventLogErrors(); got != uint64(w.writes) {
		t.Fatalf("EventLogErrors() = %d, want %d (every write failed)", got, w.writes)
	}
	var sb strings.Builder
	q.Snapshot().WritePrometheus(&sb, "lane-1")
	want := fmt.Sprintf("buzzsaw_queue_event_log_errors_total{lane=%q} %d\n", "lane-1", w.writes)
	if !strings.Contains(sb.String(), want) {
		t.Fatalf("missing %q in\n%s", want, sb.String())
	}
}

func TestRecorderCountsEventLogWrites(t *testing.T) {
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		ok         int // writes that succeed before the writer fails
		logs       int
		wantEvents uint64
	}{
		{"all written", 3, 3, 3},
		{"failed writes are not counted", 1, 3, 1},
		{"none", 0, 0, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f := fake.New("main", func() time.Time { return now }, 10*time.Minute)
			var buf bytes.Buffer
			var w interface{ Write([]byte) (int, error) } = &buf
			if tc.ok < tc.logs {
				w = &errWriter{ok: tc.ok, err: errors.New("disk full")}
			}
			rec := NewRecorder(f, w, "v")
			rec.Now = func() time.Time { return now }
			for i := 0; i < tc.logs; i++ {
				rec.Log(Event{Ev: EvStats})
			}
			events, nbytes := rec.EventLogWrites()
			if events != tc.wantEvents {
				t.Fatalf("events = %d, want %d", events, tc.wantEvents)
			}
			if tc.ok >= tc.logs && nbytes != uint64(buf.Len()) {
				t.Fatalf("bytes = %d, want %d", nbytes, buf.Len())
			}
			if tc.wantEvents == 0 && nbytes != 0 {
				t.Fatalf("bytes = %d, want 0", nbytes)
			}
		})
	}
}
