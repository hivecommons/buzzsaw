package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/app"
	"github.com/hivecommons/buzzsaw/internal/diagnose"
	"github.com/hivecommons/buzzsaw/internal/panel"
	"github.com/hivecommons/buzzsaw/internal/reviewtime"
)

func TestMetricsExpositionValidAcrossPanels(t *testing.T) {
	const earlyWindow, laterWindow = "2026-01-01", "2026-02-01"
	share := 0.1
	rt := reviewtime.Summary{Label: reviewtime.LabelMeasured,
		WaitMinutes:      reviewtime.Dist{P50: 5, P90: 10, N: 10},
		ThrottledMinutes: reviewtime.Dist{P50: 1, N: 10},
		InReviewMinutes:  reviewtime.Dist{P50: 8, P90: 16, N: 10},
		ThrottledShare:   &share}
	var calls atomic.Int32
	b := Backend{Panel: func(_ context.Context, s app.Source, _ diagnose.Options) (panel.Panel, error) {
		calls.Add(1)
		p := panel.Panel{Repo: s.Repo, MergesPerHr: 3, ReviewTime: &rt}
		if s.Since == laterWindow {
			p.MergesPerHr = 7
		}
		return p, nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := New(b, WithPanelCache(ctx, time.Hour))
	get := func(u string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, u, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: code %d: %s", u, rec.Code, rec.Body)
		}
	}
	metrics := func() string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
		return rec.Body.String()
	}
	waitCalls := func(want int32) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for calls.Load() < want && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := calls.Load(); got != want {
			t.Fatalf("backend called %d times, want %d", got, want)
		}
	}
	get("/v1/panel?repo=acme/widgets&since=" + earlyWindow)
	get("/v1/panel?repo=acme/gadgets")
	waitCalls(4) // quick plus full pass per entry
	// A stray parameter names the same panel and must reuse the entry.
	get("/v1/panel?repo=acme/widgets&since=" + earlyWindow + "&stray=1")
	time.Sleep(100 * time.Millisecond)
	if got := calls.Load(); got != 4 {
		t.Fatalf("stray parameter started a second refresh of the same panel: %d calls", got)
	}
	// A second window for the same repo is a distinct cached panel.
	get("/v1/panel?repo=acme/widgets&since=" + laterWindow)
	waitCalls(6)
	deadline := time.Now().Add(5 * time.Second)
	body := metrics()
	for (!strings.Contains(body, `buzzsaw_panel_merges_per_hr{repo="acme/gadgets"}`) ||
		!strings.Contains(body, `buzzsaw_panel_merges_per_hr{repo="acme/widgets"}`)) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		body = metrics()
	}
	if !strings.Contains(body, `buzzsaw_panel_merges_per_hr{repo="acme/gadgets"}`) ||
		!strings.Contains(body, `buzzsaw_panel_merges_per_hr{repo="acme/widgets"}`) {
		t.Fatalf("panels missing from /metrics:\n%s", body)
	}
	assertValidExposition(t, body)
	if n := strings.Count(body, `buzzsaw_panel_merges_per_hr{repo="acme/widgets"}`); n != 1 {
		t.Errorf("acme/widgets merges series appears %d times, want 1:\n%s", n, body)
	}
	if !strings.Contains(body, `buzzsaw_panel_merges_per_hr{repo="acme/widgets"} 7`) {
		t.Errorf("most recently requested window not served:\n%s", body)
	}
}

// assertValidExposition checks the two rules the Prometheus text format
// enforces and /metrics must keep: exactly one HELP and one TYPE line per
// metric family, and exactly one sample per metric and label set.
func assertValidExposition(t *testing.T, body string) {
	t.Helper()
	families := map[string]int{}
	series := map[string]int{}
	for _, line := range strings.Split(body, "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			f := strings.Fields(line)
			if len(f) >= 3 && (f[1] == "HELP" || f[1] == "TYPE") {
				families[f[1]+" "+f[2]]++
			}
			continue
		}
		if i := strings.LastIndex(line, " "); i > 0 {
			series[line[:i]]++
		}
	}
	for k, n := range families {
		if n != 1 {
			t.Errorf("family header %q appears %d times, want 1", k, n)
		}
	}
	for k, n := range series {
		if n != 1 {
			t.Errorf("series %q appears %d times, want 1", k, n)
		}
	}
}

