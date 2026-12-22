package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ci"
	"github.com/hivecommons/buzzsaw/internal/diagnose"
	"github.com/hivecommons/buzzsaw/internal/ghactions"
	"github.com/hivecommons/buzzsaw/internal/mergeq/review"
	"github.com/hivecommons/buzzsaw/internal/panel"
)

// resetEnrichErrs clears the process-wide enrichment failure counters.
func resetEnrichErrs(t *testing.T) {
	t.Helper()
	enrichErrsMu.Lock()
	enrichErrs = map[string]map[string]uint64{}
	enrichErrsMu.Unlock()
}

// captureEnrichLog redirects the enrichment failure log and returns the
// lines written so far.
func captureEnrichLog(t *testing.T) *[]string {
	t.Helper()
	var lines []string
	old := enrichLogf
	enrichLogf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	t.Cleanup(func() { enrichLogf = old })
	return &lines
}

// fakeEnrichClient points the panel's GitHub lookups at api for the test.
func fakeEnrichClient(t *testing.T, api ghactions.API) {
	t.Helper()
	old := newEnrichClient
	newEnrichClient = func(string) ghactions.API { return api }
	t.Cleanup(func() { newEnrichClient = old })
}

// failingAPI is a ghactions.API whose every Get fails, like the GitHub API a
// fine-grained token without issues read scope, or a repository with issues
// disabled, faces.
type failingAPI struct{ err error }

func (a *failingAPI) Get(context.Context, string, any) error { return a.err }

// enrichFailingLister is a ci.Adapter and MergeLister whose merged PR list
// always fails, like the GitHub API a revoked token faces.
type enrichFailingLister struct {
	histAdapter
	repo string
	err  error
}

func (a enrichFailingLister) Repo() string { return a.repo }
func (a enrichFailingLister) MergedPRs(context.Context, ci.Query) ([]ci.MergedPR, error) {
	return nil, a.err
}

var _ ci.MergeLister = enrichFailingLister{}

// enrichFailingCounter is a ci.Adapter and MergeCounter whose merged PR
// count always fails.
type enrichFailingCounter struct {
	histAdapter
	repo string
	err  error
}

func (a enrichFailingCounter) Repo() string { return a.repo }
func (a enrichFailingCounter) MergedPRCount(context.Context, ci.Query) (int, error) {
	return 0, a.err
}

var _ ci.MergeCounter = enrichFailingCounter{}

// assertEnrichFailure checks the shared signal: one counted failure under
// repo and source, and one log line naming both.
func assertEnrichFailure(t *testing.T, repo, source string, lines *[]string) {
	t.Helper()
	if got := EnrichmentFailures()[repo][source]; got != 1 {
		t.Fatalf("%s/%s: counter = %d, want 1", repo, source, got)
	}
	n := 0
	for _, l := range *lines {
		if strings.HasPrefix(l, "panel enrichment failed repo="+repo+" source="+source+":") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%s/%s: %d log lines, want 1:\n%s", repo, source, n, strings.Join(*lines, "\n"))
	}
}

// TestIssueLinksBestEffort covers the issue link lookup's failure contract:
// a failed lookup reports degraded and is counted and logged, a successful
// one does not, and a test adapter skips the lookup entirely.
func TestIssueLinksBestEffort(t *testing.T) {
	t.Setenv("GH_TOKEN", "token")
	resetEnrichErrs(t)
	lines := captureEnrichLog(t)
	tests := []struct {
		name       string
		api        ghactions.API
		adapter    ci.Adapter
		wantFailed bool
		wantLinks  int
	}{
		{"lookup failure degrades", &failingAPI{err: errors.New("403 resource not accessible")}, nil, true, 0},
		{"successful lookup does not degrade", &fakeAPI{}, nil, false, 1},
		{"test adapter skips the lookup", &failingAPI{err: errors.New("boom")}, histAdapter{}, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.api != nil {
				fakeEnrichClient(t, tt.api)
			}
			s := Source{Repo: "o/issues", Adapter: tt.adapter}
			links, failed := s.issueLinks(context.Background())
			if failed != tt.wantFailed {
				t.Fatalf("failed = %v, want %v", failed, tt.wantFailed)
			}
			if len(links) != tt.wantLinks {
				t.Fatalf("links = %v, want %d entries", links, tt.wantLinks)
			}
		})
	}
	// Only the failed lookup counted and logged.
	assertEnrichFailure(t, "o/issues", enrichIssues, lines)
}

