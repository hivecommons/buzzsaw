package capacity

import (
	"context"
	"errors"
	"testing"
)

// TestManagerCountsFilingFailures covers the metric source: a failed forge
// call, and filing enabled without a token, each bump the counter, while a
// successful filing does not.
func TestManagerCountsFilingFailures(t *testing.T) {
	cfg := Default()
	cfg.FileIssues = true
	breach := func(min int) Observation { return obs(at(min), 13, 0, 0) }
	f := &Fake{Err: errors.New("boom")}
	m := &Manager{Cfg: cfg, Repo: "org/app", Forge: f}
	ctx := context.Background()
	m.Tick(ctx, breach(0), at(0))
	m.Tick(ctx, breach(15), at(15))
	if got := m.FilingErrors(); got != 1 {
		t.Fatalf("forge failure: counter = %d, want 1", got)
	}
	f.Err = nil
	m.Tick(ctx, breach(30), at(30))
	if got := m.FilingErrors(); got != 1 {
		t.Fatalf("successful filing changed counter to %d", got)
	}
	nt := &Manager{Cfg: cfg, Repo: "org/app"}
	nt.Tick(ctx, breach(0), at(0))
	nt.Tick(ctx, breach(15), at(15))
	if got := nt.FilingErrors(); got != 1 {
		t.Fatalf("no token: counter = %d, want 1", got)
	}
}
