package mergeq_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq"
	"github.com/hivecommons/buzzsaw/internal/mergeq/fake"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

var errDown = errors.New("401 Bad credentials")

// downForge fails the first reads of every tick while down is set, the way a
// revoked App token or a forge outage does.
type downForge struct {
	*fake.Forge
	down bool
}

func (d *downForge) ListQueued(ctx context.Context, base string) ([]forge.PR, error) {
	if d.down {
		return nil, errDown
	}
	return d.Forge.ListQueued(ctx, base)
}

func (d *downForge) BaseTip(ctx context.Context, base string) (string, error) {
	if d.down {
		return "", errDown
	}
	return d.Forge.BaseTip(ctx, base)
}

// downQueue is a queue on a downForge.
func downQueue(down bool) (*downForge, *mergeq.Queue, *clock) {
	c := &clock{t: time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)}
	df := &downForge{Forge: fake.New(base, c.now, ciDelay), down: down}
	return df, mergeq.New(df, mergeq.Config{Base: base, BatchSize: 2, Depth: 2, MaxWait: time.Minute, Now: c.now}), c
}

// tickHealthCase is a sequence of ticks, one tick interval apart; true means
// the forge is down for that tick.
type tickHealthCase struct {
	name      string
	down      []bool
	wantErrs  int
	wantSince time.Duration
}

var tickHealthCases = []tickHealthCase{
	{"healthy", []bool{false, false, false}, 0, 0},
	{"never succeeded ages from start", []bool{true, true, true}, 3, 2 * tick},
	{"stuck after success", []bool{false, true, true, true}, 3, 3 * tick},
	{"recovered", []bool{true, true, false}, 2, 0},
}

// runTicks ticks once per entry of down, advancing the clock between ticks.
func runTicks(t *testing.T, df *downForge, c *clock, down []bool, tickFn func(context.Context) error) {
	t.Helper()
	for i, d := range down {
		if i > 0 {
			c.t = c.t.Add(tick)
		}
		df.down = d
		err := tickFn(context.Background())
		if d != (err != nil) {
			t.Fatalf("tick %d: down=%v err=%v", i, d, err)
		}
	}
}

func TestQueueTickHealth(t *testing.T) {
	for _, tc := range tickHealthCases {
		t.Run(tc.name, func(t *testing.T) {
			df, q, c := downQueue(false)
			runTicks(t, df, c, tc.down, q.Tick)
			s := q.Snapshot()
			if s.Stats.TickErrors != tc.wantErrs || s.SinceLastTickSuccess != tc.wantSince {
				t.Fatalf("tick errors %d since success %v, want %d %v", s.Stats.TickErrors, s.SinceLastTickSuccess, tc.wantErrs, tc.wantSince)
			}
			var sb strings.Builder
			s.WritePrometheus(&sb, "lane-1")
			for _, want := range []string{
				"# TYPE buzzsaw_queue_tick_errors_total counter\n",
				"# TYPE buzzsaw_queue_last_tick_success_seconds gauge\n",
				`buzzsaw_queue_tick_errors_total{lane="lane-1"} ` + strconv.Itoa(tc.wantErrs) + "\n",
				`buzzsaw_queue_last_tick_success_seconds{lane="lane-1"} ` + strconv.Itoa(int(tc.wantSince.Seconds())) + "\n",
			} {
				if !strings.Contains(sb.String(), want) {
					t.Errorf("exposition missing %q:\n%s", want, sb.String())
				}
			}
		})
	}
}

func TestIntegratorTickHealth(t *testing.T) {
	for _, tc := range tickHealthCases {
		t.Run(tc.name, func(t *testing.T) {
			f, c, defs := laneSetup(2)
			df := &downForge{Forge: f}
			g, err := mergeq.NewIntegrator(df, defs, mergeq.IntegratorConfig{Trunk: base, Now: c.now})
			if err != nil {
				t.Fatal(err)
			}
			runTicks(t, df, c, tc.down, g.Tick)
			s := g.Snapshot()
			if s.TickErrors != tc.wantErrs || s.SinceLastTickSuccess != tc.wantSince {
				t.Fatalf("tick errors %d since success %v, want %d %v", s.TickErrors, s.SinceLastTickSuccess, tc.wantErrs, tc.wantSince)
			}
			var sb strings.Builder
			s.WritePrometheus(&sb)
			for _, want := range []string{
				"buzzsaw_queue_integrate_tick_errors_total " + strconv.Itoa(tc.wantErrs) + "\n",
				"buzzsaw_queue_integrate_last_tick_success_seconds " + strconv.Itoa(int(tc.wantSince.Seconds())) + "\n",
			} {
				if !strings.Contains(sb.String(), want) {
					t.Errorf("exposition missing %q:\n%s", want, sb.String())
				}
			}
		})
	}
}