// TestQueueMergedFailureCounted covers the queue marking lookup: a failed
// search reports degraded, returns no marking and is counted and logged.
func TestQueueMergedFailureCounted(t *testing.T) {
	t.Setenv("GH_TOKEN", "token")
	resetEnrichErrs(t)
	lines := captureEnrichLog(t)
	fakeEnrichClient(t, &failingAPI{err: errors.New("422 search unavailable")})
	s := Source{Repo: "o/queue"}
	queue, failed := s.queueMerged(context.Background(), time.Now())
	if !failed {
		t.Fatal("a failed queue search must report degraded")
	}
	if queue != nil {
		t.Fatalf("queue = %v, want no marking", queue)
	}
	assertEnrichFailure(t, "o/queue", enrichQueueMerged, lines)
}

// TestPanelMergedLookupFailuresCounted covers the adapter-driven enrichment
// sites through the whole panel build: a failing merged PR list leaves the
// scoreboard and coverage unreported but counts, logs and marks the document
// degraded instead of looking like a window with no merges; a failing merged
// PR count does the same to the coverage fields.
func TestPanelMergedLookupFailuresCounted(t *testing.T) {
	t.Setenv("BUZZSAW_CAPACITY_DISABLED", "1")
	t.Setenv(HiveURLEnv, "")
	resetEnrichErrs(t)
	lines := captureEnrichLog(t)
	tests := []struct {
		name   string
		ad     ci.Adapter
		source string
	}{
		{"merged pr list failure", enrichFailingLister{repo: "o/lst", err: errors.New("401 bad credentials")}, enrichMergedPRs},
		{"merged count failure", enrichFailingCounter{repo: "o/cnt", err: errors.New("401 bad credentials")}, enrichMergedCount},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := Source{Repo: tt.ad.Repo(), Adapter: tt.ad, NoCache: true}
			pn, err := Panel(context.Background(), s, time.Now(), diagnose.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if !pn.EnrichmentDegraded {
				t.Error("panel not marked degraded after a failed enrichment lookup")
			}
			if pn.Scoreboard != nil {
				t.Error("scoreboard must stay absent after a failed merged PR lookup")
			}
			if pn.MergedPRsSeen != nil {
				t.Error("coverage must stay absent after a failed merged PR lookup")
			}
			assertEnrichFailure(t, tt.ad.Repo(), tt.source, lines)
		})
	}
}

// TestReviewTimingsFailureCounted covers the review timing site: an
// unreachable hive URL drops the timing data and the review clock falls back
// to estimation, but the failure is counted, logged and marked on the panel
// instead of looking like a hive that publishes no timings.
func TestReviewTimingsFailureCounted(t *testing.T) {
	t.Setenv(HiveURLEnv, "")
	resetEnrichErrs(t)
	lines := captureEnrichLog(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	s := Source{Repo: "o/timings", Review: &review.HiveGate{BaseURL: srv.URL, Repo: "o/timings"}, NoCache: true}
	pn := &panel.Panel{}
	s.withReviewTimeAndHistory(context.Background(), pn, histAdapter{}, nil, nil, nil, histNow)
	if !pn.EnrichmentDegraded {
		t.Fatal("panel not marked degraded after a failed timings lookup")
	}
	assertEnrichFailure(t, "o/timings", enrichReviewTimings, lines)
}

// TestEnrichmentSourcesClosedSet covers the /metrics label set: exactly the
// five lookups, sorted, and a fresh copy each call.
func TestEnrichmentSourcesClosedSet(t *testing.T) {
	want := []string{"issues", "merged_count", "merged_prs", "queue_merged", "review_timings"}
	got := EnrichmentSources()
	if len(got) != len(want) {
		t.Fatalf("sources = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("sources = %v, want %v", got, want)
		}
	}
	got[0] = "mutated"
	if EnrichmentSources()[0] == "mutated" {
		t.Fatal("EnrichmentSources must return a copy")
	}
}
