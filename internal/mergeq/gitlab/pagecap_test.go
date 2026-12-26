package gitlab_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/mergeq/gitlab"
)

// TestRefStatusRefusesAnEndlessListing checks that a pipeline listing too long
// to read within the page cap is an error, not a green verdict on a partial
// read.
func TestRefStatusRefusesAnEndlessListing(t *testing.T) {
	const giveUp = 1000 // well past the cap, so a missing cap ends the test instead of hanging it
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		pipelines := []map[string]any{}
		for i := 0; requests <= giveUp && i < gitlab.PageSize; i++ {
			pipelines = append(pipelines, map[string]any{"id": i + 1, "status": "success"})
		}
		_ = json.NewEncoder(w).Encode(pipelines)
	}))
	defer srv.Close()
	f := gitlab.New(gitlab.Config{BaseURL: srv.URL, Repo: "g/p"})
	st, err := f.RefStatus(context.Background(), "", "abcdef0123456789")
	if err == nil || !strings.Contains(err.Error(), "filled all") {
		t.Fatalf("want the page-cap error, got status %+v, err %v", st, err)
	}
}
