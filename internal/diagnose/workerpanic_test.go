package diagnose

import (
	"context"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/panics"
	"github.com/hivecommons/buzzsaw/internal/testutil"
)

// TestDocOnlyHeadsWorkerPanicBecomesError covers the docOnlyHeads worker
// pool: a panic on one per-PR goroutine used to kill the whole serve
// process, bypassing every counter and log. It must instead surface as the
// pool's first error, be counted process-wide by the panics package and
// logged at error level; the test completing is the process surviving.
func TestDocOnlyHeadsWorkerPanicBecomesError(t *testing.T) {
	panics.Reset()
	log, restore := testutil.CaptureLog()
	defer restore()
	fx := testutil.Fixture()
	fx.PanicFiles = map[int]bool{1: true}
	opts := Options{ReplayPRs: 3}
	opts.IsDocPath = IsDocPath // docOnlyHeads expects Diagnose's defaults
	_, err := docOnlyHeads(context.Background(), fx, fx.Runs, opts)
	if err == nil || !strings.Contains(err.Error(), "worker panicked (files for PR 1)") {
		t.Fatalf("want the worker panic as the pool error, got %v", err)
	}
	if panics.Recovered() != 1 {
		t.Fatalf("panics.Recovered() = %d, want 1", panics.Recovered())
	}
	if !strings.Contains(log.String(), `level=ERROR msg="worker panicked" site="files for PR 1"`) {
		t.Errorf("log missing the worker panic line:\n%s", log.String())
	}
}
