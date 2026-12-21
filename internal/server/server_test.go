package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/app"
	"github.com/hivecommons/buzzsaw/internal/diagnose"
	"github.com/hivecommons/buzzsaw/internal/loop"
	"github.com/hivecommons/buzzsaw/internal/measure"
	"github.com/hivecommons/buzzsaw/internal/panel"
	"github.com/hivecommons/buzzsaw/internal/testutil"
	"github.com/hivecommons/buzzsaw/internal/unstick"
)

func fakeBackend(t *testing.T) Backend {
	fx := testutil.Fixture()
	return Backend{
		Measure: func(ctx context.Context, s app.Source) (measure.Report, error) {
			rep, err := measure.Compute(ctx, fx.Runs, fx)
			rep.Repo = s.Repo
			return rep, err
		},
		Diagnose: func(ctx context.Context, s app.Source, o diagnose.Options) (diagnose.Diagnosis, error) {
			rep, _ := measure.Compute(ctx, fx.Runs, fx)
			rep.Repo, rep.Backend = s.Repo, "fake"
			o.MinSamples = 2
			return diagnose.Diagnose(ctx, fx, fx.Runs, rep, o)
		},
		Panel: func(ctx context.Context, s app.Source, o diagnose.Options) (panel.Panel, error) {
			rep, _ := measure.Compute(ctx, fx.Runs, fx)
			rep.Repo = s.Repo
			rep.Since, rep.Until = testutil.Epoch, testutil.Epoch.Add(2*time.Hour)
			o.MinSamples = 2
			d, err := diagnose.Diagnose(ctx, fx, fx.Runs, rep, o)
			return panel.Build(rep, d, nil), err
		},
	}
}

func TestEndpoints(t *testing.T) {
	h := New(fakeBackend(t))
	tests := []struct {
		name, url string
		code      int
		check     func(t *testing.T, body []byte)
	}{
		{"measure ok", "/v1/measure?repo=acme/widgets", 200, func(t *testing.T, b []byte) {
			var r measure.Report
			if err := json.Unmarshal(b, &r); err != nil || r.Heads != 5 || r.Repo != "acme/widgets" {
				t.Errorf("%v %+v", err, r)
			}
		}},
		{"measure needs repo", "/v1/measure", 400, nil},
		{"measure bad max_pages", "/v1/measure?repo=a/b&max_pages=x", 400, nil},
		{"measure max_pages at cap", "/v1/measure?repo=acme/widgets&max_pages=100", 200, nil},
		{"measure max_pages over cap", "/v1/measure?repo=a/b&max_pages=101", 400, nil},
		{"diagnose max_pages over cap", "/v1/diagnose?repo=a/b&max_pages=1000000", 400, nil},
		{"panel max_pages over cap", "/v1/panel?repo=a/b&max_pages=101", 400, nil},
		{"diagnose ok", "/v1/diagnose?repo=acme/widgets", 200, func(t *testing.T, b []byte) {
			var d diagnose.Diagnosis
			if err := json.Unmarshal(b, &d); err != nil || len(d.Recommendations) == 0 {
				t.Errorf("%v %+v", err, d)
			}
		}},
		{"diagnose issues", "/v1/diagnose?repo=acme/widgets&format=issues", 200, func(t *testing.T, b []byte) {
			if !strings.Contains(string(b), "buzzsaw:id=bz-") {
				t.Errorf("no marker in %s", b)
			}
		}},
		{"panel ok", "/v1/panel?repo=acme/widgets", 200, func(t *testing.T, b []byte) {
			var p panel.Panel
			if err := json.Unmarshal(b, &p); err != nil || p.Repo != "acme/widgets" || p.Pace.PeakPerHr != 86 || len(p.Recommendations) == 0 {
				t.Errorf("%v %+v", err, p)
			}
		}},
		{"panel needs repo", "/v1/panel", 400, nil},
		{"panel bad min_samples", "/v1/panel?repo=a/b&min_samples=x", 400, nil},
		{"diagnose bad format", "/v1/diagnose?repo=a/b&format=xml", 400, nil},
		{"size default", "/v1/size", 200, func(t *testing.T, b []byte) {
			var m map[string]any
			json.Unmarshal(b, &m)
			if m["tier"] != "250k" || m["merge_queue"] != "batched" {
				t.Errorf("%v", m)
			}
		}},
		{"size 1m with override", "/v1/size?merges_per_year=1000000&batch=8", 200, func(t *testing.T, b []byte) {
			var m struct {
				Tier   string
				Params struct {
					Batch float64 `json:"batch_size"`
				}
			}
			json.Unmarshal(b, &m)
			if m.Tier != "1m" || m.Params.Batch != 8 {
				t.Errorf("%+v", m)
			}
		}},
		{"size invalid", "/v1/size?batch=0", 400, nil},
		{"size bad number", "/v1/size?batch=abc", 400, nil},
		{"health", "/healthz", 200, nil},
		{"ready without panel cache", "/readyz", 200, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.url, nil))
			if rec.Code != tc.code {
				t.Fatalf("code %d want %d: %s", rec.Code, tc.code, rec.Body)
			}
			if tc.check != nil {
				tc.check(t, rec.Body.Bytes())
			}
		})
	}
}