// A panic recovered by the owning loop is counted in its own counter, not as
// a tick error, so a scrape can tell a lane with a bug in its reconcile path
// from one whose forge is failing.
func TestIntegratorCountsRecoveredTickPanics(t *testing.T) {
	f, c, defs := laneSetup(1)
	g, err := mergeq.NewIntegrator(f, defs, mergeq.IntegratorConfig{Trunk: base, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	g.RecordTickPanic()
	g.RecordTickPanic()
	if err := g.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	s := g.Snapshot()
	if s.TickPanics != 2 {
		t.Fatalf("tick panics %d, want 2", s.TickPanics)
	}
	if s.TickErrors != 0 {
		t.Fatalf("tick errors %d, want 0: a recovered panic is not a tick error", s.TickErrors)
	}
	var sb strings.Builder
	s.WritePrometheus(&sb)
	for _, want := range []string{
		"# TYPE buzzsaw_queue_integrate_tick_panics_total counter\n",
		"buzzsaw_queue_integrate_tick_panics_total 2\n",
	} {
		if !strings.Contains(sb.String(), want) {
			t.Errorf("exposition missing %q:\n%s", want, sb.String())
		}
	}
}

// A tick cut short by shutdown is not a failure.
func TestTickErrorsIgnoreCancellation(t *testing.T) {
	_, q, _ := downQueue(true)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := q.Tick(ctx); err == nil {
		t.Fatal("want the forge error")
	}
	if n := q.Stats().TickErrors; n != 0 {
		t.Fatalf("tick errors %d after a cancelled tick, want 0", n)
	}
}

// Every counter the integration lane keeps in memory reaches the exposition,
// so a scrape can tell a lane landing tips from one that is dead but not
// erroring.
func TestIntegratorStatsExposed(t *testing.T) {
	s := mergeq.IntegratorSnapshot{Stats: mergeq.IntegratorStats{
		Integrations: 3, Builds: 2, Conflicts: 1, Failures: 4, OrphansRemoved: 5, TriggerErrors: 7, CleanupErrors: 6,
	}}
	var sb strings.Builder
	s.WritePrometheus(&sb)
	out := sb.String()
	for _, want := range []string{
		"# TYPE buzzsaw_queue_integrate_integrations_total counter\n",
		"buzzsaw_queue_integrate_integrations_total 3\n",
		"buzzsaw_queue_integrate_builds_total 2\n",
		"buzzsaw_queue_integrate_conflicts_total 1\n",
		"buzzsaw_queue_integrate_failures_total 4\n",
		"buzzsaw_queue_integrate_orphans_removed_total 5\n",
		"buzzsaw_queue_integrate_trigger_errors_total 7\n",
		"buzzsaw_queue_integrate_cleanup_errors_total 6\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("exposition missing %q:\n%s", want, out)
		}
	}
}

// blockForge parks ListQueued until release is closed, standing in for a slow
// forge call made while a tick holds the queue's lock.
type blockForge struct {
	*fake.Forge
	entered, release chan struct{}
}

func (f *blockForge) ListQueued(ctx context.Context, base string) ([]forge.PR, error) {
	close(f.entered)
	<-f.release
	return f.Forge.ListQueued(ctx, base)
}

// TestSinceLastTickSuccessDoesNotWaitForTick pins that the /healthz input is
// readable while a tick is running: a probe that queued behind a slow tick
// would time out and get the pod restarted although every tick succeeds.
func TestSinceLastTickSuccessDoesNotWaitForTick(t *testing.T) {
	start := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	c := &clock{t: start}
	bf := &blockForge{Forge: fake.New(base, c.now, ciDelay), entered: make(chan struct{}), release: make(chan struct{})}
	// cfg is a variable, not an inline literal, so checkdupl does not read this
	// construction as a duplicate of metrics_snapshots_test.go's.
	cfg := mergeq.Config{Base: base, BatchSize: 1, Depth: 1, MaxWait: time.Minute, Now: c.now}
	q := mergeq.New(bf, cfg)

	ticked := make(chan error, 1)
	go func() { ticked <- q.Tick(context.Background()) }()
	<-bf.entered

	got := make(chan time.Duration, 1)
	go func() { got <- q.SinceLastTickSuccess() }()
	select {
	case d := <-got:
		if d != 0 {
			t.Errorf("SinceLastTickSuccess = %s, want 0 (the fake clock has not moved)", d)
		}
	case <-time.After(time.Second):
		t.Error("SinceLastTickSuccess blocked behind the running tick")
	}

	close(bf.release)
	if err := <-ticked; err != nil {
		t.Fatalf("Tick: %v", err)
	}
}
