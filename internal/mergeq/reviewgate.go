package mergeq

import (
	"context"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
	"github.com/hivecommons/buzzsaw/internal/mergeq/review"
)

// gateReviews reads the review gate and records which admitted PRs are still
// waiting for reviews on their current head. Waiting PRs stay admitted: they
// are only kept out of new batches. With no gate, or when the gate cannot be
// read, every PR counts as review ready. A read failure is counted in
// Stats.ReviewGateErrors and, when the queue's forge implements the optional
// forge.ReviewGateReporter (the event log decorator does), also logged and
// recorded as a gate event, so the failure carries its cause instead of a
// counter only.
func (q *Queue) gateReviews(ctx context.Context, byNum map[int]forge.PR, now time.Time) {
	q.rv = reviewView{headroom: review.Unknown}
	if q.cfg.Review == nil {
		return
	}
	rep, err := q.cfg.Review.Report(ctx)
	if err != nil {
		q.stats.ReviewGateErrors++
		if g, ok := q.f.(forge.ReviewGateReporter); ok {
			g.ReviewGateFailed(err)
		}
		return
	}
	q.rv.headroom = rep.Capacity.HeadroomPct
	for n := range q.waits {
		if _, ok := byNum[n]; !ok {
			delete(q.waits, n)
		}
	}
	q.rv.notReady = map[int]bool{}
	var cands []review.Candidate
	for n, p := range byNum {
		if p.Hold {
			continue
		}
		e := rep.Status(n, p.HeadSHA)
		w, tracked := q.waits[n]
		if e.State == review.Ready {
			if tracked && w.sha == p.HeadSHA {
				q.stats.ReviewWaits++
				q.stats.ReviewWaitTotal += max(0, now.Sub(w.since))
			}
			delete(q.waits, n)
			continue
		}
		if !tracked || w.sha != p.HeadSHA {
			w = reviewWait{sha: p.HeadSHA, since: now}
			if !e.WaitingSince.IsZero() && e.WaitingSince.Before(now) {
				w.since = e.WaitingSince
			}
			q.waits[n] = w
		}
		q.rv.notReady[n] = true
		if e.State == review.Throttled {
			q.rv.throttled++
		} else {
			q.rv.pending++
		}
		if q.rv.oldest.IsZero() || w.since.Before(q.rv.oldest) {
			q.rv.oldest = w.since
		}
		cands = append(cands, review.Candidate{Number: n, Queued: true, CIGreen: e.CIGreen,
			Size: len(p.Files), Restack: e.Restack, WaitingSince: w.since})
	}
	q.rv.order = review.Prioritize(cands, 0)
	slots := rep.Capacity.FreeSlots
	if slots < 0 {
		slots = q.cfg.BatchSize
	}
	q.rv.next = nil
	if slots != 0 {
		q.rv.next = review.Prioritize(cands, slots)
	}
}
