package mergeq

import (
	"context"
	"sort"
	"strconv"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/citrigger"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

// reviewWait tracks how long one head has waited for its reviews.
type reviewWait struct {
	sha   string
	since time.Time
}

// bisectTree is the build budget of one red batch's isolation.
type bisectTree struct{ builds int }

// New applies defaults.
func New(f forge.Forge, cfg Config) *Queue {
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = defaultBatchSize
	}
	if cfg.Depth <= 0 {
		cfg.Depth = defaultDepth
	}
	if cfg.RefPrefix == "" {
		cfg.RefPrefix = defaultRefPrefix
	}
	if cfg.Trigger == nil {
		cfg.Trigger = citrigger.Noop{}
	}
	if cfg.BisectFanout < bisectFanout {
		cfg.BisectFanout = bisectFanout
	}
	if cfg.IsolationSlots <= 0 {
		cfg.IsolationSlots = cfg.Depth
	}
	if cfg.MinBatch <= 0 {
		cfg.MinBatch = 1
	}
	if cfg.MinBatch > cfg.BatchSize {
		cfg.MinBatch = cfg.BatchSize
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.RunID == "" {
		cfg.RunID = strconv.FormatInt(cfg.Now().Unix(), 36)
	}
	q := &Queue{cfg: cfg, f: f, seen: map[int]time.Time{}, waits: map[int]reviewWait{}, curB: cfg.BatchSize,
		suspect: map[int]bool{}, badHead: map[int]string{}, health: tickHealth{start: cfg.Now()}}
	// Seed the cached snapshot so a scrape that finds even the first tick
	// still running serves the starting zeroes rather than nothing; every
	// finished tick replaces it, so a blocked scrape never reports zeroes
	// where earlier scrapes saw counters, which Prometheus would read as a
	// counter reset.
	s := q.snapshotLocked()
	q.last.Store(&s)
	return q
}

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

func (q *Queue) parent(ctx context.Context, isolated bool) (string, error) {
	if n := len(q.pipeline); n > 0 && !isolated {
		return q.pipeline[n-1].sha, nil
	}
	return q.f.BaseTip(ctx, q.cfg.Base)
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