func TestFailedRefreshIsLoggedAndExposedInMetrics(t *testing.T) {
	var buf strings.Builder
	var mu sync.Mutex
	logger.SetOutput(writerFunc(func(p []byte) (int, error) { mu.Lock(); defer mu.Unlock(); return buf.Write(p) }))
	defer logger.SetOutput(os.Stderr)
	// The quick pass succeeds so the repo computes once and is exposed; the
	// full pass then fails, which records exactly one refresh error and marks
	// the panel stale. A repo that never computed emits no series.
	b := Backend{Panel: func(_ context.Context, s app.Source, _ diagnose.Options) (panel.Panel, error) {
		if s.JobBudget != nil && *s.JobBudget == 0 {
			return panel.Panel{Repo: s.Repo}, nil
		}
		return panel.Panel{}, os.ErrDeadlineExceeded
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := New(b, WithPanelCache(ctx, time.Hour))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/panel?repo=o/r", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/measure", nil))
	body := waitForMetrics(h, `buzzsaw_panel_refresh_errors_total{repo="o/r"} 1`)
	for _, want := range []string{
		`buzzsaw_panel_refresh_errors_total{repo="o/r"} 1`,
		`buzzsaw_panel_state{repo="o/r"} 2`,
		`buzzsaw_http_requests_total{code="400"} 1`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q:\n%s", want, body)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, want := range []string{"panel refresh failed repo=o/r", `GET "/v1/measure" status=400`} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("log missing %q:\n%s", want, buf.String())
		}
	}
}

