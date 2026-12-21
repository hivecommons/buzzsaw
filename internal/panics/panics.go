// Package panics counts and logs panics recovered on the worker goroutines
// the panel computation fans out onto. recover is per-goroutine, and those
// workers run far from the refresh goroutine, whose own guard can never
// catch them: before this package, a panic on any worker killed the whole
// serve process with only a raw stack dump. Each pool now converts a panic
// into its ordinary error path through Recover, so the failure flows out
// like any other (logged at error level, stale for /readyz, counted in
// buzzsaw_panel_refresh_errors_total) while the count kept here is added to
// the label-free buzzsaw_panel_refresh_panics_total by the exposition, so
// one counter keeps covering the whole refresh path.
package panics

import (
	"fmt"
	"runtime/debug"
	"sync/atomic"

	"github.com/hivecommons/buzzsaw/internal/oplog"
)

// recovered counts worker panics recovered anywhere in the process.
var recovered atomic.Uint64

// Recovered returns the process-wide count of recovered worker panics.
func Recovered() uint64 { return recovered.Load() }

// Note records one panic recovered on a worker goroutine and returns it as
// an error for the pool's error path. The panic is counted and logged at
// error level with its stack, because no caller runs on the goroutine the
// panic happened on and so none of them can log it. site names the work the
// worker was doing, for example "jobs for run 42".
func Note(site string, r any) error {
	recovered.Add(1)
	oplog.Default().Error("worker panicked", "site", site, "panic", fmt.Sprint(r), "stack", string(debug.Stack()))
	return fmt.Errorf("worker panicked (%s): %v", site, r)
}

// Recover is deferred by one worker of a fan-out pool: it converts a panic
// on the worker goroutine into an error stored in *err via Note, so the
// panic flows out through the pool's ordinary error path instead of killing
// the process. err is the worker's own slot (its errs[i], or a local the
// pool folds in after Wait), so no lock is taken while panicking.
func Recover(err *error, site string) {
	if r := recover(); r != nil {
		*err = Note(site, r)
	}
}

// First returns the first non-nil error of errs, or fallback when all are
// nil. The fan-out pools fold their per-worker panic slots into their first
// error after Wait.
func First(fallback error, errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return fallback
}

// Reset clears the process-wide count; tests use it to start from zero.
func Reset() { recovered.Store(0) }
