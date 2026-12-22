package forges_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forges"
)

// Open must wire Options.Log into the GitLab adapter: the queue passes one
// diagnostics sink for every forge, and a GitLab run used to drop it, so
// refused merges and spent poll budgets stayed invisible (#262).
func TestOpenWiresGitLabDiagnosticsLog(t *testing.T) {
	var lines []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	f, err := forges.Open(forges.Options{Forge: forges.GitLab, Repo: "g/p", APIURL: srv.URL + "/api/v4",
		Log: func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.BaseTip(context.Background(), "main"); err == nil {
		t.Fatal("first call is throttled")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := f.BaseTip(ctx, "main"); err == nil {
		t.Fatal("second call must wait out the Retry-After")
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "throttling") {
		t.Fatalf("logged %q, want the GitLab throttle wait through Options.Log", lines)
	}
}