// TestPanelCacheCapsEntriesAndJunkReposAddNoSeries covers the /metrics
// cardinality bound. /v1/panel is unauthenticated and accepts unlimited
// distinct repo strings, so a caller can request junk repos that never
// resolve: the cache must cap its entry count (evicting the least recently
// requested, so the burst cannot keep entries alive past the idle TTL) and
// the health series must cover only repos that computed at least once, the
// same guard the business series use.
func TestPanelCacheCapsEntriesAndJunkReposAddNoSeries(t *testing.T) {
	t.Setenv(PanelCacheMaxEnv, "4")
	b := Backend{Panel: func(_ context.Context, s app.Source, _ diagnose.Options) (panel.Panel, error) {
		if s.Repo == "o/real" {
			return panel.Panel{Repo: s.Repo}, nil
		}
		return panel.Panel{}, os.ErrNotExist
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := New(b, WithPanelCache(ctx, time.Hour))
	get := func(u string) {
		t.Helper()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", u, nil))
		if rec.Code != 200 {
			t.Fatalf("%s: code %d: %s", u, rec.Code, rec.Body)
		}
	}
	// A burst of junk repos well past the cap, then the real repo, so it is
	// the most recently requested entry and survives eviction.
	for i := 0; i < 20; i++ {
		get(fmt.Sprintf("/v1/panel?repo=j/r%d", i))
	}
	get("/v1/panel?repo=o/real")
	body := waitForMetrics(h, `buzzsaw_panel_last_success_seconds{repo="o/real"}`)
	if !strings.Contains(body, `buzzsaw_panel_last_success_seconds{repo="o/real"}`) {
		t.Fatalf("real repo never computed:\n%s", body)
	}
	// The junk repos never computed, so they add no series to any family.
	requireOneSeriesEach(t, body, `{repo=`)
	// The cache stays at the cap, visible in the entry-count gauge.
	if !strings.Contains(body, "buzzsaw_panel_cache_entries 4\n") {
		t.Errorf("metrics missing capped entry count:\n%s", body)
	}
	assertValidExposition(t, body)
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

func getFrom(h http.Handler, path string) string {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec.Body.String()
}

func TestMetricsAggregatesEntriesPerRepoAndReadyzTracksStaleness(t *testing.T) {
	var fail atomic.Bool
	b := Backend{Panel: func(_ context.Context, s app.Source, _ diagnose.Options) (panel.Panel, error) {
		if fail.Load() {
			return panel.Panel{}, os.ErrDeadlineExceeded
		}
		return panel.Panel{Repo: s.Repo}, nil
	}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := New(b, WithPanelCache(ctx, time.Hour))
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	if rec := get("/readyz"); rec.Code != 200 {
		t.Fatalf("readyz with no panels = %d, want 200", rec.Code)
	}
	// Two cache entries (different queries) for the same repo.
	get("/v1/panel?repo=o/r")
	get("/v1/panel?repo=o/r&branch=x")
	var body string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		body = get("/metrics").Body.String()
		if strings.Count(body, `buzzsaw_panel_state{repo="o/r"} 1`) == 1 && strings.Contains(body, "buzzsaw_panel_last_success_seconds{repo=\"o/r\"}") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	requireOneSeriesEach(t, body, `{repo="o/r"}`)
	if rec := get("/readyz"); rec.Code != 200 {
		t.Fatalf("readyz with fresh panels = %d, want 200", rec.Code)
	}

	// A failing refresh on every entry makes the server unready.
	// Only an entry that computed once and then fails flips readiness, so
	// let a panel succeed before the backend starts failing.
	fail.Store(false)
	h2 := New(b, WithPanelCache(ctx, 20*time.Millisecond))
	h2.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/panel?repo=a/b", nil))
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(getFrom(h2, "/metrics"), `buzzsaw_panel_last_success_seconds{repo="a/b"}`) {
		time.Sleep(10 * time.Millisecond)
	}
	fail.Store(true)
	deadline = time.Now().Add(5 * time.Second)
	code := 200
	for time.Now().Before(deadline) && code == 200 {
		rec := httptest.NewRecorder()
		h2.ServeHTTP(rec, httptest.NewRequest("GET", "/readyz", nil))
		code = rec.Code
		time.Sleep(10 * time.Millisecond)
	}
	if code != http.StatusServiceUnavailable {
		t.Fatalf("readyz with all panels failing = %d, want 503", code)
	}
	rec := httptest.NewRecorder()
	h2.ServeHTTP(rec, httptest.NewRequest("GET", "/healthz", nil))
	if rec.Code != 200 {
		t.Fatalf("healthz must stay 200 (liveness), got %d", rec.Code)
	}
}

// TestMetricsExportsMemoEntryCounts covers the /metrics wiring: both memos
// report their held entry count, so growth and the cap are visible per
// endpoint.
func TestMetricsExportsMemoEntryCounts(t *testing.T) {
	body := getFrom(New(fakeBackend(t)), "/metrics")
	for _, want := range []string{"buzzsaw_unstick_cache_entries 0\n", "buzzsaw_loop_cache_entries 0\n"} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q:\n%s", want, body)
		}
	}
	assertValidExposition(t, body)
}

// waitForMetrics polls /metrics until it contains want or five seconds pass,
// and returns the last body read.
func waitForMetrics(h http.Handler, want string) string {
	var body string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
		body = rec.Body.String()
		if strings.Contains(body, want) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return body
}

// requireOneSeriesEach fails unless each panel-health family carries exactly
// one series whose text begins with the family name followed by selector.
func requireOneSeriesEach(t *testing.T, body, selector string) {
	t.Helper()
	for _, series := range []string{"buzzsaw_panel_state", "buzzsaw_panel_refresh_errors_total", "buzzsaw_panel_last_success_seconds"} {
		if n := strings.Count(body, series+selector); n != 1 {
			t.Errorf("%s matches %q %d times, want 1:\n%s", series, selector, n, body)
		}
	}
}
