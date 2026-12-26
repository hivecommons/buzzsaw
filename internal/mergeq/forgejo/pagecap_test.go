package forgejo_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forgejo"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forgetest"
)

// TestRefStatusRefusesAnEndlessListing checks that a status listing too long
// to read within the page cap is an error, not a green verdict on a partial
// read.
func TestRefStatusRefusesAnEndlessListing(t *testing.T) {
	const giveUp = 1000 // well past the cap, so a missing cap ends the test instead of hanging it
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		statuses := forgetest.GreenStatuses("ctx", forgejo.PageSize)
		if requests > giveUp {
			statuses = nil
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"statuses": statuses})
	}))
	defer srv.Close()
	f := forgejo.New(forgejo.Config{BaseURL: srv.URL, Repo: "o/r"})
	st, err := f.RefStatus(context.Background(), "", "abcdef0123456789")
	if err == nil || !strings.Contains(err.Error(), "filled all") {
		t.Fatalf("want the page-cap error, got status %+v, err %v", st, err)
	}
}
