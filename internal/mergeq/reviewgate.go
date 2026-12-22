package mergeq

import (
	"context"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
	"github.com/hivecommons/buzzsaw/internal/mergeq/review"
)

// gateErrEvery bounds how often a failing review gate is reported through
// ReviewGateErrLog: the first failure of a run at once, later ones at most
// once a minute, the same window the event log uses for write failures, so
// a queue that runs fail-open overnight cannot flood the log either.
const gateErrEvery = time.Minute

// gateReviews reads the review gate and records which admitted PRs are still
// waiting for reviews on their current head. Waiting PRs stay admitted: they
// are only kept out of new batches. With no gate, or when the gate cannot be
// read, every PR counts as review ready.
func (q *Queue) gateReviews(ctx context.Context, byNum map[int]forge.PR, now time.Time) {
	q.rv = reviewView{headroom: review.Unknown}
	if q.cfg.Review == nil {
		return
	}
	rep, err := q.cfg.Review.Report(ctx)
	if err != nil {
		q.stats.ReviewGateErrors++
		q.reportGateError(err, now)
		return
	}
	q.lastGateErr = time.Time{}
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

// reportGateError hands a review gate read failure to ReviewGateErrLog, at
// most once per gateErrEvery window, so a queue that fails open names the
// cause without flooding the log. The queue keeps failing open either way; a
// successful read resets the window, so the first failure of each new outage
// is reported at once.
func (q *Queue) reportGateError(err error, now time.Time) {
	if q.ReviewGateErrLog == nil || !q.lastGateErr.IsZero() && now.Before(q.lastGateErr.Add(gateErrEvery)) {
		return
	}
	q.lastGateErr = now
	q.ReviewGateErrLog(err)
}
