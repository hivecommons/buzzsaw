package app

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hivecommons/buzzsaw/internal/measure"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forges"
	"github.com/hivecommons/buzzsaw/internal/oplog"
	"github.com/hivecommons/buzzsaw/internal/repostats"
	"github.com/hivecommons/buzzsaw/internal/reviewtime"
)

const (
	// repoStatsDir is the cache subdirectory holding the per-repository
	// sample stores, next to the history stores; repoStatsFileExt is the
	// store file suffix.
	repoStatsDir     = "repostats"
	repoStatsFileExt = ".json"
)

var (
	repoStatsMu     sync.Mutex
	repoStatsStores = map[string]*heldRepoStats{}

	// repoStatsLogf logs store write failures; tests may redirect it.
	repoStatsLogf = oplog.Errorf
)

// heldRepoStats is an open repo-stats store with what pruning needs to decide
// whether to keep it.
type heldRepoStats struct {
	*repostats.Store
	repo string
	used time.Time
}

// repoStatsStore returns the shared store for the source's repository. Unlike
// the history store it is never nil: with caching disabled the samples are
// kept in memory only, so the endpoint still answers with what the process
// has learned since startup.
func (s Source) repoStatsStore() *repostats.Store {
	var path string
	if !s.NoCache {
		dir := s.CacheDir
		if dir == "" {
			dir = DefaultCacheDir()
		}
		name := strings.NewReplacer("/", "__").Replace(s.Repo)
		path = filepath.Join(dir, repoStatsDir, name+repoStatsFileExt)
	}
	repoStatsMu.Lock()
	defer repoStatsMu.Unlock()
	st := repoStatsStores[s.Repo]
	if st == nil {
		st = &heldRepoStats{Store: repostats.Open(path, repostats.WindowFromEnv(), repostats.MaxSamplesFromEnv()), repo: s.Repo}
		repoStatsStores[s.Repo] = st
	}
	st.used = time.Now()
	return st.Store
}

// recordRepoStats turns one computed panel into per-change stage samples and
// records them, so the learned durations answer without calling the forge.
// It reuses what the panel refresh already read: no extra API call is made.
// A store write failure does not fail the panel; it is logged, and the
// endpoint keeps serving the in-memory figures.
func (s Source) recordRepoStats(st *repostats.Store, rep measure.Report, clocks []reviewtime.Clock, now time.Time) {
	if st == nil {
		return
	}
	if err := st.Record(now, repoStatsSamples(rep, clocks)); err != nil {
		repoStatsLogf("repo stats write failed repo=%s: %v", s.Repo, err)
	}
}

// repoStatsSamples builds the stage samples of one panel: the checks stage
// from the per merged change CI splits, and the review stages from the closed
// head clocks. review_wait is the whole wait from review eligibility to the
// first review start (review_pending plus review_throttled); in_review is
// first review start to last review done. Open clocks are left out: their
// end is not known yet, and a later refresh records them closed.
func repoStatsSamples(rep measure.Report, clocks []reviewtime.Clock) []repostats.Sample {
	var out []repostats.Sample
	for _, cs := range rep.ChangeSamples {
		wait, run := cs.Blocked, cs.Running
		out = append(out, repostats.Sample{
			Stage: repostats.StageChecks, Key: fmt.Sprintf("%s/%d", repostats.StageChecks, cs.PR),
			Minutes: cs.Wall, At: cs.At, WaitMinutes: &wait, RunMinutes: &run,
		})
	}
	for _, c := range clocks {
		if c.Open || c.Ended.IsZero() {
			continue
		}
		if total := c.Total(); total != nil {
			out = append(out, repostats.Sample{
				Stage: repostats.StageReviewWait, Key: repostats.StageReviewWait + "/" + c.SHA,
				Minutes: total.Minutes(), At: c.Ended, Estimated: c.Estimated,
			})
		}
		if c.InReview != nil {
			out = append(out, repostats.Sample{
				Stage: repostats.StageInReview, Key: repostats.StageInReview + "/" + c.SHA,
				Minutes: c.InReview.Minutes(), At: c.Ended, Estimated: c.Estimated,
			})
		}
	}
	return out
}

// RepoStatsNames reports the CI backend and forge names a repo-stats document
// uses for a source: the configured backend (github-actions by default) and
// the forge serving PR state (github unless the tekton backend names
// another). The names only say which backend and forge serve the repository.
func RepoStatsNames(s Source) (backend, forge string) {
	backend = s.Backend
	if backend == "" {
		backend = "github-actions"
	}
	forge = forges.GitHub
	if backend == "tekton" {
		forge = forges.Normalize(s.PRSource)
	}
	return backend, forge
}

// RepoStatsView aggregates the recorded samples into one document. repos nil
// or empty means every repository recorded in this process, sorted by name;
// named repositories appear in the order asked for, and one that has no store
// yet appears with no stages, so a configured repository whose first refresh
// failed is still answered with its error rather than being hidden.
func RepoStatsView(repos []string, now time.Time, backend, forge string) repostats.Doc {
	d := repostats.Doc{SchemaVersion: repostats.SchemaVersion, WindowHours: repostats.WindowFromEnv().Hours(),
		MinSamples: repostats.MinSamplesFromEnv(), Repos: []repostats.RepoStats{}}
	entry := func(repo string, st *repostats.Store) repostats.RepoStats {
		rs := repostats.RepoStats{Repo: repo, Forge: forge, Backend: backend, Stages: []repostats.Stage{}}
		if st != nil {
			rs.AsOf = st.LastRecord()
			rs.Stages = st.Stats(now, d.MinSamples)
		}
		return rs
	}
	repoStatsMu.Lock()
	defer repoStatsMu.Unlock()
	if len(repos) == 0 {
		for _, r := range slices.Sorted(maps.Keys(repoStatsStores)) {
			d.Repos = append(d.Repos, entry(r, repoStatsStores[r].Store))
		}
		return d
	}
	seen := make(map[string]bool, len(repos))
	for _, r := range repos {
		if seen[r] {
			continue
		}
		seen[r] = true
		var st *repostats.Store
		if h := repoStatsStores[r]; h != nil {
			st = h.Store
		}
		d.Repos = append(d.Repos, entry(r, st))
	}
	return d
}

// pruneRepoStatsStores drops the stores of every repo not in live, then the
// least recently used beyond maxStores, like the history stores. A dropped
// store loses nothing that was saved; the next panel for its repo reopens
// the file.
func pruneRepoStatsStores(live map[string]bool, maxStores int) {
	repoStatsMu.Lock()
	defer repoStatsMu.Unlock()
	maps.DeleteFunc(repoStatsStores, func(_ string, h *heldRepoStats) bool { return !live[h.repo] })
	if maxStores <= 0 || len(repoStatsStores) <= maxStores {
		return
	}
	oldestFirst := slices.SortedFunc(maps.Keys(repoStatsStores), func(a, b string) int {
		return repoStatsStores[a].used.Compare(repoStatsStores[b].used)
	})
	for _, repo := range oldestFirst[:len(repoStatsStores)-maxStores] {
		delete(repoStatsStores, repo)
	}
}
