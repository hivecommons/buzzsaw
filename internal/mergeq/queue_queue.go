package mergeq

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

// Queue is not safe for concurrent Tick calls.
type Queue struct {
	mu       sync.Mutex
	cfg      Config
	curB     int // current batch target (AdaptiveBatch)
	cleaned  bool
	queued   int
	held     int
	oldest   time.Time
	f        forge.Forge
	pipeline []*batch
	fixed    [][]forge.PR
	diag     []*batch // isolation builds in flight (IsolateFailures)
	diagQ    []suspectGroup
	suspect  map[int]bool
	badHead  map[int]string // PR number -> head that failed CI alone
	seen     map[int]time.Time
	seq      int
	stats    Stats
	health   tickHealth // tick outcomes for metrics
	waits    map[int]reviewWait
	rv       reviewView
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

// validate drops every batch from the first one whose inputs changed. An
// isolated batch stands alone: only it is dropped.
func (q *Queue) validate(ctx context.Context, byNum map[int]forge.PR) error {
	tip, err := q.f.BaseTip(ctx, q.cfg.Base)
	if err != nil {
		return err
	}
	for i := 0; i < len(q.pipeline); {
		b := q.pipeline[i]
		bad := b.parent != tip && (b.isolated || i == 0)
		if bad {
			q.stats.BaseMovedCount++
		}
		for _, m := range b.members {
			cur, ok := byNum[m.Number]
			if !ok || cur.Hold || cur.HeadSHA != m.HeadSHA {
				bad = true
			}
		}
		switch {
		case !bad:
			i++
		case b.isolated:
			if err := q.dropIsolated(ctx, i); err != nil {
				return err
			}
		default:
			return q.invalidateFrom(ctx, i)
		}
	}
	return nil
}

// dropIsolated deletes the isolated batch at i and returns its group to the front.
func (q *Queue) dropIsolated(ctx context.Context, i int) error {
	b := q.pipeline[i]
	if err := q.f.DeleteRef(ctx, b.name); err != nil {
		return err
	}
	q.stats.Invalidations++
	q.fixed = append([][]forge.PR{b.members}, q.fixed...)
	q.pipeline = append(q.pipeline[:i], q.pipeline[i+1:]...)
	return nil
}

// invalidateFrom deletes batches i.. and returns frozen groups to the front.
func (q *Queue) invalidateFrom(ctx context.Context, i int) error {
	var back [][]forge.PR
	for _, b := range q.pipeline[i:] {
		if err := q.f.DeleteRef(ctx, b.name); err != nil {
			return err
		}
		q.stats.Invalidations++
		if b.fixed {
			back = append(back, b.members)
		}
	}
	q.fixed = append(back, q.fixed...)
	q.pipeline = q.pipeline[:i]
	return nil
}

// land fast-forwards a green batch, tells its PRs and removes its branch.
// A notice that fails to post does not roll the landing back: the base branch
// already moved, so the failure is only counted in Stats.LandCommentErrors
// and recorded by the forge decorator's event log.
func (q *Queue) land(ctx context.Context, b *batch, byNum map[int]forge.PR) error {
	if err := q.f.FastForward(ctx, q.cfg.Base, b.sha); err != nil {
		return err
	}
	for _, m := range b.members {
		if err := q.f.Comment(ctx, m.Number, fmt.Sprintf("Merged by buzzsaw queue in %s.", short(b.sha))); err != nil {
			q.stats.LandCommentErrors++
		}
		delete(byNum, m.Number)
	}
	q.stats.Landed += len(b.members)
	q.stats.GreenBatches++
	q.growBatch()
	return q.f.DeleteRef(ctx, b.name)
}

func (q *Queue) advance(ctx context.Context, byNum map[int]forge.PR) error {
	if len(q.pipeline) > 0 && q.pipeline[0].isolated {
		return q.advanceIsolated(ctx, byNum)
	}
	for len(q.pipeline) > 0 {
		b := q.pipeline[0]
		st, err := q.f.RefStatus(ctx, b.name, b.sha)
		if err != nil {
			return err
		}
		switch st.State {
		case forge.Pending:
			return nil
		case forge.Success:
			if err := q.land(ctx, b, byNum); err != nil {
				if errors.Is(err, forge.ErrBaseMoved) {
					q.stats.BaseMovedCount++
					return q.invalidateFrom(ctx, 0)
				}
				return err
			}
			q.pipeline = q.pipeline[1:]
		case forge.Failure:
			// Everything behind a red batch contains it.
			if err := q.invalidateFrom(ctx, 1); err != nil {
				return err
			}
			if err := q.f.DeleteRef(ctx, b.name); err != nil {
				return err
			}
			q.pipeline = nil
			return q.bisect(ctx, b, st.Detail, byNum)
		}
	}
	return nil
}

// advanceIsolated settles every finished isolated batch, in any order: each is
// built on the base tip, so a green one lands while a red sibling is isolated.
func (q *Queue) advanceIsolated(ctx context.Context, byNum map[int]forge.PR) error {
	for i := 0; i < len(q.pipeline); {
		b := q.pipeline[i]
		st, err := q.f.RefStatus(ctx, b.name, b.sha)
		if err != nil {
			return err
		}
		switch st.State {
		case forge.Pending:
			i++
		case forge.Failure:
			if err := q.f.DeleteRef(ctx, b.name); err != nil {
				return err
			}
			q.pipeline = append(q.pipeline[:i], q.pipeline[i+1:]...)
			if err := q.bisect(ctx, b, st.Detail, byNum); err != nil {
				return err
			}
		case forge.Success:
			tip, err := q.f.BaseTip(ctx, q.cfg.Base)
			if err != nil {
				return err
			}
			if b.parent != tip {
				if err := q.dropIsolated(ctx, i); err != nil {
					return err
				}
				continue
			}
			if err := q.land(ctx, b, byNum); err != nil {
				if errors.Is(err, forge.ErrBaseMoved) {
					q.stats.BaseMovedCount++
					if err := q.dropIsolated(ctx, i); err != nil {
						return err
					}
					continue
				}
				return err
			}
			q.pipeline = append(q.pipeline[:i], q.pipeline[i+1:]...)
		}
	}
	return nil
}

func (q *Queue) eject(ctx context.Context, n int, reason string) error {
	q.stats.Ejected++
	return q.f.Dequeue(ctx, n, reason)
}

// cleanupAfterTrigger deletes a temporary branch whose build could not even be
// triggered. The trigger error still propagates and the caller keeps running;
// a delete that also fails is counted through count and joined to that error,
// so the branch that would otherwise leak silently is visible in metrics and
// on the tick's log line instead of being discarded.
func cleanupAfterTrigger(ctx context.Context, f forge.Forge, name string, err error, count *int) error {
	if delErr := f.DeleteRef(ctx, name); delErr != nil {
		*count++
		return errors.Join(err, fmt.Errorf("delete %s: %w", name, delErr))
	}
	return err
}

func short(sha string) string {
	const n = 8
	if len(sha) > n {
		return sha[:n]
	}
	return sha
}

// cleanOrphans deletes temporary branches a crashed earlier run left under this
// queue's prefix. Only forges that can list branches support it; others leave
// them for an operator.
func (q *Queue) cleanOrphans(ctx context.Context) error {
	if q.cleaned {
		return nil
	}
	l, ok := q.f.(forge.RefLister)
	if !ok {
		q.cleaned = true
		return nil
	}
	names, err := l.ListRefs(ctx, q.cfg.RefPrefix+"/")
	if err != nil {
		return err
	}
	for _, n := range names {
		if err := q.f.DeleteRef(ctx, n); err != nil {
			return err
		}
		q.stats.OrphansRemoved++
	}
	q.cleaned = true
	return nil
}
