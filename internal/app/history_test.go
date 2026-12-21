package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ci"
	"github.com/hivecommons/buzzsaw/internal/history"
	"github.com/hivecommons/buzzsaw/internal/mergeq/review"
	"github.com/hivecommons/buzzsaw/internal/panel"
)

func TestBackfillBuckets(t *testing.T) {
	now := time.Date(2026, 12, 17, 14, 30, 0, 0, time.UTC)
	hr := func(ago int) time.Time {
		return now.Truncate(time.Hour).Add(-time.Duration(ago) * time.Hour).Add(10 * time.Minute)
	}
	prs := []ci.MergedPR{{Number: 1, MergedAt: hr(2)}, {Number: 2, MergedAt: hr(2)}, {Number: 3, MergedAt: hr(30)}}
	job := ci.Job{Name: "j", Conclusion: ci.ConclusionSuccess, StartedAt: hr(3), CompletedAt: hr(3).Add(10 * time.Minute)}
	runs := []ci.Run{
		{ID: 1, HeadSHA: "a", CreatedAt: hr(3), PRs: []ci.PRRef{{Number: 1}}, Jobs: []ci.Job{job}},
		{ID: 2, HeadSHA: "b", CreatedAt: hr(3), PRs: []ci.PRRef{{Number: 2}}, Jobs: []ci.Job{job}},
	}
	got := backfillBuckets(context.Background(), now, 4*time.Hour, prs, runs, nil)
	if len(got) != 4 {
		t.Fatalf("buckets %d", len(got))
	}
	cur := now.Truncate(time.Hour)
	// The bucket two hours ago ends after the two merges and inside 24h of them.
	b := got[cur.Add(-2*time.Hour)]
	if b[history.MergesPerHr] != 0.08 || b[history.MinutesPerPR] != 10 || b[history.HeadsPerPR] != 1 {
		t.Fatalf("%v", b)
	}
	if _, ok := b[history.QueueP50]; ok {
		t.Fatal("queue time cannot be backfilled and must stay absent")
	}
	if _, ok := b[history.ReviewWaitP50]; ok {
		t.Fatal("review wait without clocks must stay absent")
	}
	if got[cur.Add(-4*time.Hour)][history.MergesPerHr] != 0 {
		t.Fatalf("earlier bucket %v", got[cur.Add(-4*time.Hour)])
	}
}

// histNow is the fixed time for history write failure tests.
var histNow = time.Date(2026, 12, 18, 9, 5, 0, 0, time.UTC)

// histAdapter is a ci.Adapter with no review source and no merged PR list, so
// withReviewTimeAndHistory reaches only the store writes.
type histAdapter struct{}

func (histAdapter) Name() string                                         { return "fake" }
func (histAdapter) Repo() string                                         { return "o/r" }
func (histAdapter) ListRuns(context.Context, ci.Query) ([]ci.Run, error) { return nil, nil }
func (histAdapter) PullRequest(_ context.Context, n int) (ci.PullRequest, error) {
	return ci.PullRequest{Number: n}, nil
}
func (histAdapter) PullRequestFiles(_ context.Context, n int) ([]string, error) {
	return nil, nil
}

var _ ci.Adapter = histAdapter{}

// histMergeLister adds a merged PR list, so backfill runs against the store.
type histMergeLister struct{ histAdapter }

func (histMergeLister) MergedPRs(context.Context, ci.Query) ([]ci.MergedPR, error) {
	return nil, nil
}

var _ ci.MergeLister = histMergeLister{}

// brokenHistoryDir returns a cache dir whose history subdirectory path is
// occupied by a file, so every history store write below it fails the way a
// full or read-only cache volume does.
func brokenHistoryDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "history"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// resetHistoryErrs clears the process-wide history write error counter.
func resetHistoryErrs(t *testing.T) {
	t.Helper()
	historyErrsMu.Lock()
	historyErrs = map[string]uint64{}
	historyErrsMu.Unlock()
}

// TestHistoryWriteFailureCountedAndLogged covers the headline signal: when
// the store write fails, the failure is counted for /metrics and logged once
// per refresh instead of vanishing, and the panel serves without its history
// series rather than failing the refresh.
func TestHistoryWriteFailureCountedAndLogged(t *testing.T) {
	t.Setenv(HiveURLEnv, "")
	resetHistoryErrs(t)
	var lines []string
	old := historyLogf
	historyLogf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	t.Cleanup(func() { historyLogf = old })
	s := Source{Repo: "o/hist", CacheDir: brokenHistoryDir(t)}
	logLines := func() int {
		n := 0
		for _, l := range lines {
			if strings.HasPrefix(l, "history write failed repo=o/hist:") {
				n++
			}
		}
		return n
	}
	for refresh := 1; refresh <= 2; refresh++ {
		pn := &panel.Panel{}
		s.withReviewTimeAndHistory(context.Background(), pn, histAdapter{}, nil, nil, nil, histNow)
		if got := HistoryWriteErrors()["o/hist"]; got != uint64(refresh) {
			t.Fatalf("refresh %d: counter = %d", refresh, got)
		}
		if got := logLines(); got != refresh {
			t.Fatalf("refresh %d: %d log lines, want one per refresh:\n%s", refresh, got, strings.Join(lines, "\n"))
		}
		if pn.History != nil {
			t.Fatal("a failed history write must not attach the series")
		}
	}
}

// TestThrottleSampleWriteFailureCounted covers the dropped sample: a failed
// throttle sample write is counted alongside the record, so a degrading
// ThrottleSpans split has a recorded cause.
func TestThrottleSampleWriteFailureCounted(t *testing.T) {
	t.Setenv(HiveURLEnv, "")
	resetHistoryErrs(t)
	s := Source{Repo: "o/throttle", CacheDir: brokenHistoryDir(t)}
	rv := &review.Report{Capacity: review.Capacity{HeadroomPct: 50, Throttled: true}}
	pn := &panel.Panel{}
	s.withReviewTimeAndHistory(context.Background(), pn, histAdapter{}, nil, nil, rv, histNow)
	if got := HistoryWriteErrors()["o/throttle"]; got != 2 {
		t.Fatalf("counter = %d, want 2 (throttle sample plus record)", got)
	}
}

// TestBackfillWriteFailureCounted covers the retry that never reports: a
// failed backfill write is counted, so an empty store that stays empty across
// refreshes is visible in /metrics instead of looking like a new deployment.
func TestBackfillWriteFailureCounted(t *testing.T) {
	resetHistoryErrs(t)
	s := Source{Repo: "o/backfill", CacheDir: brokenHistoryDir(t)}
	s.backfill(context.Background(), s.historyStore(), histMergeLister{}, histNow, nil)
	if got := HistoryWriteErrors()["o/backfill"]; got != 1 {
		t.Fatalf("counter = %d, want 1", got)
	}
}
