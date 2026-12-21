package measure

import (
	"context"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/ci"
	"github.com/hivecommons/buzzsaw/internal/panics"
	"github.com/hivecommons/buzzsaw/internal/testutil"
)

// panicPRSource panics resolving one PR, the way a decoding bug in worker
// code on an externally sourced payload would.
type panicPRSource struct {
	bad int
}

func (p panicPRSource) PullRequest(_ context.Context, n int) (ci.PullRequest, error) {
	if n == p.bad {
		panic("boom")
	}
	return ci.PullRequest{Number: n, Merged: true}, nil
}

// TestMergedSetWorkerPanicBecomesError covers the MergedSet worker pool: a
// panic on one per-PR goroutine used to kill the whole serve process,
// bypassing every counter and log. It must instead surface as the pool's
// first error, be counted process-wide by the panics package, logged at
// error level, and leave the other PRs resolved; the test completing is the
// process surviving.
func TestMergedSetWorkerPanicBecomesError(t *testing.T) {
	panics.Reset()
	log, restore := testutil.CaptureLog()
	defer restore()
	merged, err := MergedSet(context.Background(), []int{1, 2, 3}, panicPRSource{bad: 2})
	if err == nil || !strings.Contains(err.Error(), "worker panicked (pull request 2)") {
		t.Fatalf("want the worker panic as the pool error, got %v", err)
	}
	if !merged[1] || !merged[3] || merged[2] {
		t.Fatalf("the healthy workers' results must survive the panic: %v", merged)
	}
	if panics.Recovered() != 1 {
		t.Fatalf("panics.Recovered() = %d, want 1", panics.Recovered())
	}
	if !strings.Contains(log.String(), `level=ERROR msg="worker panicked" site="pull request 2"`) {
		t.Errorf("log missing the worker panic line:\n%s", log.String())
	}
}
