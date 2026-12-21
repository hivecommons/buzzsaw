// Package procmetrics emits the Go runtime and build gauges shared by every
// /metrics exposition, standard library only. All series are label-free apart
// from buzzsaw_build_info, whose single version label is a closed one-value set.
package procmetrics

import (
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/hivecommons/buzzsaw/internal/version"
)

// start is the process start time, recorded at package initialisation.
var start = time.Now()

// Write emits goroutine count, heap allocation, process uptime and build info
// (all measured at exposition).
func Write(w io.Writer) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Fprintln(w, "# HELP buzzsaw_go_goroutines Number of goroutines (measured at exposition).")
	fmt.Fprintln(w, "# TYPE buzzsaw_go_goroutines gauge")
	fmt.Fprintf(w, "buzzsaw_go_goroutines %d\n", runtime.NumGoroutine())
	fmt.Fprintln(w, "# HELP buzzsaw_go_heap_alloc_bytes Bytes of allocated heap objects (measured at exposition).")
	fmt.Fprintln(w, "# TYPE buzzsaw_go_heap_alloc_bytes gauge")
	fmt.Fprintf(w, "buzzsaw_go_heap_alloc_bytes %d\n", ms.HeapAlloc)
	fmt.Fprintln(w, "# HELP buzzsaw_process_uptime_seconds Seconds since the process started (measured at exposition).")
	fmt.Fprintln(w, "# TYPE buzzsaw_process_uptime_seconds gauge")
	fmt.Fprintf(w, "buzzsaw_process_uptime_seconds %.0f\n", time.Since(start).Seconds())
	fmt.Fprintln(w, "# HELP buzzsaw_build_info Running build version, constant 1.")
	fmt.Fprintln(w, "# TYPE buzzsaw_build_info gauge")
	fmt.Fprintf(w, "buzzsaw_build_info{version=%q} 1\n", version.Version)
}
