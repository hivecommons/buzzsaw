package mergeq_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq"
	"github.com/hivecommons/buzzsaw/internal/mergeq/fake"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
	"github.com/hivecommons/buzzsaw/internal/mergeq/obs"
)

// exposition renders one lane's snapshot the way a scrape would, so metric
// tests assert on the exposition text itself.
func exposition(f forge.Forge, c *clock) string {
	q := mergeq.New(f, mergeq.Config{Base: base, Now: c.now})
	var sb strings.Builder
	q.Snapshot().WritePrometheus(&sb, "lane-3")
	return sb.String()
}

type retryingForge struct {
	*fake.Forge
	st forge.RetryStats
}

func (r retryingForge) RetryStats() forge.RetryStats { return r.st }

func TestAdapterRetryCountersAreExposedOnce(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
	f := retryingForge{fake.New(base, c.now, ciDelay), forge.RetryStats{NotFoundRetries: 7, NotFoundExhausted: 2}}
	out := exposition(f, c)
	for _, want := range []string{"buzzsaw_queue_forge_not_found_retries_total 7\n", "buzzsaw_queue_forge_not_found_exhausted_total 2\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in\n%s", want, out)
		}
	}
}

type ratedForge struct {
	*fake.Forge
	budget forge.RateBudget
	known  bool
}

func (r ratedForge) RateBudget() (forge.RateBudget, bool) { return r.budget, r.known }

// The budget belongs to the shared token, so its series carry no lane label.
func TestAdapterRateBudgetIsExposedLabelFree(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
	f := ratedForge{Forge: fake.New(base, c.now, ciDelay), known: true,
		budget: forge.RateBudget{Remaining: 4223, Reset: time.Now().Add(10 * time.Minute)}}
	out := exposition(f, c)
	if !strings.Contains(out, "buzzsaw_queue_forge_rate_remaining 4223\n") {
		t.Fatalf("missing label-free remaining gauge in\n%s", out)
	}
	re := regexp.MustCompile(`(?m)^buzzsaw_queue_forge_rate_reset_seconds ([0-9.]+)$`)
	m := re.FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("missing label-free reset gauge in\n%s", out)
	}
	secs, err := strconv.ParseFloat(m[1], 64)
	if err != nil || secs <= 0 || secs > 600 {
		t.Fatalf("reset gauge = %q (%v), want seconds until the reset, at most 600", m[1], err)
	}
}

// The series are omitted until a response has carried the budget headers, so
// an absent series means "never observed", not "budget spent".
func TestAdapterRateBudgetOmittedUntilKnown(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
	cases := []struct {
		name string
		f    forge.Forge
	}{
		{name: "forge reports no budget", f: fake.New(base, c.now, ciDelay)},
		{name: "no response has carried the headers yet", f: ratedForge{Forge: fake.New(base, c.now, ciDelay)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if out := exposition(tc.f, c); strings.Contains(out, "forge_rate_") {
				t.Fatalf("rate series must stay omitted:\n%s", out)
			}
		})
	}
}

// Every production wiring wraps the adapter in a recorder, so the optional
// reporters must stay reachable through it.
func TestAdapterSeriesSurviveRecorderWrapping(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
	inner := fake.New(base, c.now, ciDelay)
	rated := ratedForge{Forge: inner, known: true, budget: forge.RateBudget{Remaining: 17}}
	retrying := retryingForge{rated, forge.RetryStats{NotFoundRetries: 5}}
	out := exposition(obs.NewRecorder(retrying, io.Discard, "v"), c)
	for _, want := range []string{"buzzsaw_queue_forge_rate_remaining 17\n", "buzzsaw_queue_forge_not_found_retries_total 5\n"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q behind a recorder in\n%s", want, out)
		}
	}
}

type commentFailForge struct{ *fake.Forge }

func (commentFailForge) Comment(context.Context, int, string) error { return errors.New("forbidden") }

// A lost landing comment must not undo the merge, but it must be counted and
// logged so the silent close is visible.
func TestLandCommentFailureIsCountedAndRecorded(t *testing.T) {
	c := &clock{t: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
	inner := fake.New(base, c.now, ciDelay)
	var log bytes.Buffer
	rec := obs.NewRecorder(commentFailForge{inner}, &log, "v")
	q := mergeq.New(rec, mergeq.Config{Base: base, BatchSize: 1, Depth: 1, MaxWait: time.Minute, Now: c.now})
	addQueued(inner, 1, map[string]string{"a": "x"}, 0)
	run(t, q, c, 20*time.Minute)
	if !inner.Merged(1, base) {
		t.Fatal("landing must stand despite the failed comment")
	}
	if got := q.Snapshot().Stats.LandCommentErrors; got != 1 {
		t.Fatalf("LandCommentErrors = %d, want 1", got)
	}
	if !strings.Contains(exposition(rec, c), "buzzsaw_queue_land_comment_errors_total") {
		t.Fatal("counter family missing from exposition")
	}
	if !strings.Contains(log.String(), `"ev":"comment"`) || !strings.Contains(log.String(), "forbidden") {
		t.Fatalf("comment failure not in event log:\n%s", log.String())
	}
}
