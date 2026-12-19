package ghactions

import (
	"context"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ci"
)

func TestListArtifactsWindowAndWorkflowNames(t *testing.T) {
	api := &fakeAPI{routes: map[string]string{
		"repos/o/r/actions/artifacts?": `{"total_count":3,"artifacts":[
		 {"id":1,"name":"dist-linux","size_in_bytes":2000000000,"expired":false,"created_at":"2026-12-03T00:00:00Z","expires_at":"2027-02-01T00:00:00Z","workflow_run":{"id":9}},
		 {"id":2,"name":"coverage","size_in_bytes":1000,"expired":true,"created_at":"2026-12-02T00:00:00Z","expires_at":"2026-12-09T00:00:00Z","workflow_run":{"id":5}},
		 {"id":3,"name":"old","size_in_bytes":5,"expired":true,"created_at":"2026-11-01T00:00:00Z","expires_at":"2026-11-08T00:00:00Z","workflow_run":{"id":1}}]}`,
		"repos/o/r/actions/runs/9": `{"id":9,"name":"release"}`,
	}}
	ad := New("o/r", api, NopCache{})
	ad.runNames.Store(int64(5), "tests")
	q := ci.Query{Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
	arts, err := ad.ListArtifacts(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) != 2 {
		t.Fatalf("got %d artifacts, want 2 (the November one is outside the window): %+v", len(arts), arts)
	}
	tests := []struct {
		name, workflow string
		days           float64
	}{{"dist-linux", "release", 60}, {"coverage", "tests", 7}}
	for i, want := range tests {
		got := arts[i]
		if got.Name != want.name || got.Workflow != want.workflow || got.RetentionDays() != want.days {
			t.Errorf("artifact %d = %+v (retention %.0f d), want %+v", i, got, got.RetentionDays(), want)
		}
	}
	if got := api.calls.Load(); got != 2 { // one list page, one run lookup; run 5 came from ListRuns memory
		t.Fatalf("made %d API calls, want 2", got)
	}
}

func TestListArtifactsRunLookupBudget(t *testing.T) {
	t.Setenv(ArtifactRunLookupsEnv, "0")
	api := &fakeAPI{routes: map[string]string{
		"repos/o/r/actions/artifacts?": `{"artifacts":[{"id":1,"name":"a","size_in_bytes":1,"created_at":"2026-12-03T00:00:00Z","expires_at":"2026-12-10T00:00:00Z","workflow_run":{"id":9}}]}`,
	}}
	arts, err := New("o/r", api, NopCache{}).ListArtifacts(context.Background(), ci.Query{})
	if err != nil {
		t.Fatal(err)
	}
	if len(arts) != 1 || arts[0].Workflow != "" || api.calls.Load() != 1 {
		t.Fatalf("budget 0 must leave the workflow unnamed without a lookup: %+v, calls %d", arts, api.calls.Load())
	}
}
