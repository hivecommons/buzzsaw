package mergeq

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

// Stats are cumulative counters.
type Stats struct {
	BatchesBuilt   int // temporary commits whose CI dispatch started a build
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
	TriggerErrors   int // CI dispatches that failed; the batch is rebuilt on a later tick
	CleanupErrors   int // temp branch deletes that failed while rolling back a build start

	ReviewWaits       int           // PRs whose review wait ended (head became review ready)
	ReviewWaitTotal   time.Duration // sum of those waits
	ReviewGateErrors  int           // ticks where the review gate could not be read
	TickErrors        int           // ticks that returned an error (forge, auth, network or CI dispatch failure)
	LandCommentErrors int           // landed PRs whose merge notice comment failed to post (the merge stands)
}

// maxBadMemory bounds the remembered failing heads; the map resets past it.
const maxBadMemory = 10000

type picked struct {
	list  []forge.PR
	fixed bool
}

func (m picked) len() int { return len(m.list) }

// suspectGroup is a set of PRs from a red batch still to be classified.
type suspectGroup struct {
	members []forge.PR
	tree    *bisectTree
}

// Stats returns the counters.
func (q *Queue) Stats() Stats { return q.Snapshot().Stats }

// InFlight returns the number of batches currently building.
func (q *Queue) InFlight() int { return q.Snapshot().InFlight }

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

// ejectKnownBad removes queued PRs whose current head already failed CI alone.
func (q *Queue) ejectKnownBad(ctx context.Context, byNum map[int]forge.PR) error {
	for n, p := range byNum {
		if h, ok := q.badHead[n]; ok && h == p.HeadSHA && !p.Hold {
			delete(byNum, n)
			q.stats.KnownBadEjected++
			if err := q.eject(ctx, n, "this head already failed CI alone; push a new commit and re-queue"); err != nil {
				return err
			}
		}
	}
	return nil
}

// ejectBad ejects a PR that failed CI alone and remembers its head.
func (q *Queue) ejectBad(ctx context.Context, p forge.PR, reason string) error {
	if q.cfg.IsolateFailures {
		if len(q.badHead) >= maxBadMemory {
			q.badHead = map[int]string{}
		}
		q.badHead[p.Number] = p.HeadSHA
		delete(q.suspect, p.Number)
	}
	return q.eject(ctx, p.Number, reason)
}

// splitSuspects marks members suspect and queues them for isolation builds in
// BisectFanout groups, or one per group once the tree's build cap is spent.
func (q *Queue) splitSuspects(members []forge.PR, tree *bisectTree) {
	k := min(q.cfg.BisectFanout, len(members))
	if q.cfg.MaxBisectBuilds > 0 && tree.builds >= q.cfg.MaxBisectBuilds {
		k = len(members)
	}
	var groups []suspectGroup
	for i := 0; i < k; i++ {
		lo, hi := i*len(members)/k, (i+1)*len(members)/k
		groups = append(groups, suspectGroup{members: members[lo:hi], tree: tree})
	}
	for _, m := range members {
		q.suspect[m.Number] = true
	}
	q.diagQ = append(groups, q.diagQ...)
}

// advanceDiag settles finished isolation builds.
func (q *Queue) advanceDiag(ctx context.Context, byNum map[int]forge.PR) error {
	for i := 0; i < len(q.diag); {
		b := q.diag[i]
		stale := false
		for _, m := range b.members {
			if cur, ok := byNum[m.Number]; !ok || cur.Hold || cur.HeadSHA != m.HeadSHA {
				stale = true
			}
		}
		st := forge.Status{State: forge.Pending}
		if !stale {
			var err error
			if st, err = q.f.RefStatus(ctx, b.name, b.sha); err != nil {
				return err
			}
		}
		if st.State == forge.Pending && !stale {
			i++
			continue
		}
		if err := q.f.DeleteRef(ctx, b.name); err != nil {
			return err
		}
		q.diag = append(q.diag[:i], q.diag[i+1:]...)
		switch {
		case stale || st.State == forge.Success:
			for _, m := range b.members {
				delete(q.suspect, m.Number)
			}
		default:
			q.stats.RedBatches++
			if len(b.members) == 1 {
				delete(byNum, b.members[0].Number)
				if err := q.ejectBad(ctx, b.members[0], "CI failed on this PR alone: "+st.Detail); err != nil {
					return err
				}
				continue
			}
			q.splitSuspects(b.members, b.tree)
		}
	}
	return nil
}

// fillDiag starts isolation builds on the base tip while slots are free.
func (q *Queue) fillDiag(ctx context.Context, byNum map[int]forge.PR) error {
	for len(q.diag) < q.cfg.IsolationSlots && len(q.diagQ) > 0 {
		g := q.diagQ[0]
		q.diagQ = q.diagQ[1:]
		var live []forge.PR
		for _, m := range g.members {
			if cur, ok := byNum[m.Number]; ok && !cur.Hold {
				live = append(live, cur)
			} else {
				delete(q.suspect, m.Number)
			}
		}
		if len(live) == 0 {
			continue
		}
		parent, err := q.f.BaseTip(ctx, q.cfg.Base)
		if err != nil {
			return err
		}
		q.seq++
		name := fmt.Sprintf("%s/%s-%d", q.cfg.RefPrefix, q.cfg.RunID, q.seq)
		sha, err := q.f.CreateTempRef(ctx, name, parent, live)
		var ce *forge.ConflictError
		if errors.As(err, &ce) {
			delete(byNum, ce.PR)
			delete(q.suspect, ce.PR)
			q.diagQ = append([]suspectGroup{{members: without(live, ce.PR), tree: g.tree}}, q.diagQ...)
			if e := q.eject(ctx, ce.PR, "merge conflict with the queue ahead of it; rebase and re-queue"); e != nil {
				return e
			}
			continue
		}
		if err != nil {
			q.diagQ = append([]suspectGroup{g}, q.diagQ...)
			return err
		}
		if err := q.trigger(ctx, name, sha, live); err != nil {
			q.diagQ = append([]suspectGroup{g}, q.diagQ...)
			return err
		}
		// Counted only once the dispatch started a build, like fill does, so a
		// failing trigger spends no bisect budget it never used.
		q.stats.BatchesBuilt++
		q.stats.IsolationBuilds++
		g.tree.builds++
		q.diag = append(q.diag, &batch{name: name, sha: sha, parent: parent, members: live, isolated: true, tree: g.tree})
	}
	return nil
}
