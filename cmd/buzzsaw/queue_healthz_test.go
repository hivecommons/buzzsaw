package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq"
	"github.com/hivecommons/buzzsaw/internal/mergeq/fake"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
)

// freeAddr returns a released localhost address, so a test can bind it
// through the code under test.
func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot listen: %v", err)
	}
	addr := l.Addr().String()
	l.Close()
	return addr
}

// awaitGet polls path on addr until it answers or the deadline passes; the
// metrics listener binds on a background goroutine and may retry the bind.
func awaitGet(t *testing.T, addr, path string, deadline time.Duration) (*http.Response, string) {
	t.Helper()
	end := time.Now().Add(deadline)
	for {
		resp, err := http.Get("http://" + addr + path)
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return resp, string(body)
		}
		if time.Now().After(end) {
			t.Fatalf("%s never answered: %v", path, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// tickHealthProbe holds while the last successful tick is recent, fails once
// none has succeeded for a small multiple of the poll interval, and scales
// that bound with the poll so a healthy idle queue never trips it.
func TestTickHealthProbe(t *testing.T) {
	cases := []struct {
		name    string
		sinceOK time.Duration
		poll    time.Duration
		wantOK  bool
	}{
		{name: "healthy, last tick one poll ago", sinceOK: 30 * time.Second, poll: 30 * time.Second, wantOK: true},
		{name: "healthy, one failed tick before the probe", sinceOK: 60 * time.Second, poll: 30 * time.Second, wantOK: true},
		{name: "failing every tick", sinceOK: 95 * time.Second, poll: 30 * time.Second, wantOK: false},
		{name: "never succeeded", sinceOK: 2 * time.Minute, poll: 30 * time.Second, wantOK: false},
		{name: "short poll lowers the bound", sinceOK: 2 * time.Second, poll: 500 * time.Millisecond, wantOK: false},
		{name: "long poll raises the bound", sinceOK: 2 * time.Second, poll: time.Hour, wantOK: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, detail := tickHealthProbe(func() time.Duration { return tc.sinceOK }, tc.poll)()
			if ok != tc.wantOK {
				t.Fatalf("probe ok = %v, want %v (detail %q)", ok, tc.wantOK, detail)
			}
			want := "no successful tick for " + tc.sinceOK.String() + " (bound " + (tc.poll * healthSinceOKPolls).String()
			if !strings.Contains(detail, want) {
				t.Errorf("detail %q does not state %q", detail, want)
			}
		})
	}
}

// TestServeMetricsHealthzFromTickProbe: serveMetrics answers /healthz from the probe it is given: 200 with
// "ok" while the queue is reconciling, 503 with the detail once it is stuck.
func TestServeMetricsHealthzFromTickProbe(t *testing.T) {
	cases := []struct {
		name     string
		sinceOK  time.Duration
		poll     time.Duration
		wantCode int
		wantBody string
	}{
		{name: "healthy", sinceOK: 4 * time.Second, poll: 30 * time.Second,
			wantCode: http.StatusOK, wantBody: "ok\n"},
		{name: "stuck", sinceOK: 5 * time.Minute, poll: 30 * time.Second,
			wantCode: http.StatusServiceUnavailable, wantBody: "no successful tick for 5m0s (bound 1m30s, 3 polls)\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			addr := freeAddr(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			probe := tickHealthProbe(func() time.Duration { return tc.sinceOK }, tc.poll)
			serveMetrics(ctx, addr, func(io.Writer) {}, probe, io.Discard)
			resp, body := awaitGet(t, addr, "/healthz", 2*time.Second)
			if resp.StatusCode != tc.wantCode {
				t.Fatalf("/healthz = %d, want %d (body %q)", resp.StatusCode, tc.wantCode, body)
			}
			if !strings.Contains(body, tc.wantBody) {
				t.Errorf("body %q does not contain %q", body, tc.wantBody)
			}
		})
	}
}

// A caller with no tick health to expose (the watch loops) gets no /healthz
// handler, so a probe cannot mistake a metrics-only endpoint for one.
func TestServeMetricsWithoutHealthHasNoHealthz(t *testing.T) {
	addr := freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveMetrics(ctx, addr, func(io.Writer) {}, nil, io.Discard)
	resp, _ := awaitGet(t, addr, "/healthz", 2*time.Second)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("/healthz = %d, want 404", resp.StatusCode)
	}
}

