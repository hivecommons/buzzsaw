package server

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"sort"
	"sync"
)

// logger is the operational log for the server; tests may redirect it.
var logger = log.New(os.Stderr, "buzzsaw: ", log.LstdFlags)

// reqStats counts HTTP responses by status code for /metrics.
type reqStats struct {
	mu    sync.Mutex
	codes map[int]uint64
}

func (s *reqStats) inc(code int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.codes == nil {
		s.codes = map[int]uint64{}
	}
	s.codes[code]++
}

func (s *reqStats) write(w io.Writer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintln(w, "# HELP buzzsaw_http_requests_total HTTP responses by status code.")
	fmt.Fprintln(w, "# TYPE buzzsaw_http_requests_total counter")
	codes := make([]int, 0, len(s.codes))
	for c := range s.codes {
		codes = append(codes, c)
	}
	sort.Ints(codes)
	for _, c := range codes {
		fmt.Fprintf(w, "buzzsaw_http_requests_total{code=\"%d\"} %d\n", c, s.codes[c])
	}
}

type statusRecorder struct {
	http.ResponseWriter
	code int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.code = code
	r.ResponseWriter.WriteHeader(code)
}

// instrument counts every response and logs those with status >= 300.
func instrument(next http.Handler, st *reqStats) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w, code: http.StatusOK}
		next.ServeHTTP(rec, r)
		st.inc(rec.code)
		if rec.code >= 300 {
			logger.Printf("%s %s status=%d", r.Method, r.URL.Path, rec.code)
		}
	})
}

// writeHealth emits per-repo refresh error counts and panel state
// (0 warming, 1 fresh, 2 stale).
func (c *panelCache) writeHealth(w io.Writer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	repos := make([]string, 0, len(c.entries))
	byRepo := map[string]*panelEntry{}
	for _, e := range c.entries {
		repos = append(repos, e.src.Repo)
		byRepo[e.src.Repo] = e
	}
	sort.Strings(repos)
	fmt.Fprintln(w, "# HELP buzzsaw_panel_refresh_errors_total Failed panel refreshes.")
	fmt.Fprintln(w, "# TYPE buzzsaw_panel_refresh_errors_total counter")
	for _, r := range repos {
		fmt.Fprintf(w, "buzzsaw_panel_refresh_errors_total{repo=%q} %d\n", r, byRepo[r].refreshErrs)
	}
	fmt.Fprintln(w, "# HELP buzzsaw_panel_state Panel state: 0 warming, 1 fresh, 2 stale.")
	fmt.Fprintln(w, "# TYPE buzzsaw_panel_state gauge")
	for _, r := range repos {
		v := 0
		switch c.snapshot(byRepo[r]).State {
		case stateFresh:
			v = 1
		case stateStale:
			v = 2
		}
		fmt.Fprintf(w, "buzzsaw_panel_state{repo=%q} %d\n", r, v)
	}
}
