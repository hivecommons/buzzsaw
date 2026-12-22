package mergeq_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq"
	"github.com/hivecommons/buzzsaw/internal/mergeq/review"
)

func TestReviewPendingPRsStayQueuedUntilReviewed(t *testing.T) {
	g := review.NewFake()
	f, q, c := setupCfg(mergeq.Config{BatchSize: 2, Depth: 2, MaxWait: time.Minute, Review: g})
	heads := map[int]string{}
	for i := 1; i <= 3; i++ {
		heads[i] = f.AddPR(i, base, map[string]string{fmt.Sprintf("f%d", i): "x"}, 0)
		f.Enqueue(i)
	}
	g.Set(review.Entry{Number: 1, HeadSHA: heads[1], State: review.Ready})
	g.Set(review.Entry{Number: 2, HeadSHA: heads[2], State: review.Pending})
	g.SetCapacity(review.Capacity{HeadroomPct: 7, MinHeadroomPct: 10, Throttled: true, FreeSlots: review.Unknown})

	run(t, q, c, 20*time.Minute)
	if !f.Merged(1, base) || f.Merged(2, base) || f.Merged(3, base) {
		t.Fatalf("only the reviewed PR may merge")
	}
	if f.Failed(2) || f.Failed(3) {
		t.Fatal("review waiting must never eject")
	}
	s := q.Snapshot()
	if s.ReviewPending != 1 || s.ReviewThrottled != 1 || s.ReviewHeadroomPct != 7 || s.Stats.Ejected != 0 {
		t.Fatalf("snapshot %+v", s)
	}
	if s.ReviewOldestWait < 19*time.Minute {
		t.Fatalf("oldest review wait %v", s.ReviewOldestWait)
	}
	buildsBefore := f.Builds()

	g.Set(review.Entry{Number: 2, HeadSHA: heads[2], State: review.Ready})
	g.Set(review.Entry{Number: 3, HeadSHA: heads[3], State: review.Ready})
	run(t, q, c, 20*time.Minute)
	if !f.Merged(2, base) || !f.Merged(3, base) {
		t.Fatal("reviewed PRs should merge")
	}
	if f.Builds() != buildsBefore+1 {
		t.Fatalf("one batch for both, builds %d -> %d", buildsBefore, f.Builds())
	}
	s = q.Snapshot()
	if s.Stats.ReviewWaits != 2 || s.ReviewMeanWait < 19*time.Minute || s.ReviewPending != 0 {
		t.Fatalf("wait metrics %+v", s)
	}
	var sb strings.Builder
	s.WritePrometheus(&sb, "")
	if !strings.Contains(sb.String(), "buzzsaw_queue_review_throttled 0") {
		t.Fatal("review metrics missing from exposition")
	}
}

func TestReviewOnOldHeadDoesNotCount(t *testing.T) {
	g := review.NewFake()
	f, q, c := setupCfg(mergeq.Config{BatchSize: 1, Depth: 1, Review: g})
	old := f.AddPR(1, base, map[string]string{"a": "1"}, 0)
	f.Enqueue(1)
	g.Set(review.Entry{Number: 1, HeadSHA: old, State: review.Ready})
	f.Push(1, map[string]string{"a": "2"})
	run(t, q, c, 10*time.Minute)
	if f.Merged(1, base) || f.Builds() != 0 {
		t.Fatal("a verdict on a superseded head must not admit the new head")
	}
}

func TestReviewGateErrorFailsOpen(t *testing.T) {
	g := review.NewFake()
	g.SetError(errors.New("hive down"))
	f, q, c := setupCfg(mergeq.Config{BatchSize: 1, Depth: 1, Review: g})
	addQueued(f, 1, map[string]string{"a": "1"}, 0)
	run(t, q, c, 20*time.Minute)
	if !f.Merged(1, base) || q.Stats().ReviewGateErrors == 0 {
		t.Fatalf("queue must keep merging when the gate is down: %+v", q.Stats())
	}
}

func TestReviewGateErrorReportsCauseRateLimited(t *testing.T) {
	cause := errors.New("hive down")
	g := review.NewFake()
	g.SetError(cause)
	f, q, c := setupCfg(mergeq.Config{BatchSize: 1, Depth: 1, Review: g})
	addQueued(f, 1, map[string]string{"a": "1"}, 0)
	var got []error
	q.ReviewGateErrLog = func(err error) { got = append(got, err) }

	// Two failing ticks inside one window report once, with the cause.
	run(t, q, c, time.Minute)
	if len(got) != 1 || !errors.Is(got[0], cause) {
		t.Fatalf("first failure must report the cause once per window, got %v", got)
	}
	// A failing tick past the window reports again.
	c.t = c.t.Add(time.Minute)
	if err := q.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("a failure past the window must report again, got %v", got)
	}
	// A successful read resets the window, so the first failure of the next
	// outage is reported at once.
	g.SetError(nil)
	if err := q.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("a successful read reports nothing, got %v", got)
	}
	next := errors.New("token rejected")
	g.SetError(next)
	if err := q.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || !errors.Is(got[2], next) {
		t.Fatalf("the first failure of a new outage must report at once, got %v", got)
	}
	// A queue without a hook still counts, and never panics.
	q2 := mergeq.New(f, mergeq.Config{Base: base, BatchSize: 1, Depth: 1, Review: g, Now: c.now})
	if err := q2.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if q2.Stats().ReviewGateErrors == 0 {
		t.Fatal("hook-less queue must keep counting gate errors")
	}
}

func TestReviewNextSkipsRestackHeads(t *testing.T) {
	g := review.NewFake()
	f, q, c := setupCfg(mergeq.Config{BatchSize: 4, Depth: 1, Review: g})
	for i := 1; i <= 3; i++ {
		h := f.AddPR(i, base, map[string]string{fmt.Sprintf("f%d", i): "x"}, 0)
		f.Enqueue(i)
		g.Set(review.Entry{Number: i, HeadSHA: h, State: review.Pending, CIGreen: i != 1, Restack: i == 3})
	}
	g.SetCapacity(review.Capacity{HeadroomPct: 50, MinHeadroomPct: 10, FreeSlots: 2})
	run(t, q, c, tick)
	s := q.Snapshot()
	if fmt.Sprint(s.ReviewNext) != "[2 1]" || fmt.Sprint(s.ReviewOrder) != "[2 1 3]" {
		t.Fatalf("next %v order %v", s.ReviewNext, s.ReviewOrder)
	}
}
