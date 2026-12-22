package app

import (
	"context"
	"sync"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ghactions"
	"github.com/hivecommons/buzzsaw/internal/oplog"
)

// Enrichment failure sources, the closed label set of the
// buzzsaw_panel_enrich_failures_total series. A source names the best-effort
// lookup that failed, not the client that failed it, so the exposition stays
// bounded however the underlying transport reports errors.
const (
	enrichIssues        = "issues"
	enrichMergedPRs     = "merged_prs"
	enrichQueueMerged   = "queue_merged"
	enrichMergedCount   = "merged_count"
	enrichReviewTimings = "review_timings"
)

var (
	enrichErrsMu sync.Mutex
	enrichErrs   = map[string]map[string]uint64{}
)

// enrichLogf logs panel enrichment failures; tests may redirect it.
var enrichLogf = oplog.Warnf

// noteEnrichError records one dropped best-effort enrichment lookup for the
// source's repo: the panel keeps serving without that data, so the failure
// must stay visible in the log and in /metrics rather than vanishing. Like
// noteHistoryError, only a repo whose panel is computing reaches an
// enrichment lookup, so the repo set cannot be grown by requests that never
// resolve.
func (s Source) noteEnrichError(source string, err error) {
	enrichErrsMu.Lock()
	if enrichErrs[s.Repo] == nil {
		enrichErrs[s.Repo] = map[string]uint64{}
	}
	enrichErrs[s.Repo][source]++
	enrichErrsMu.Unlock()
	enrichLogf("panel enrichment failed repo=%s source=%s: %v", s.Repo, source, err)
}

// PanelEnrichErrors returns a snapshot of the per-repo, per-source counts of
// dropped panel enrichment lookups, for the /metrics exposition.
func PanelEnrichErrors() map[string]map[string]uint64 {
	enrichErrsMu.Lock()
	defer enrichErrsMu.Unlock()
	out := make(map[string]map[string]uint64, len(enrichErrs))
	for r, srcs := range enrichErrs {
		out[r] = make(map[string]uint64, len(srcs))
		for src, n := range srcs {
			out[r][src] = n
		}
	}
	return out
}

// enrichLinks looks up the issue links for the recommendation cards, best
// effort: a failure leaves the cards without links and is counted and logged
// (noteEnrichError) so a token without issues read scope or a repo with
// issues disabled does not look like absent data.
func (s Source) enrichLinks(ctx context.Context, api ghactions.API) map[string]string {
	links, err := IssueLinks(ctx, api, s.Repo)
	if err != nil {
		s.noteEnrichError(enrichIssues, err)
		return nil
	}
	return links
}

// enrichQueue marks which merged PRs the buzzsaw queue landed, best effort: a
// failure leaves the scoreboard without the queue-merge marking and is
// counted and logged (noteEnrichError).
func (s Source) enrichQueue(ctx context.Context, api ghactions.API, since time.Time) map[int]bool {
	queue, err := QueueMerged(ctx, api, s.Repo, s.Branch, since)
	if err != nil {
		s.noteEnrichError(enrichQueueMerged, err)
		return nil
	}
	return queue
}