// queuesSinceOK reports the stuck queue, not the healthy one, so one wedged
// queue fails the probe for the whole run.
func TestQueuesSinceOKReportsTheStuckQueue(t *testing.T) {
	start := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	queue := func(fail bool) (*mergeq.Queue, *time.Duration) {
		var offset time.Duration
		now := func() time.Time { return start.Add(offset) }
		var f forge.Forge = fake.New("main", now, 0)
		if fail {
			f = failingForge{f.(*fake.Forge)}
		}
		return mergeq.New(f, mergeq.Config{Base: "main", BatchSize: 1, Depth: 1, MaxWait: time.Minute, Now: now}), &offset
	}
	healthy, healthyAge := queue(false)
	if err := healthy.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	*healthyAge = 2 * time.Second
	stuck, stuckAge := queue(true)
	*stuckAge = 5 * time.Minute

	if d := queuesSinceOK([]*mergeq.Queue{healthy, stuck})(); d != 5*time.Minute {
		t.Fatalf("sinceOK across queues = %v, want the stuck queue's 5m", d)
	}
	if d := queuesSinceOK([]*mergeq.Queue{healthy})(); d != 2*time.Second {
		t.Fatalf("sinceOK of the healthy queue = %v, want 2s", d)
	}
}

// lanesSinceOK spans every lane and the integration lane: a partitioned run
// whose lanes are healthy but whose integration lane never reconciled still
// fails the probe.
func TestLanesSinceOKCountsTheIntegrationLane(t *testing.T) {
	start := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	var offset time.Duration
	now := func() time.Time { return start.Add(offset) }
	f := fake.New("main", now, 0)
	root, err := f.BaseTip(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	defs := make([]mergeq.Lane, 2)
	for i := range defs {
		defs[i] = mergeq.Lane{Name: mergeq.LaneName(i), Base: mergeq.LaneName(i)}
		f.CreateRef(defs[i].Base, root)
	}
	p, err := mergeq.NewPartitionedFunc(func(mergeq.Lane) forge.Forge { return f }, mergeq.ByNumber(2), defs,
		mergeq.Config{Base: "main", BatchSize: 1, Depth: 1, MaxWait: time.Minute, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	g, err := mergeq.NewIntegrator(f, defs, mergeq.IntegratorConfig{Trunk: "main", Now: now})
	if err != nil {
		t.Fatal(err)
	}
	for i := range defs { // both lanes reconcile successfully...
		if err := p.Queue(i).Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	offset = 5 * time.Minute
	for i := range defs { // ...again, so their last success is now
		if err := p.Queue(i).Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	// ...while the integration lane, never ticked, ages from start.
	if d := lanesSinceOK(p, nil)(); d != 0 {
		t.Fatalf("sinceOK across healthy lanes = %v, want 0", d)
	}
	if d := lanesSinceOK(p, g)(); d != 5*time.Minute {
		t.Fatalf("sinceOK with the integration lane = %v, want its 5m", d)
	}
}

// runQueueShadow serves a /healthz that flips to 503 once every tick has been
// failing longer than the poll-scaled bound, the shape of a run whose token
// was revoked: the process stays alive because the loop retries, so the probe
// is the only signal an orchestrator can act on. The metrics endpoint keeps
// answering while the probe fails, because that is where the diagnosis lives.
func TestRunQueueShadowHealthzFailsWhenEveryTickFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(failingAPI))
	defer srv.Close()
	addr := freeAddr(t)
	events := filepath.Join(t.TempDir(), "events.jsonl")
	done := make(chan int, 1)
	go func() {
		done <- runQueueShadow([]string{"-repo", "org/example", "-api-url", srv.URL,
			"-variants", "1:1:0", "-metrics-addr", addr, "-events", events,
			"-poll", "50ms", "-duration", "5s"}, io.Discard, newSyncBuffer())
	}()

	end := time.Now().Add(4 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/healthz")
		if err == nil {
			body, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			if resp.StatusCode == http.StatusServiceUnavailable {
				if !strings.Contains(string(body), "no successful tick for") ||
					!strings.Contains(string(body), "bound 150ms") {
					t.Fatalf("503 body %q does not name the stuck tick and the bound", body)
				}
				mresp, mbody := awaitGet(t, addr, "/metrics", 2*time.Second)
				if mresp.StatusCode != http.StatusOK {
					t.Fatalf("/metrics = %d while /healthz fails, want 200 (body %q)", mresp.StatusCode, mbody)
				}
				break
			}
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("/healthz = %d, want 200 or 503 (body %q)", resp.StatusCode, body)
			}
		}
		if time.Now().After(end) {
			t.Fatal("/healthz never answered 503 for a run failing every tick")
		}
		time.Sleep(20 * time.Millisecond)
	}
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("shadow run did not stop after -duration")
	}
}
