package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/diagnose"
	"github.com/hivecommons/buzzsaw/internal/measure"
	"github.com/hivecommons/buzzsaw/internal/repostats"
	"github.com/hivecommons/buzzsaw/internal/reviewtime"
	"github.com/hivecommons/buzzsaw/internal/testutil"
)

// statsNow is the clock the tests record and read at: after the fixture's
// last job completion, so every sample is inside the rolling window.
var statsNow = testutil.Epoch.Add(2 * time.Hour)

// dropRepoStatsStore removes a repo's store from the process-wide registry,
// so tests do not leak entries into each other's views.
func dropRepoStatsStore(repo string) {
	repoStatsMu.Lock()
	delete(repoStatsStores, repo)
	repoStatsMu.Unlock()
}

// panelFixture runs one panel for repo against the shared fixture history
// and returns the source, so a test can refresh it again.
func panelFixture(repo, cacheDir string) Source {
	return Source{Repo: repo, Adapter: testutil.Fixture(), CacheDir: cacheDir, MinSamples: 2}
}

// TestPanelRecordsRepoStats covers the filling path: a panel refresh hands
// its per-change CI splits to the store, a second refresh does not double
// count them, and the view answers for the repository without calling the
// forge.
func TestPanelRecordsRepoStats(t *testing.T) {
	t.Setenv("BUZZSAW_REPO_STATS_MIN_SAMPLES", "2")
	repo := "acme/widgets"
	t.Cleanup(func() { dropRepoStatsStore(repo) })
	s := panelFixture(repo, t.TempDir())
	if _, err := Panel(context.Background(), s, statsNow, diagnose.Options{}); err != nil {
		t.Fatal(err)
	}
	d := RepoStatsView([]string{repo}, statsNow, "github-actions", "github")
	if len(d.Repos) != 1 || d.Repos[0].Repo != repo {
		t.Fatalf("repos = %+v, want only %s", d.Repos, repo)
	}
	rs := d.Repos[0]
	if rs.Backend != "github-actions" || rs.Forge != "github" {
		t.Errorf("backend/forge = %s/%s", rs.Backend, rs.Forge)
	}
	if rs.AsOf.IsZero() {
		t.Error("as_of is zero, want the refresh time")
	}
	if len(rs.Stages) != 1 || rs.Stages[0].Stage != repostats.StageChecks {
		t.Fatalf("stages = %+v, want only checks (the fake adapter has no review source)", rs.Stages)
	}
	c := rs.Stages[0]
	if c.Samples != 3 || c.P50Minutes == nil || c.Label != "measured" {
		t.Errorf("checks = %+v, want 3 samples with durations", c)
	}
	// A second refresh sees the same three merged PRs and must not count
	// them twice.
	if _, err := Panel(context.Background(), s, statsNow.Add(time.Minute), diagnose.Options{}); err != nil {
		t.Fatal(err)
	}
	d = RepoStatsView([]string{repo}, statsNow.Add(time.Minute), "github-actions", "github")
	if c := d.Repos[0].Stages[0]; c.Samples != 3 {
		t.Errorf("samples = %d, want 3 (deduplicated by PR)", c.Samples)
	}
}

// TestRepoStatsSurvivesRestart covers the restart: the store file reopens
// with the samples a previous process recorded, so a quiet repository keeps
// figures a fresh window would not have.
func TestRepoStatsSurvivesRestart(t *testing.T) {
	t.Setenv("BUZZSAW_REPO_STATS_MIN_SAMPLES", "2")
	repo := "acme/restart"
	t.Cleanup(func() { dropRepoStatsStore(repo) })
	dir := t.TempDir()
	s := panelFixture(repo, dir)
	if _, err := Panel(context.Background(), s, statsNow, diagnose.Options{}); err != nil {
		t.Fatal(err)
	}
	// Simulate the restart: drop the in-process store, then refresh again
	// from a cold process's empty registry.
	dropRepoStatsStore(repo)
	later := statsNow.Add(time.Minute)
	if _, err := Panel(context.Background(), s, later, diagnose.Options{}); err != nil {
		t.Fatal(err)
	}
	d := RepoStatsView([]string{repo}, later, "github-actions", "github")
	if len(d.Repos) != 1 || len(d.Repos[0].Stages) != 1 {
		t.Fatalf("repos = %+v, want the restarted store's stages", d.Repos)
	}
	if c := d.Repos[0].Stages[0]; c.Samples != 3 || c.P50Minutes == nil {
		t.Errorf("checks = %+v, want the 3 samples the file held across the restart", c)
	}
}

