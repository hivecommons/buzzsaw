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
	"github.com/hivecommons/buzzsaw/internal/mergeq/review"
)

// enrichNow is the fixed time for enrichment failure tests.
var enrichNow = time.Date(2026, 12, 21, 8, 30, 0, 0, time.UTC)

// resetEnrichErrs clears the process-wide enrichment failure counters.
func resetEnrichErrs(t *testing.T) {
	t.Helper()
	enrichErrsMu.Lock()
	enrichErrs = map[string]map[string]uint64{}
	enrichErrsMu.Unlock()
	t.Cleanup(func() {
		enrichErrsMu.Lock()
		enrichErrs = map[string]map[string]uint64{}
		enrichErrsMu.Unlock()
	})
}

// captureEnrichLog redirects the enrichment failure log and returns its lines.
func captureEnrichLog(t *testing.T) *[]string {
	t.Helper()
	var lines []string
	old := enrichLogf
	enrichLogf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	t.Cleanup(func() { enrichLogf = old })
	return &lines
}

// failingAPI is a ghactions.API whose every read fails.
type failingAPI struct{ err error }

func (f failingAPI) Get(context.Context, string, any) error { return f.err }

// failingLister is a ci.Adapter whose merged PR list always fails.
type failingLister struct{ histAdapter }

func (failingLister) MergedPRs(context.Context, ci.Query) ([]ci.MergedPR, error) {
	return nil, errors.New("merged list down")
}

var _ ci.MergeLister = failingLister{histAdapter{}}

// failingCounter is a ci.Adapter without a merged PR list (only the counting
// capability, like a backend that cannot enumerate merges) whose count read
// fails with the configured error.
type failingCounter struct {
	histAdapter
	err error
}

func (f failingCounter) MergedPRCount(context.Context, ci.Query) (int, error) {
	return 0, f.err
}

// TestEnrichFailuresCountedAndLogged covers the headline signal for every
// dropped best-effort enrichment: the failure is counted for /metrics under
// the source label, logged with the repo and source, and the panel keeps
// serving without that data instead of failing the refresh.
func TestEnrichFailuresCountedAndLogged(t *testing.T) {
	t.Setenv("BUZZSAW_CAPACITY_DISABLED", "1")
	t.Setenv(HiveURLEnv, "")
	// A 404 from the hive dashboard URL, like a mistyped BUZZSAW_HIVE_URL.
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	cases := []struct {
		name   string
		source string
		run    func(t *testing.T, s Source)
	}{
		{"issue links", enrichIssues, func(t *testing.T, s Source) {
			s.enrichLinks(context.Background(), failingAPI{err: errors.New("no scope")})
		}},
		{"queue merge marking", enrichQueueMerged, func(t *testing.T, s Source) {
			s.enrichQueue(context.Background(), failingAPI{err: errors.New("no scope")}, enrichNow)
		}},
		{"merged PR list", enrichMergedPRs, func(t *testing.T, s Source) {
			s.Adapter = failingLister{}
			pn, err := Panel(context.Background(), s, enrichNow, diagnose.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if pn.Scoreboard != nil {
				t.Error("scoreboard attached despite a failed merged PR list")
			}
		}},
		{"merged PR count", enrichMergedCount, func(t *testing.T, s Source) {
			s.Adapter = failingCounter{err: errors.New("count down")}
			pn, err := Panel(context.Background(), s, enrichNow, diagnose.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if pn.AttributionCoverage != nil {
				t.Error("coverage attached despite a failed merged PR count")
			}
		}},
		{"review timings", enrichReviewTimings, func(t *testing.T, s Source) {
			s.Adapter = histAdapter{}
			s.Review = &review.HiveGate{BaseURL: srv.URL, Repo: s.Repo}
			if _, err := Panel(context.Background(), s, enrichNow, diagnose.Options{}); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resetEnrichErrs(t)
			lines := captureEnrichLog(t)
			s := Source{Repo: "o/enrich", NoCache: true}
			c.run(t, s)
			if got := PanelEnrichErrors()["o/enrich"][c.source]; got != 1 {
				t.Fatalf("counter[%s] = %d, want 1: %v", c.source, got, PanelEnrichErrors())
			}
			want := "panel enrichment failed repo=o/enrich source=" + c.source + ":"
			n := 0
			for _, l := range *lines {
				if strings.HasPrefix(l, want) {
					n++
				}
			}
			if n != 1 {
				t.Fatalf("%d log lines with prefix %q, want 1:\n%s", n, want, strings.Join(*lines, "\n"))
			}
		})
	}
}

// TestEnrichSuccessSilent covers the quiet path: a lookup that succeeds adds
// no counter and no log line, so an absent series keeps meaning "never
// failed".
func TestEnrichSuccessSilent(t *testing.T) {
	resetEnrichErrs(t)
	lines := captureEnrichLog(t)
	s := Source{Repo: "o/quiet"}
	if links := s.enrichLinks(context.Background(), &fakeAPI{}); len(links) != 1 {
		t.Fatalf("links = %v", links)
	}
	if queue := s.enrichQueue(context.Background(), &fakeAPI{body: `{"items":[{"number":7}]}`}, enrichNow); !queue[7] {
		t.Fatalf("queue = %v", queue)
	}
	if got := PanelEnrichErrors()["o/quiet"]; got != nil {
		t.Fatalf("counters = %v, want none", got)
	}
	if len(*lines) != 0 {
		t.Fatalf("unexpected log lines %q", *lines)
	}
}
