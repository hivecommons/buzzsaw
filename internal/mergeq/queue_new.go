package mergeq

import (
	"context"
	"errors"
	"fmt"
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

// maxBadMemory bounds the remembered failing heads; the map resets past it.
const maxBadMemory = 10000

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
	return &Queue{cfg: cfg, f: f, seen: map[int]time.Time{}, waits: map[int]reviewWait{}, curB: cfg.BatchSize,
		suspect: map[int]bool{}, badHead: map[int]string{}, health: tickHealth{start: cfg.Now()}}
}

func (q *Queue) bisect(ctx context.Context, b *batch, detail string, byNum map[int]forge.PR) error {
	q.stats.RedBatches++
	if len(b.members) > 1 {
		q.shrinkBatch()
	}
	if len(b.members) == 1 {
		delete(byNum, b.members[0].Number)
		return q.ejectBad(ctx, b.members[0], "CI failed on this PR alone: "+detail)
	}
	q.stats.Bisects++
	if q.cfg.IsolateFailures {
		tree := b.tree
		if tree == nil {
			tree = &bisectTree{builds: 1}
		}
		q.splitSuspects(b.members, tree)
		return nil
	}
	half := (len(b.members) + bisectFanout - 1) / bisectFanout
	groups := [][]forge.PR{b.members[:half], b.members[half:]}
	q.fixed = append(groups, q.fixed...)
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
		q.stats.BatchesBuilt++
		q.stats.IsolationBuilds++
		g.tree.builds++
		if err := q.trigger(ctx, name, sha, live); err != nil {
			q.diagQ = append([]suspectGroup{g}, q.diagQ...)
			return err
		}
		q.diag = append(q.diag, &batch{name: name, sha: sha, parent: parent, members: live, isolated: true, tree: g.tree})
	}
	return nil
}