func TestRepoEndpointsRejectInvalidRepo(t *testing.T) {
	// A zero-value backend makes any accidental dispatch fail the test.
	h := New(Backend{})
	tests := []struct {
		name string
		repo string
	}{
		{"missing", ""},
		{"missing owner", "/widgets"},
		{"missing name", "acme/"},
		{"extra segment", "acme/widgets/archive"},
		{"punctuation", "acme/widgets:preview"},
		{"double dot", "acme/widgets..preview"},
		{"single dot", "acme/."},
	}
	for _, endpoint := range []string{"/v1/measure", "/v1/diagnose", "/v1/panel", "/v1/unstick"} {
		for _, tc := range tests {
			t.Run(endpoint+"/"+tc.name, func(t *testing.T) {
				target := endpoint + "?repo=" + url.QueryEscape(tc.repo)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
				if rec.Code != http.StatusBadRequest {
					t.Fatalf("code %d want %d: %s", rec.Code, http.StatusBadRequest, rec.Body)
				}
			})
		}
	}
}

func TestPostNotAllowed(t *testing.T) {
	rec := httptest.NewRecorder()
	New(fakeBackend(t)).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/size", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("code %d", rec.Code)
	}
}

// TestOpenAPIGolden keeps docs/openapi.json in sync with the generated spec.
func TestOpenAPIGolden(t *testing.T) {
	spec, err := Spec()
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(spec, &doc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(spec), "#/$defs") {
		t.Error("unrewritten $defs ref")
	}
	schemas := doc["components"].(map[string]any)["schemas"].(map[string]any)
	for _, k := range []string{"Recommendation", "metric", "saving", "Diagnosis", "MeasureReport", "SizeResult", "Panel"} {
		if _, ok := schemas[k]; !ok {
			t.Errorf("missing schema %s", k)
		}
	}
	for _, m := range regexp.MustCompile(`#/components/schemas/([A-Za-z]+)`).FindAllStringSubmatch(string(spec), -1) {
		if _, ok := schemas[m[1]]; !ok {
			t.Errorf("unresolved schema reference %s", m[1])
		}
	}
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.WriteFile("../../docs/openapi.json", spec, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("../../docs/openapi.json")
	if err != nil || string(want) != string(spec) {
		t.Fatalf("docs/openapi.json is stale; run UPDATE_GOLDEN=1 go test ./internal/server (err=%v)", err)
	}
}

func TestUnstickEndpointCachesAndValidates(t *testing.T) {
	var calls int
	b := Backend{Unstick: func(_ context.Context, q UnstickQuery) (unstick.Report, error) {
		calls++
		return unstick.Report{SchemaVersion: unstick.SchemaVersion, Repo: q.Repo, Profile: q.Profile}, nil
	}}
	srv := httptest.NewServer(New(b))
	defer srv.Close()
	for i := 0; i < 2; i++ {
		resp, err := http.Get(srv.URL + "/v1/unstick?repo=o/r&profile=hive")
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("status %v err %v", resp.StatusCode, err)
		}
		resp.Body.Close()
	}
	if calls != 1 {
		t.Errorf("backend called %d times, want 1 (cached)", calls)
	}
	wantBadRequests(t, srv.URL, "/v1/unstick")
}

func TestLoopEndpoint(t *testing.T) {
	var calls int
	b := Backend{Loop: func(_ context.Context, q UnstickQuery) (loop.Report, error) {
		calls++
		return loop.Report{SchemaVersion: loop.SchemaVersion, Repo: q.Repo, Mode: unstick.ModeDryRun,
			Summary: loop.Summary{ToQueue: 2, ToUnstick: 1}}, nil
	}}
	srv := httptest.NewServer(New(b))
	defer srv.Close()
	for i := 0; i < 2; i++ {
		resp, err := http.Get(srv.URL + "/v1/loop?repo=o/r&profile=hive")
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("status %v err %v", resp.StatusCode, err)
		}
		var rep loop.Report
		if err := json.NewDecoder(resp.Body).Decode(&rep); err != nil || rep.Mode != unstick.ModeDryRun || rep.Summary.ToQueue != 2 {
			t.Fatalf("%v %+v", err, rep)
		}
		resp.Body.Close()
	}
	if calls != 1 {
		t.Errorf("backend called %d times, want 1 (cached)", calls)
	}
	wantBadRequests(t, srv.URL, "/v1/loop")
	rec := httptest.NewRecorder()
	New(Backend{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/loop?repo=o/r", nil))
	if rec.Code != http.StatusNotImplemented {
		t.Errorf("no backend: status %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	New(b).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/loop?repo=o/r", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: status %d", rec.Code)
	}
}

// wantBadRequests checks that path rejects a missing repo and a path-traversal profile.
func wantBadRequests(t *testing.T, base, path string) {
	t.Helper()
	for _, u := range []string{path, path + "?repo=o/r&profile=../x"} {
		resp, _ := http.Get(base + u)
		if resp.StatusCode != 400 {
			t.Errorf("%s: status %d, want 400", u, resp.StatusCode)
		}
		resp.Body.Close()
	}
}

func TestParseRepos(t *testing.T) {
	tests := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{"", nil, false},
		{"o/r", []string{"o/r"}, false},
		{" o/r , a/b,", []string{"o/r", "a/b"}, false},
		{"o/r,nope", nil, true},
		{"../x", nil, true},
	}
	for _, tt := range tests {
		got, err := ParseRepos(tt.in)
		if (err != nil) != tt.wantErr || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("ParseRepos(%q) = %v, %v; want %v, err %v", tt.in, got, err, tt.want, tt.wantErr)
		}
	}
}

// TestConfiguredKeyMatchesPlainRequest keeps the pinned entry's key equal to
// the key a plain /v1/panel?repo=REPO request computes, so such a request
// shares the pinned entry instead of adding a second one.
func TestConfiguredKeyMatchesPlainRequest(t *testing.T) {
	src, err := sourceFrom(url.Values{"repo": {"o/r"}})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := configuredKey("o/r"), panelKey(src, diagnose.Options{}); got != want {
		t.Fatalf("configuredKey = %q; want %q", got, want)
	}
}
