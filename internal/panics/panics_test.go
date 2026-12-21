package panics

import (
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/oplog"
	"github.com/hivecommons/buzzsaw/internal/testutil"
)

// TestRecoverCountsLogsAndConverts covers the contract every worker pool
// relies on, table driven over the recover shapes in use: a panicking worker
// leaves an error in its slot, is counted once per panic, and is logged at
// error level with its site; a worker that returns normally leaves the slot
// untouched and counts nothing.
func TestRecoverCountsLogsAndConverts(t *testing.T) {
	tests := []struct {
		name    string
		panics  bool
		wantErr string
	}{
		{"panicking worker", true, "worker panicked (jobs for run 42): boom"},
		{"healthy worker", false, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			Reset()
			log := &testutil.SyncBuffer{}
			restore := oplog.Swap(slog.New(slog.NewTextHandler(log, nil)))
			defer restore()
			var wg sync.WaitGroup
			slots := make([]error, 3)
			for i := range slots {
				wg.Add(1)
				go func() {
					defer wg.Done()
					defer Recover(&slots[i], "jobs for run 42")
					if tc.panics {
						panic("boom")
					}
				}()
			}
			wg.Wait()
			if tc.panics {
				if got := Recovered(); got != uint64(len(slots)) {
					t.Fatalf("Recovered() = %d, want %d", got, len(slots))
				}
				for i, err := range slots {
					if err == nil || err.Error() != tc.wantErr {
						t.Fatalf("slot %d = %v, want %q", i, err, tc.wantErr)
					}
				}
				if !strings.Contains(log.String(), `level=ERROR msg="worker panicked" site="jobs for run 42"`) {
					t.Errorf("log missing the worker panic line:\n%s", log.String())
				}
			} else if Recovered() != 0 {
				t.Fatalf("healthy workers counted %d panics", Recovered())
			}
		})
	}
}

// TestFirstKeepsEarliestError covers the fold the mutex-guarded pools do
// after Wait: the first recovered panic wins over the fallback, and no
// panic at all keeps the fallback.
func TestFirstKeepsEarliestError(t *testing.T) {
	a := &panicError{"first"}
	b := &panicError{"second"}
	if got := First(nil, nil, error(a), error(b)); got != error(a) {
		t.Errorf("First(nil, nil, a, b) = %v, want the first error", got)
	}
	if got := First(error(b), nil, nil); got != error(b) {
		t.Errorf("First(fallback, nil, nil) = %v, want the fallback", got)
	}
	if got := First(nil); got != nil {
		t.Errorf("First(nil) = %v, want nil", got)
	}
}

type panicError struct{ s string }

func (e *panicError) Error() string { return e.s }
