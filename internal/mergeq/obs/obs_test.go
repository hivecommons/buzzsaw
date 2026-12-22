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
	"github.com/hivecommons/buzzsaw/internal/mergeq/review"
)

func TestRecorderAndSummary(t *testing.T) {
	now := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	f := fake.New("main", clock, 10*time.Minute)
	var buf bytes.Buffer
	rec := NewRecorder(f, &buf, "v")
	rec.Now = clock
	q := mergeq.New(rec, mergeq.Config{Base: "main", BatchSize: 3, Depth: 2, MaxWait: time.Minute, Now: clock})
	for i := 1; i <= 3; i++ {
		f.AddPR(i, "main", map[string]string{string(rune('a' + i)): "x"}, 0)
		f.Enqueue(i)
	}
	tickFor(t, q, &now, 30*time.Minute)
	evs, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	s := Summarize(evs, "v", 100)
	if s.Admitted != 3 || s.Merged != 3 || s.Builds != 1 || s.AvgBatch != 3 || s.ExtraMinPerM < 33 || s.ExtraMinPerM > 34 {
		t.Fatalf("unexpected summary %+v", s)
	}
	if s.TTMp50 < 10*time.Minute {
		t.Fatalf("time to merge must include CI: %v", s.TTMp50)
	}
}

// enqueueTwo adds two disjoint PRs to f and enqueues them.
func enqueueTwo(f *fake.Forge) {
	for i := 1; i <= 2; i++ {
		f.AddPR(i, "main", map[string]string{fmt.Sprintf("f%d", i): "x"}, 0)
		f.Enqueue(i)
	}
}

// tickFor ticks q every 30 seconds of the fake clock *now for d.
func tickFor(t *testing.T, q *mergeq.Queue, now *time.Time, d time.Duration) {
	t.Helper()
	for end := now.Add(d); now.Before(end); *now = now.Add(30 * time.Second) {
		if err := q.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

// The merge notice outcome is an event: a posted notice is a comment event
// with ok, a lost one carries the error and is reported through
// CommentErrLog, and the landing stands either way.
func TestRecorderRecordsCommentOutcome(t *testing.T) {
	commentErr := errors.New("403 Resource not accessible by integration")
	tests := []struct {
		name string
		fail bool
	}{
		{"notice posted", false},
		{"notice lost", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
			clock := func() time.Time { return now }
			f := fake.New("main", clock, 10*time.Minute)
			if tc.fail {
				f.CommentErr = commentErr
			}
			var buf bytes.Buffer
			rec := NewRecorder(f, &buf, "v")
			rec.Now = clock
			var lines []string
			rec.CommentErrLog = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
			q := mergeq.New(rec, mergeq.Config{Base: "main", BatchSize: 1, Depth: 1, MaxWait: time.Minute, Now: clock})
			f.AddPR(1, "main", map[string]string{"f": "x"}, 0)
			f.Enqueue(1)
			tickFor(t, q, &now, 30*time.Minute)
			if !f.Merged(1, "main") {
				t.Fatal("a failed notice must not roll back the landing")
			}
			evs, err := Read(&buf)
			if err != nil {
				t.Fatal(err)
			}
			var comment, land bool
			for _, e := range evs {
				switch e.Ev {
				case EvComment:
					comment = true
					if e.PR != 1 || e.OK != !tc.fail {
						t.Fatalf("comment event = %+v, want PR 1 with ok %v", e, !tc.fail)
					}
					if tc.fail && e.Detail != commentErr.Error() {
						t.Fatalf("comment event detail = %q, want the error", e.Detail)
					}
					if !tc.fail && e.Detail != "" {
						t.Fatalf("comment event detail = %q, want empty", e.Detail)
					}
				case EvLand:
					land = true
				}
			}
			if !comment || !land {
				t.Fatalf("want a comment and a land event, got %+v", evs)
			}
			wantLost := 0
			if tc.fail {
				wantLost = 1
				if len(lines) != 1 || !strings.Contains(lines[0], "v") || !strings.Contains(lines[0], "#1") || !strings.Contains(lines[0], commentErr.Error()) {
					t.Fatalf("comment failure must be reported once naming variant, PR and error, got %q", lines)
				}
			} else if len(lines) != 0 {
				t.Fatalf("a posted notice must not be reported, got %q", lines)
			}
			if s := Summarize(evs, "v", 100); s.CommentLost != wantLost {
				t.Fatalf("summary CommentLost = %d, want %d", s.CommentLost, wantLost)
			}
			if got := q.Stats().LandCommentErrors; got != wantLost {
				t.Fatalf("Stats.LandCommentErrors = %d, want %d", got, wantLost)
			}
		})
	}
}

func TestPercentileRule(t *testing.T) {
	four := []time.Duration{40 * time.Second, 10 * time.Second, 30 * time.Second, 20 * time.Second}
	tests := []struct {
		name string
		d    []time.Duration
		p    int
		want time.Duration
	}{
		{"p50 of 4 is the 2nd value", four, 50, 20 * time.Second},
		{"p90 of 4 is the 4th value", four, 90, 40 * time.Second},
		{"empty is zero", nil, 50, 0},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := Percentile(tc.d, tc.p); got != tc.want {
				t.Fatalf("Percentile(%v, %d) = %v, want %v", tc.d, tc.p, got, tc.want)
			}
		})
	}
}

// A review gate read failure fails the queue open: the landing stands, the
// queue's counter counts every tick, and the recorder reports the first
// failure and then at most one a minute through ErrLog and a gate event, so
// a hive that is down all night cannot flood stderr or the audit trail.
func TestRecorderRecordsReviewGateFailure(t *testing.T) {
	gateErr := errors.New("401 token expired")
	now := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	f := fake.New("main", clock, 10*time.Minute)
	g := review.NewFake()
	g.SetError(gateErr)
	var buf bytes.Buffer
	rec := NewRecorder(f, &buf, "v")
	rec.Now = clock
	var lines []string
	rec.ErrLog = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	q := mergeq.New(rec, mergeq.Config{Base: "main", BatchSize: 1, Depth: 1, MaxWait: time.Minute, Now: clock, Review: g})
	f.AddPR(1, "main", map[string]string{"f": "x"}, 0)
	f.Enqueue(1)
	tickFor(t, q, &now, 12*time.Minute)
	if !f.Merged(1, "main") {
		t.Fatal("a gate failure must fail open and keep the queue merging")
	}
	if got := q.Stats().ReviewGateErrors; got != 24 {
		t.Fatalf("Stats.ReviewGateErrors = %d, want one per tick (24)", got)
	}
	evs, err := Read(&buf)
	if err != nil {
		t.Fatal(err)
	}
	var gate int
	for _, e := range evs {
		if e.Ev != EvGate {
			continue
		}
		gate++
		if e.OK || e.Detail != gateErr.Error() {
			t.Fatalf("gate event = %+v, want ok false with the error", e)
		}
	}
	if gate != 12 {
		t.Fatalf("gate events = %d, want 12 (the first failure, then one per minute)", gate)
	}
	if len(lines) != 12 || !strings.Contains(lines[0], "v") || !strings.Contains(lines[0], gateErr.Error()) {
		t.Fatalf("gate failure must be reported once a minute naming variant and error, got %q", lines)
	}
	if s := Summarize(evs, "v", 100); s.GateErrors != 12 {
		t.Fatalf("summary GateErrors = %d, want 12", s.GateErrors)
	}
}
