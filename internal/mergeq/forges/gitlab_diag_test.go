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

// Open must wire Options.Log into the GitLab adapter: the queue hands every
// forge one diagnostics sink, and a GitLab run used to drop it, so refused
// merges and spent poll budgets stayed invisible (#262). The adapter's own
// tests build it with gitlab.New and cannot see this; only Open can regress
// it, so this pins the wiring itself.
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
		t.Fatal("the 429 must fail the first call")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := f.BaseTip(ctx, "main"); err == nil {
		t.Fatal("the second call must wait out the Retry-After")
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "429") {
		t.Fatalf("the throttle wait must be logged through Options.Log, got:\n%s", strings.Join(lines, "\n"))
	}
}
