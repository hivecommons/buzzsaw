package procmetrics

import (
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/version"
)

func TestWrite(t *testing.T) {
	var b strings.Builder
	Write(&b)
	body := b.String()
	for _, want := range []string{
		"# TYPE buzzsaw_go_goroutines gauge\nbuzzsaw_go_goroutines ",
		"# TYPE buzzsaw_go_heap_alloc_bytes gauge\nbuzzsaw_go_heap_alloc_bytes ",
		"# TYPE buzzsaw_process_uptime_seconds gauge\nbuzzsaw_process_uptime_seconds ",
		"# TYPE buzzsaw_build_info gauge\nbuzzsaw_build_info{version=\"" + version.Version + "\"} 1\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q in:\n%s", want, body)
		}
	}
}