// TestRepoStatsViewCoversTwoRepos covers the one-answer shape: every
// recorded repository in one document, a filter that names one, and a named
// repository with no store yet keeping its place with no stages.
func TestRepoStatsViewCoversTwoRepos(t *testing.T) {
	t.Setenv("BUZZSAW_REPO_STATS_MIN_SAMPLES", "2")
	var repos []string
	for _, repo := range []string{"acme/two", "acme/one"} {
		repos = append(repos, repo)
		t.Cleanup(func() { dropRepoStatsStore(repo) })
		s := panelFixture(repo, t.TempDir())
		if _, err := Panel(context.Background(), s, statsNow, diagnose.Options{}); err != nil {
			t.Fatal(err)
		}
	}
	d := RepoStatsView(nil, statsNow, "tekton", "forgejo")
	if len(d.Repos) != 2 {
		t.Fatalf("repos = %+v, want both recorded repositories", d.Repos)
	}
	// Sorted by name, whatever order they were recorded in.
	if d.Repos[0].Repo != "acme/one" || d.Repos[1].Repo != "acme/two" {
		t.Errorf("repo order = %s, %s", d.Repos[0].Repo, d.Repos[1].Repo)
	}
	for _, rs := range d.Repos {
		if rs.Backend != "tekton" || rs.Forge != "forgejo" {
			t.Errorf("%s backend/forge = %s/%s", rs.Repo, rs.Backend, rs.Forge)
		}
		if len(rs.Stages) != 1 || rs.Stages[0].Samples != 3 {
			t.Errorf("%s stages = %+v", rs.Repo, rs.Stages)
		}
	}
	d = RepoStatsView([]string{"acme/one", "acme/missing", "acme/one"}, statsNow, "github-actions", "github")
	if len(d.Repos) != 2 {
		t.Fatalf("repos = %+v, want the named repositories without duplicates", d.Repos)
	}
	if d.Repos[0].Repo != "acme/one" || len(d.Repos[0].Stages) != 1 {
		t.Errorf("first repo = %+v, want acme/one with its stages", d.Repos[0])
	}
	if m := d.Repos[1]; m.Repo != "acme/missing" || len(m.Stages) != 0 || !m.AsOf.IsZero() {
		t.Errorf("missing repo = %+v, want no stages and no as_of", m)
	}
}

// TestRepoStatsSamples covers the shape of one panel's samples: the checks
// split keyed by PR, the review stages keyed by head, open clocks left out,
// and the whole wait (pending plus throttled) as review_wait.
func TestRepoStatsSamples(t *testing.T) {
	now := time.Now().UTC()
	ended := now.Add(-time.Hour)
	rep := measure.Report{ChangeSamples: []measure.ChangeSample{
		{PR: 7, HeadSHA: "h1", At: now, Wall: 20, Blocked: 5, Running: 15},
	}}
	wait, in := 30*time.Minute, 10*time.Minute
	clocks := []reviewtime.Clock{
		{SHA: "h1", Wait: &wait, InReview: &in, Ended: ended},
		{SHA: "h2", Wait: &wait, Ended: now, Open: true},
		{SHA: "h3", InReview: &in, Ended: ended, Estimated: true},
	}
	got := map[string]repostats.Sample{}
	for _, s := range repoStatsSamples(rep, clocks) {
		got[s.Key] = s
	}
	c := got["checks/7"]
	if c.Stage != repostats.StageChecks || c.Minutes != 20 || c.WaitMinutes == nil || *c.WaitMinutes != 5 || *c.RunMinutes != 15 || !c.At.Equal(now) {
		t.Errorf("checks/7 = %+v", c)
	}
	w := got["review_wait/h1"]
	if w.Stage != repostats.StageReviewWait || w.Minutes != 30 || !w.At.Equal(ended) {
		t.Errorf("review_wait/h1 = %+v, want the whole wait", w)
	}
	r := got["in_review/h1"]
	if r.Stage != repostats.StageInReview || r.Minutes != 10 {
		t.Errorf("in_review/h1 = %+v", r)
	}
	e := got["in_review/h3"]
	if e.Minutes != 10 || !e.Estimated {
		t.Errorf("in_review/h3 = %+v, want the estimate mark", e)
	}
	for _, key := range []string{"review_wait/h2", "review_wait/h3"} {
		if _, ok := got[key]; ok {
			t.Errorf("%s recorded: open clocks wait, and a head with no wait has no review_wait sample", key)
		}
	}
}

