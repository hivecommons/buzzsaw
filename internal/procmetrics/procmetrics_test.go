package procmetrics

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/version"
)

// TestWriteRendersRuntimeAndBuildGauges covers the exposition with fixed
// samples: three label-free gauges measured at exposition plus the build
// info gauge, whose single version label is a closed one-value set and whose
// value is always 1.
func TestWriteRendersRuntimeAndBuildGauges(t *testing.T) {
	cases := []struct {
		name string
		s    Sample
		want string
	}{
		{
			name: "one goroutine, empty heap, integer uptime",
			s:    Sample{Goroutines: 1, HeapAlloc: 0, Now: time.Unix(100, 0), Started: time.Unix(40, 0), Version: "0.1.0-dev"},
			want: `# HELP buzzsaw_go_goroutines Goroutines currently held by the process (measured at exposition).
# TYPE buzzsaw_go_goroutines gauge
buzzsaw_go_goroutines 1
# HELP buzzsaw_go_heap_alloc_bytes Heap bytes currently allocated (measured at exposition).
# TYPE buzzsaw_go_heap_alloc_bytes gauge
buzzsaw_go_heap_alloc_bytes 0
# HELP buzzsaw_process_uptime_seconds Seconds since the process started (measured at exposition).
# TYPE buzzsaw_process_uptime_seconds gauge
buzzsaw_process_uptime_seconds 60
# HELP buzzsaw_build_info Build version, carried by the version label; the value is always 1.
# TYPE buzzsaw_build_info gauge
buzzsaw_build_info{version="0.1.0-dev"} 1
`,
		},
		{
			name: "fractional uptime and a large heap",
			s:    Sample{Goroutines: 42, HeapAlloc: 1048576, Now: time.Unix(100, int64(500*time.Millisecond)), Started: time.Unix(99, 0), Version: "sha-abc1234"},
			want: `# HELP buzzsaw_go_goroutines Goroutines currently held by the process (measured at exposition).
# TYPE buzzsaw_go_goroutines gauge
buzzsaw_go_goroutines 42
# HELP buzzsaw_go_heap_alloc_bytes Heap bytes currently allocated (measured at exposition).
# TYPE buzzsaw_go_heap_alloc_bytes gauge
buzzsaw_go_heap_alloc_bytes 1.048576e+06
# HELP buzzsaw_process_uptime_seconds Seconds since the process started (measured at exposition).
# TYPE buzzsaw_process_uptime_seconds gauge
buzzsaw_process_uptime_seconds 1.5
# HELP buzzsaw_build_info Build version, carried by the version label; the value is always 1.
# TYPE buzzsaw_build_info gauge
buzzsaw_build_info{version="sha-abc1234"} 1
`,
		},
		{
			name: "an unset version still renders a label value",
			s:    Sample{Now: time.Unix(10, 0), Started: time.Unix(10, 0)},
			want: `# HELP buzzsaw_go_goroutines Goroutines currently held by the process (measured at exposition).
# TYPE buzzsaw_go_goroutines gauge
buzzsaw_go_goroutines 0
# HELP buzzsaw_go_heap_alloc_bytes Heap bytes currently allocated (measured at exposition).
# TYPE buzzsaw_go_heap_alloc_bytes gauge
buzzsaw_go_heap_alloc_bytes 0
# HELP buzzsaw_process_uptime_seconds Seconds since the process started (measured at exposition).
# TYPE buzzsaw_process_uptime_seconds gauge
buzzsaw_process_uptime_seconds 0
# HELP buzzsaw_build_info Build version, carried by the version label; the value is always 1.
# TYPE buzzsaw_build_info gauge
buzzsaw_build_info{version=""} 1
`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var b strings.Builder
			write(&b, tc.s)
			if got := b.String(); got != tc.want {
				t.Errorf("exposition =\n%s\nwant\n%s", got, tc.want)
			}
		})
	}
}

// TestWriteMeasuresTheLiveProcess covers the live reading: goroutines, heap
// and uptime are measured at exposition (parsed and bounded, not matched
// exactly), the uptime counts from process start, and build info carries the
// running version.
func TestWriteMeasuresTheLiveProcess(t *testing.T) {
	var b strings.Builder
	Write(&b)
	body := b.String()
	for _, tc := range []struct {
		family string
		min    float64
	}{
		{"buzzsaw_go_goroutines", 1},
		{"buzzsaw_go_heap_alloc_bytes", 0},
		{"buzzsaw_process_uptime_seconds", 0},
	} {
		m := regexp.MustCompile(`(?m)^` + tc.family + ` (\S+)$`).FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("%s gauge missing:\n%s", tc.family, body)
		}
		v, err := strconv.ParseFloat(m[1], 64)
		if err != nil || v < tc.min {
			t.Errorf("%s = %s, want at least %g", tc.family, m[1], tc.min)
		}
	}
	// The uptime counts from package initialization, so a test binary is
	// minutes old at most, not hours.
	if m := regexp.MustCompile(`(?m)^buzzsaw_process_uptime_seconds (\S+)$`).FindStringSubmatch(body); m != nil {
		if v, err := strconv.ParseFloat(m[1], 64); err != nil || v > 300 {
			t.Errorf("buzzsaw_process_uptime_seconds = %s, want well under 300", m[1])
		}
	}
	want := `buzzsaw_build_info{version="` + version.Version + `"} 1`
	if !strings.Contains(body, want) {
		t.Errorf("build info missing %q:\n%s", want, body)
	}
}
