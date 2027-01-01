package forgejo_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forgejo"
)

// TestReadsEscapeSHA pins that the two reads that splice a host-supplied
// commit SHA into a request path, the status listing and the compare, escape
// it, so a SHA carrying path separators cannot steer the request to another
// endpoint. The unstick adapter's copy of the status read carries the same
// guard (TestChecksEscapesSHA there).
func TestReadsEscapeSHA(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		io.WriteString(w, `{"statuses":[],"total_commits":0}`)
	}))
	defer srv.Close()
	f := forgejo.New(forgejo.Config{BaseURL: srv.URL, Repo: "o/r"})
	if _, err := f.RefStatus(context.Background(), "", "a/../b"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Landed(context.Background(), "main", "a/../b"); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"/repos/o/r/commits/a%2F..%2Fb/status",
		"/repos/o/r/compare/main...a%2F..%2Fb",
	}
	if len(paths) != len(want) {
		t.Fatalf("made %d requests (%v), want %d", len(paths), paths, len(want))
	}
	for i, got := range paths {
		if got != want[i] {
			t.Errorf("request %d path = %q, want %q", i, got, want[i])
		}
	}
}
