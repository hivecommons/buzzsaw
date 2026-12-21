package mergeq

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/citrigger"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

// Stats are cumulative counters.
type Stats struct {
	BatchesBuilt   int // temporary commits created (one CI build each)
	Landed         int // PRs merged
	Ejected        int // PRs removed (red alone, or conflict)
	Bisects        int
	Invalidations  int // batches discarded because inputs changed
	BaseMovedCount int
	RedBatches     int // builds that finished red
	GreenBatches   int // builds that finished green and landed
	OrphansRemoved int // temporary branches from an earlier run deleted at start

	IsolationBuilds int // builds that only classify suspects and never land
	KnownBadEjected int // PRs ejected without a build: same head already failed alone
	CleanupErrors   int // temp branch deletes that failed while rolling back a build start

	ReviewWaits       int           // PRs whose review wait ended (head became review ready)
	ReviewWaitTotal   time.Duration // sum of those waits
	ReviewGateErrors  int           // ticks where the review gate could not be read
	TickErrors        int           // ticks that returned an error (forge, auth or network failure)
	LandCommentErrors int           // landed PRs whose merge notice comment failed to post (the merge stands)
}

// suspectGroup is a set of PRs from a red batch still to be classified.
type suspectGroup struct {
	members []forge.PR
	tree    *bisectTree
}

func (q *Queue) fill(ctx context.Context, byNum map[int]forge.PR) error {
	for len(q.pipeline) < q.cfg.Depth {
		isolate := q.cfg.ParallelBisect && len(q.fixed) > 0
		if len(q.pipeline) > 0 && q.pipeline[0].isolated != isolate {
			return nil // never mix stacked and isolated batches
		}
		members := q.nextMembers(byNum)
		if members.len() == 0 {
			return nil
		}
		isolate = isolate && members.fixed
		parent, err := q.parent(ctx, isolate)
		if err != nil {
			return err
		}
		q.seq++
		name := fmt.Sprintf("%s/%s-%d", q.cfg.RefPrefix, q.cfg.RunID, q.seq)
		sha, err := q.f.CreateTempRef(ctx, name, parent, members.list)
		var ce *forge.ConflictError
		if errors.As(err, &ce) {
			// Put the others back before dropping the conflicting PR.
			if members.fixed {
				q.fixed = append([][]forge.PR{without(members.list, ce.PR)}, q.fixed...)
			}
			delete(byNum, ce.PR)
			if e := q.eject(ctx, ce.PR, "merge conflict with the queue ahead of it; rebase and re-queue"); e != nil {
				return e
			}
			continue
		}
		if err != nil {
			if members.fixed {
				q.fixed = append([][]forge.PR{members.list}, q.fixed...)
			}
			return err
		}
		q.stats.BatchesBuilt++
		if err := q.trigger(ctx, name, sha, members.list); err != nil {
			return err
		}
		q.pipeline = append(q.pipeline, &batch{name: name, sha: sha, parent: parent, members: members.list, fixed: members.fixed, isolated: isolate})
	}
	return nil
}

// trigger tells CI to build a temporary commit and deletes its ref on failure.
func (q *Queue) trigger(ctx context.Context, name, sha string, members []forge.PR) error {
	nums := make([]int, len(members))
	for i, m := range members {
		nums[i] = m.Number
	}
	if err := q.cfg.Trigger.Trigger(ctx, citrigger.Target{Ref: name, SHA: sha, Base: q.cfg.Base, PRs: nums}); err != nil {
		return cleanupAfterTrigger(ctx, q.f, name, err, &q.stats.CleanupErrors)
	}
	return nil
}

func (q *Queue) parent(ctx context.Context, isolated bool) (string, error) {
	if n := len(q.pipeline); n > 0 && !isolated {
		return q.pipeline[n-1].sha, nil
	}
	return q.f.BaseTip(ctx, q.cfg.Base)
}

type picked struct {
	list  []forge.PR
	fixed bool
}

func (m picked) len() int { return len(m.list) }

// nextMembers picks frozen bisect groups first, then the pool.
func (q *Queue) nextMembers(byNum map[int]forge.PR) picked {
	for len(q.fixed) > 0 {
		g := q.fixed[0]
		q.fixed = q.fixed[1:]
		var live []forge.PR
		for _, m := range g {
			if cur, ok := byNum[m.Number]; ok && !cur.Hold && !q.rv.notReady[m.Number] {
				live = append(live, cur)
			}
		}
		if len(live) > 0 {
			return picked{list: live, fixed: true}
		}
	}
	inFlight := map[int]bool{}
	for _, b := range q.pipeline {
		for _, m := range b.members {
			inFlight[m.Number] = true
		}
	}
	for _, g := range q.fixed {
		for _, m := range g {
			inFlight[m.Number] = true
		}
	}
	var pool []forge.PR
	for _, p := range byNum {
		if !p.Hold && !inFlight[p.Number] && !q.rv.notReady[p.Number] && !q.suspect[p.Number] {
			pool = append(pool, p)
		}
	}
	if len(pool) == 0 {
		return picked{}
	}
	sort.Slice(pool, func(i, j int) bool {
		a, b := pool[i], pool[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if !a.EnqueuedAt.Equal(b.EnqueuedAt) {
			return a.EnqueuedAt.Before(b.EnqueuedAt)
		}
		return a.Number < b.Number
	})
	target := q.batchTarget()
	if len(pool) > target {
		pool = pool[:target]
	}
	oldest := pool[0].EnqueuedAt
	for _, p := range pool {
		if p.EnqueuedAt.Before(oldest) {
			oldest = p.EnqueuedAt
		}
	}
	hotfix := pool[0].Priority > 0
	if len(pool) < target && !hotfix && q.cfg.Now().Sub(oldest) < q.cfg.MaxWait {
		return picked{}
	}
	return picked{list: pool}
}

// batchTarget is the batch size to build now.
func (q *Queue) batchTarget() int {
	if q.cfg.AdaptiveBatch {
		return q.curB
	}
	return q.cfg.BatchSize
}

func (q *Queue) shrinkBatch() { q.adjustBatch(max(q.cfg.MinBatch, q.curB/2)) }

func (q *Queue) growBatch() { q.adjustBatch(min(q.cfg.BatchSize, q.curB+1)) }

func (q *Queue) adjustBatch(to int) {
	if q.cfg.AdaptiveBatch {
		q.curB = to
	}
}

// observe records the pool shape for Snapshot.
func (q *Queue) observe(byNum map[int]forge.PR, now time.Time) {
	q.queued, q.held, q.oldest = 0, 0, time.Time{}
	for _, p := range byNum {
		if p.Hold {
			q.held++
			continue
		}
		q.queued++
		if q.oldest.IsZero() || p.EnqueuedAt.Before(q.oldest) {
			q.oldest = p.EnqueuedAt
		}
	}
	if !q.oldest.IsZero() && q.oldest.After(now) {
		q.oldest = now
	}
}