// TestRepoStatsNames covers the backend and forge naming for both backends:
// the default is the GitHub Actions backend on the GitHub forge, and the
// tekton backend names the forge that serves its PR state.
func TestRepoStatsNames(t *testing.T) {
	tests := []struct {
		name               string
		src                Source
		wantBackend, forge string
	}{
		{"default", Source{}, "github-actions", "github"},
		{"github actions", Source{Backend: "github-actions"}, "github-actions", "github"},
		{"tekton default pr source", Source{Backend: "tekton"}, "tekton", "github"},
		{"tekton forgejo", Source{Backend: "tekton", PRSource: "forgejo"}, "tekton", "forgejo"},
		{"tekton gitea is case insensitive", Source{Backend: "tekton", PRSource: "Gitea"}, "tekton", "gitea"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			backend, forge := RepoStatsNames(tt.src)
			if backend != tt.wantBackend || forge != tt.forge {
				t.Errorf("names = %s/%s, want %s/%s", backend, forge, tt.wantBackend, tt.forge)
			}
		})
	}
}

// TestRecordRepoStatsLogsWriteFailure covers the degraded path: a store that
// cannot be saved does not fail the panel; the failure is logged and the
// in-memory figures still answer.
func TestRecordRepoStatsLogsWriteFailure(t *testing.T) {
	repo := "acme/unwritable"
	t.Cleanup(func() { dropRepoStatsStore(repo) })
	dir := t.TempDir()
	// A directory where the store file would go makes every save fail.
	storePath := filepath.Join(dir, repoStatsDir, strings.NewReplacer("/", "__").Replace(repo)+repoStatsFileExt)
	if err := os.MkdirAll(storePath, 0o755); err != nil {
		t.Fatal(err)
	}
	log, restore := testutil.CaptureLog()
	defer restore()
	s := panelFixture(repo, dir)
	if _, err := Panel(context.Background(), s, statsNow, diagnose.Options{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log.String(), "repo stats write failed repo="+repo) {
		t.Errorf("log does not name the write failure:\n%s", log)
	}
	// The in-memory figures still answer.
	d := RepoStatsView([]string{repo}, statsNow, "github-actions", "github")
	if len(d.Repos) != 1 || len(d.Repos[0].Stages) != 1 || d.Repos[0].Stages[0].Samples != 3 {
		t.Errorf("repos = %+v, want the in-memory samples", d.Repos)
	}
}

// TestPruneRepoStatsStores covers the telemetry pruning: stores of repos no
// longer served are dropped, and beyond the cap the least recently used go.
func TestPruneRepoStatsStores(t *testing.T) {
	t.Setenv("BUZZSAW_REPO_STATS_MIN_SAMPLES", "2")
	for _, repo := range []string{"acme/kept", "acme/gone", "acme/lru"} {
		t.Cleanup(func() { dropRepoStatsStore(repo) })
		s := panelFixture(repo, t.TempDir())
		if _, err := Panel(context.Background(), s, statsNow, diagnose.Options{}); err != nil {
			t.Fatal(err)
		}
	}
	// Make acme/kept the most recently used store.
	repoStatsMu.Lock()
	repoStatsStores["acme/kept"].used = time.Now().Add(time.Hour)
	repoStatsMu.Unlock()
	pruneRepoStatsStores(map[string]bool{"acme/kept": true, "acme/gone": false, "acme/lru": true}, 1)
	repoStatsMu.Lock()
	held, kept := len(repoStatsStores), repoStatsStores["acme/kept"] != nil
	repoStatsMu.Unlock()
	if held != 1 || !kept {
		t.Errorf("held=%d kept=%v, want only the live, most recently used store", held, kept)
	}
}
