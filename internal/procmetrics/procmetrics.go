// Package procmetrics emits the Go runtime and build gauges shared by every
// /metrics exposition: goroutine count, heap allocation, process uptime and
// the running build version. All series are label-free or carry the single
// fixed version label, so the family adds no scrape cardinality.
package procmetrics

import (
	"fmt"
	"io"
	"runtime"
	"time"

	"github.com/hivecommons/buzzsaw/internal/version"
)

// started records when this process began; package initialization runs
// before main, so it is process start to within init time.
var started = time.Now()

// Sample is one reading of the process gauges, taken at exposition time;
// write renders it, so tests can drive the exposition with fixed values.
type Sample struct {
	Goroutines int       // runtime.NumGoroutine at exposition
	HeapAlloc  uint64    // runtime.MemStats.HeapAlloc at exposition
	Now        time.Time // exposition time
	Started    time.Time // process start
	Version    string    // running build version
}

// Write renders the runtime and build gauges measured at exposition.
func Write(w io.Writer) {
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	write(w, Sample{
		Goroutines: runtime.NumGoroutine(),
		HeapAlloc:  ms.HeapAlloc,
		Now:        time.Now(),
		Started:    started,
		Version:    version.Version,
	})
}

// write renders one sample: three label-free gauges, then the build info
// gauge, whose single version label is a closed one-value set.
func write(w io.Writer, s Sample) {
	for _, g := range []struct {
		name, help string
		val        float64
	}{
		{"buzzsaw_go_goroutines", "Goroutines currently held by the process (measured at exposition).", float64(s.Goroutines)},
		{"buzzsaw_go_heap_alloc_bytes", "Heap bytes currently allocated (measured at exposition).", float64(s.HeapAlloc)},
		{"buzzsaw_process_uptime_seconds", "Seconds since the process started (measured at exposition).", s.Now.Sub(s.Started).Seconds()},
	} {
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n%s %g\n", g.name, g.help, g.name, g.name, g.val)
	}
	fmt.Fprintf(w, "# HELP buzzsaw_build_info Build version, carried by the version label; the value is always 1.\n# TYPE buzzsaw_build_info gauge\nbuzzsaw_build_info{version=%q} 1\n", s.Version)
}
