package mergeq_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq"
	"github.com/hivecommons/buzzsaw/internal/mergeq/citrigger"
	"github.com/hivecommons/buzzsaw/internal/mergeq/fake"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

func TestByPathAndByOwnersRoute(t *testing.T) {
	const fallback = "lane-fallback"
	byPath := mergeq.ByPath([]mergeq.PathRule{
		{Prefix: "api/", Lane: "lane-api"},
		{Prefix: "web", Lane: "lane-web"},
	}, fallback)
	owners := `# comment
*            @org/core
/web/        @org/web
docs/        @org/docs
*.proto      @org/api
/api/db.go   @org/data
`
	byOwners := mergeq.ByOwners(owners, map[string]string{
		"@org/web": "lane-web", "@org/api": "lane-api", "@org/data": "lane-data", "@org/docs": "lane-docs",
	}, fallback)
	tests := []struct {
		name   string
		files  []string
		path   string
		owners string
	}{
		{"unknown files", nil, fallback, fallback},
		{"api file", []string{"api/x.go"}, "lane-api", fallback},
		{"web file", []string{"web/app.js"}, "lane-web", "lane-web"},
		{"web prefix is a dir not a name prefix", []string{"website/x"}, fallback, fallback},
		{"first rule wins across lanes", []string{"web/a", "api/b"}, "lane-api", "lane-web"},
		{"nested docs dir", []string{"pkg/docs/x.md"}, fallback, "lane-docs"},
		{"glob any depth", []string{"svc/a/b.proto"}, fallback, "lane-api"},
		{"exact path, last match wins", []string{"api/db.go"}, "lane-api", "lane-data"},
		{"catch-all owner unmapped", []string{"README.md"}, fallback, fallback},
	}
	for _, tc := range tests {
		pr := forge.PR{Number: 1, Files: tc.files}
		if got := byPath(pr); got != tc.path {
			t.Errorf("%s: ByPath = %s, want %s", tc.name, got, tc.path)
		}
		if got := byOwners(pr); got != tc.owners {
			t.Errorf("%s: ByOwners = %s, want %s", tc.name, got, tc.owners)
		}
	}
}

// integrationRig runs path-routed lanes and the integration lane on the fake host.
type integrationRig struct {
	f *fake.Forge
	c *clock
	p *mergeq.Partitioned
	g *mergeq.Integrator
}

