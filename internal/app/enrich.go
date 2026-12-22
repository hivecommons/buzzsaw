package app

import (
	"context"
	"sync"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ghactions"
	"github.com/hivecommons/buzzsaw/internal/oplog"
)

// The panel's best-effort enrichment lookups. Each feeds one optional panel
// section, and each failure leaves that section absent rather than wrong, so
// the failure is counted and logged (noteEnrichFailure) instead of
// discarded: without a signal, a missing scoreboard, coverage, issue links
// or review timings reads as absent data. The values are the closed label
// set of buzzsaw_panel_enrich_failures_total.
const (
	enrichIssues        = "issues"         // labeled issue links behind the recommendation cards
	enrichQueueMerged   = "queue_merged"   // queue landing comments behind the scoreboard marking
	enrichMergedPRs     = "merged_prs"     // merged PR list behind the scoreboard and coverage
	enrichMergedCount   = "merged_count"   // merged PR count behind attribution coverage
	enrichReviewTimings = "review_timings" // hive review timings behind the review clock
)

// enrichSources lists the closed source label set, sorted, so the /metrics
// exposition emits one stable series per source and computed repo.
var enrichSources = []string{enrichIssues, enrichMergedCount, enrichMergedPRs, enrichQueueMerged, enrichReviewTimings}

var (
	enrichErrsMu sync.Mutex
	enrichErrs   = map[string]map[string]uint64{} // repo -> source -> failures
)

// enrichLogf logs enrichment lookup failures; tests may redirect it.
var enrichLogf = oplog.Warnf

// newEnrichClient builds the GitHub client the panel's best-effort lookups
// (issue links, queue landing comments) use; tests replace it with a fake.
var newEnrichClient = func(token string) ghactions.API { return ghactions.NewClient(token) }

// noteEnrichFailure records one dropped best-effort enrichment error for the
// source's repo: the panel keeps serving without the section the lookup
// feeds, so the failure must stay visible in the log and in /metrics rather
// than looking like absent data. Only a repo whose panel is being built
// reaches an enrichment lookup, and the source values form a closed set, so
// the counters cannot grow the exposition.
func (s Source) noteEnrichFailure(source string, err error) {
	enrichErrsMu.Lock()
	if enrichErrs[s.Repo] == nil {
		enrichErrs[s.Repo] = map[string]uint64{}
	}
	enrichErrs[s.Repo][source]++
	enrichErrsMu.Unlock()
	enrichLogf("panel enrichment failed repo=%s source=%s: %v", s.Repo, source, err)
}

// EnrichmentFailures returns a snapshot of the per-repo, per-source panel
// enrichment failure counts, for the /metrics exposition.
func EnrichmentFailures() map[string]map[string]uint64 {
	enrichErrsMu.Lock()
	defer enrichErrsMu.Unlock()
	out := make(map[string]map[string]uint64, len(enrichErrs))
	for r, srcs := range enrichErrs {
		m := make(map[string]uint64, len(srcs))
		for src, n := range srcs {
			m[src] = n
		}
		out[r] = m
	}
	return out
}

// EnrichmentSources returns the closed source label set of
// buzzsaw_panel_enrich_failures_total, sorted.
func EnrichmentSources() []string {
	return append([]string(nil), enrichSources...)
}

// issueLinks returns the labeled issue behind each recommendation card, best
// effort. A lookup failure keeps whatever links were read before it, is
// counted and logged (noteEnrichFailure) and reports failed=true so the
// caller marks the panel degraded; the cards then serve without links. The
// lookup needs the shared GitHub token and never runs against a test
// adapter.
func (s Source) issueLinks(ctx context.Context) (links map[string]string, failed bool) {
	if s.Adapter != nil {
		return nil, false
	}
	tok, err := ghactions.Token()
	if err != nil {
		return nil, false
	}
	links, err = IssueLinks(ctx, newEnrichClient(tok), s.Repo)
	if err != nil {
		s.noteEnrichFailure(enrichIssues, err)
		return links, true
	}
	return links, false
}

// queueMerged returns the merged PRs the buzzsaw queue landed, for the
// scoreboard's queue marking, best effort. A lookup failure returns no
// marking, is counted and logged (noteEnrichFailure) and reports failed=true
// so the caller marks the panel degraded. The lookup needs the shared
// GitHub token and never runs against a test adapter.
func (s Source) queueMerged(ctx context.Context, since time.Time) (queue map[int]bool, failed bool) {
	if s.Adapter != nil {
		return nil, false
	}
	tok, err := ghactions.Token()
	if err != nil {
		return nil, false
	}
	queue, err = QueueMerged(ctx, newEnrichClient(tok), s.Repo, s.Branch, since)
	if err != nil {
		s.noteEnrichFailure(enrichQueueMerged, err)
		return nil, true
	}
	return queue, false
}
