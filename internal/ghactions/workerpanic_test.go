package ghactions

import (
	"context"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/ci"
	"github.com/hivecommons/buzzsaw/internal/panics"
	"github.com/hivecommons/buzzsaw/internal/testutil"
)

// panicJobsAPI panics on the jobs fetch of run 1, the way a decoding bug in
// worker code on an externally sourced payload would.
type panicJobsAPI struct {
	fakeAPI
}

func (p *panicJobsAPI) Get(ctx context.Context, path string, v any) error {
	if strings.Contains(path, "/actions/runs/1/jobs") {
		panic("boom")
	}
	return p.fakeAPI.Get(ctx, path, v)
}

// TestListRunsWorkerPanicBecomesError covers the ListRuns worker pool: a
// panic on one per-run goroutine used to kill the whole serve process,
// bypassing every counter and log. It must instead surface as the pool's
// ordinary fetch error, be counted process-wide by the panics package and
// logged at error level; the test completing is the process surviving.
func TestListRunsWorkerPanicBecomesError(t *testing.T) {
	panics.Reset()
	log, restore := testutil.CaptureLog()
	defer restore()
	api := &panicJobsAPI{fakeAPI: fakeAPI{routes: map[string]string{
		"repos/o/r/actions/runs?": `{"workflow_runs":[
		 {"id":1,"name":"tests","conclusion":"success","head_sha":"a","pull_requests":[{"number":7,"base":{"ref":"main"}}]},
		 {"id":2,"name":"tests","conclusion":"success","head_sha":"b","pull_requests":[{"number":8,"base":{"ref":"main"}}]}]}`,
		"repos/o/r/actions/runs/2/jobs": `{"jobs":[]}`,
	}}}
	_, err := New("o/r", api, nil).ListRuns(context.Background(), ci.Query{})
	if err == nil || !strings.Contains(err.Error(), "worker panicked (jobs for run 1)") {
		t.Fatalf("want the worker panic as the pool error, got %v", err)
	}
	if panics.Recovered() != 1 {
		t.Fatalf("panics.Recovered() = %d, want 1", panics.Recovered())
	}
	if !strings.Contains(log.String(), `level=ERROR msg="worker panicked" site="jobs for run 1"`) {
		t.Errorf("log missing the worker panic line:\n%s", log.String())
	}
}

// TestPendingRunsWorkerPanicBecomesError covers the PendingRuns worker pool
// the same way: the panic surfaces as the pool's error and is counted,
// instead of killing the process.
func TestPendingRunsWorkerPanicBecomesError(t *testing.T) {
	panics.Reset()
	log, restore := testutil.CaptureLog()
	defer restore()
	api := &panicJobsAPI{fakeAPI: fakeAPI{routes: map[string]string{
		"repos/o/r/actions/runs?status=queued":      `{"total_count":2,"workflow_runs":[{"id":1,"created_at":"2026-12-17T12:00:00Z"},{"id":2,"created_at":"2026-12-17T12:01:00Z"}]}`,
		"repos/o/r/actions/runs?status=in_progress": `{"total_count":0,"workflow_runs":[]}`,
		"repos/o/r/actions/runs/2/jobs":             `{"jobs":[]}`,
	}}}
	_, _, err := New("o/r", api, nil).PendingRuns(context.Background(), 10)
	if err == nil || !strings.Contains(err.Error(), "worker panicked (jobs for pending run 1)") {
		t.Fatalf("want the worker panic as the pool error, got %v", err)
	}
	if panics.Recovered() != 1 {
		t.Fatalf("panics.Recovered() = %d, want 1", panics.Recovered())
	}
	if !strings.Contains(log.String(), `level=ERROR msg="worker panicked" site="jobs for pending run 1"`) {
		t.Errorf("log missing the worker panic line:\n%s", log.String())
	}
}
