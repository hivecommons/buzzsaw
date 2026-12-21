package forges_test

import (
	"testing"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forges"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forgetest"
)

// The budget an adapter parses off every response must be readable, not
// discarded: the queue exposition (and, for GitHub, the unstick gate) depend
// on it.
func TestRateBudgetReportedFromHeaders(t *testing.T) {
	for _, c := range []struct{ forge, remaining, reset, body string }{
		{forges.GitHub, "X-RateLimit-Remaining", "X-RateLimit-Reset", `{"object":{"sha":"abc"}}`},
		{forges.GitLab, "RateLimit-Remaining", "RateLimit-Reset", `{"name":"main","commit":{"id":"abc"}}`},
	} {
		t.Run(c.forge, func(t *testing.T) {
			forgetest.RateBudgetFromHeaders(t, c.remaining, c.reset, c.body, func(url string) forge.Forge {
				f, err := forges.Open(forges.Options{Forge: c.forge, Repo: "o/r", APIURL: url})
				if err != nil {
					t.Fatal(err)
				}
				return f
			})
		})
	}
}