func newIntegrationRig(t *testing.T, n int) integrationRig {
	t.Helper()
	f, c, defs := laneSetup(n)
	rules := []mergeq.PathRule{{Prefix: "a/", Lane: defs[0].Name}, {Prefix: "b/", Lane: defs[1].Name}, {Prefix: "c/", Lane: defs[2].Name}}
	cfg := mergeq.Config{BatchSize: 2, Depth: 2, MaxWait: time.Minute, Now: c.now}
	p, err := mergeq.NewPartitioned(f, mergeq.ByPath(rules, defs[0].Name), defs, cfg)
	if err != nil {
		t.Fatal(err)
	}
	g, err := mergeq.NewIntegrator(f, defs, mergeq.IntegratorConfig{Trunk: base, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	return integrationRig{f, c, p, g}
}

func (r integrationRig) run(t *testing.T, d time.Duration) {
	t.Helper()
	for end := r.c.t.Add(d); r.c.t.Before(end); r.c.t = r.c.t.Add(tick) {
		if err := r.p.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := r.g.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPathRoutedLanesIntegrateIntoTrunk(t *testing.T) {
	const n = 3
	r := newIntegrationRig(t, n)
	dirs := []string{"a", "b", "c"}
	heads := map[int]string{}
	for i := 1; i <= 9; i++ {
		d := dirs[i%n]
		heads[i] = r.f.AddPR(i, mergeq.LaneName(i%n), map[string]string{d + "/f" + string(rune('0'+i)): "x"}, 0)
		r.f.Enqueue(i)
	}
	r.run(t, 4*time.Hour)
	trunk, _ := r.f.BaseTip(context.Background(), base)
	for i, h := range heads {
		if !r.f.Merged(i, mergeq.LaneName(i%n)) {
			t.Errorf("PR %d not merged on its lane", i)
		}
		if !r.f.Contains(trunk, h) {
			t.Errorf("PR %d never reached the trunk", i)
		}
	}
	if r.g.Stats().Integrations == 0 {
		t.Fatal("integration lane recorded no integrations")
	}
	for _, ref := range r.f.Refs() {
		if strings.HasPrefix(ref, "buzzsaw/integrate/") {
			t.Fatalf("integration branch left behind: %s", ref)
		}
	}
}

func TestIntegratorSkipsConflictingLaneAndLandsTheRest(t *testing.T) {
	r := newIntegrationRig(t, 3)
	// Lanes a and b both rewrite the same file, so they cannot both reach the trunk.
	ha := r.f.AddPR(1, mergeq.LaneName(0), map[string]string{"a/x": "1", "shared": "from-a"}, 0)
	hb := r.f.AddPR(2, mergeq.LaneName(1), map[string]string{"b/x": "1", "shared": "from-b"}, 0)
	hc := r.f.AddPR(3, mergeq.LaneName(2), map[string]string{"c/x": "1"}, 0)
	for i := 1; i <= 3; i++ {
		r.f.Enqueue(i)
	}
	r.run(t, 4*time.Hour)
	trunk, _ := r.f.BaseTip(context.Background(), base)
	if !r.f.Contains(trunk, ha) || !r.f.Contains(trunk, hc) {
		t.Fatal("the non-conflicting lanes must reach the trunk")
	}
	if r.f.Contains(trunk, hb) {
		t.Fatal("the conflicting lane must not reach the trunk")
	}
	if r.g.Stats().Conflicts == 0 {
		t.Fatal("expected a recorded conflict")
	}
}

func TestIntegratorRejectsEmptyConfig(t *testing.T) {
	f, _, defs := laneSetup(1)
	if _, err := mergeq.NewIntegrator(f, defs, mergeq.IntegratorConfig{}); err == nil {
		t.Fatal("a missing trunk must be rejected")
	}
	if _, err := mergeq.NewIntegrator(f, nil, mergeq.IntegratorConfig{Trunk: base}); err == nil {
		t.Fatal("no lanes must be rejected")
	}
}

// failDeleteForge fails DeleteRef while fail is set.
type failDeleteForge struct {
	*fake.Forge
	fail bool
}

func (d *failDeleteForge) DeleteRef(ctx context.Context, name string) error {
	if d.fail {
		return errors.New("delete refused")
	}
	return d.Forge.DeleteRef(ctx, name)
}

// failTrigger always fails to dispatch CI.
type failTrigger struct{}

func (failTrigger) Trigger(context.Context, citrigger.Target) error {
	return errors.New("dispatch refused")
}

func TestIntegratorSweepsRefsFromEarlierRun(t *testing.T) {
	r := newIntegrationRig(t, 3)
	tip, _ := r.f.BaseTip(context.Background(), base)
	for _, n := range []string{"buzzsaw/integrate/old-1", "buzzsaw/integrate/old-2"} {
		if _, err := r.f.CreateTempRef(context.Background(), n, tip, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.g.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := r.g.Stats().OrphansRemoved; got != 2 {
		t.Fatalf("OrphansRemoved = %d, want 2", got)
	}
	for _, ref := range r.f.Refs() {
		if strings.HasPrefix(ref, "buzzsaw/integrate/") {
			t.Fatalf("stale integration branch survived: %s", ref)
		}
	}
}

func TestIntegratorCountsFailedCleanupAndKeepsTriggerError(t *testing.T) {
	f, c, defs := laneSetup(2)
	df := &failDeleteForge{Forge: f, fail: true}
	var logged []string
	g, err := mergeq.NewIntegrator(df, defs, mergeq.IntegratorConfig{
		Trunk: base, Now: c.now, Trigger: failTrigger{},
		Logf: func(format string, args ...any) { logged = append(logged, fmt.Sprintf(format, args...)) },
	})
	if err != nil {
		t.Fatal(err)
	}
	// A commit on a lane base makes the lane tip differ from the trunk.
	f.AddPR(1, defs[0].Name, map[string]string{"a/x": "1"}, 0)
	f.Enqueue(1)
	p, err := mergeq.NewPartitioned(f, mergeq.ByPath(nil, defs[0].Name), defs, mergeq.Config{BatchSize: 1, Depth: 1, MaxWait: time.Minute, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 40 && g.Stats().CleanupErrors == 0; i++ {
		_ = p.Tick(context.Background())
		err = g.Tick(context.Background())
		c.t = c.t.Add(tick)
	}
	if err == nil || !strings.Contains(err.Error(), "dispatch refused") {
		t.Fatalf("trigger error must propagate, got %v", err)
	}
	if got := g.Stats().CleanupErrors; got != 1 {
		t.Fatalf("CleanupErrors = %d, want 1", got)
	}
	if len(logged) != 1 || !strings.Contains(logged[0], "delete refused") {
		t.Fatalf("logged = %q", logged)
	}
}

func TestIntegratorSnapshotExposesCounters(t *testing.T) {
	s := mergeq.IntegratorSnapshot{Stats: mergeq.IntegratorStats{Integrations: 3, Builds: 5, Conflicts: 2, Failures: 1, OrphansRemoved: 4, CleanupErrors: 6}}
	var b strings.Builder
	s.WritePrometheus(&b)
	for _, want := range []string{
		"buzzsaw_queue_integrate_integrations_total 3\n",
		"buzzsaw_queue_integrate_builds_total 5\n",
		"buzzsaw_queue_integrate_conflicts_total 2\n",
		"buzzsaw_queue_integrate_failures_total 1\n",
		"buzzsaw_queue_integrate_orphans_removed_total 4\n",
		"buzzsaw_queue_integrate_cleanup_errors_total 6\n",
	} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("exposition missing %q", want)
		}
	}
}
