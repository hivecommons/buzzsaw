package server

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMemoDoesNotBlockOtherQueries(t *testing.T) {
	c := &memo[string, int]{ttl: time.Hour}
	release := make(chan struct{})
	started := make(chan struct{})
	var slowCalls atomic.Int32
	slow := func(context.Context, string) (int, error) {
		slowCalls.Add(1)
		started <- struct{}{}
		<-release
		return 1, nil
	}
	fast := func(context.Context, string) (int, error) { return 2, nil }
	if _, err := c.get(context.Background(), "cached", fast); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v, err := c.get(context.Background(), "slow", slow); err != nil || v != 1 {
				t.Errorf("slow get = %d, %v", v, err)
			}
		}()
	}
	<-started
	done := make(chan struct{})
	go func() {
		defer close(done)
		if v, _ := c.get(context.Background(), "cached", fast); v != 2 {
			t.Errorf("cached = %d", v)
		}
		if v, _ := c.get(context.Background(), "other", fast); v != 2 {
			t.Errorf("other = %d", v)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("cached and distinct queries blocked behind a running compute")
	}
	var sb strings.Builder
	c.write(&sb, "unstick")
	if !strings.Contains(sb.String(), "buzzsaw_unstick_inflight 1\n") {
		t.Errorf("metrics missing in-flight gauge:\n%s", sb.String())
	}
	close(release)
	wg.Wait()
	if n := slowCalls.Load(); n != 1 {
		t.Errorf("slow compute ran %d times, want 1 (shared)", n)
	}
}

// TestMemoCapsEntriesAndDropsExpired covers the memo bound. /v1/unstick and
// /v1/loop are unauthenticated and accept unlimited distinct repos, so a
// caller can grow the entry map monotonically: the memo must cap its entry
// count (evicting the least recently used, so a polled query stays resident),
// drop entries past the TTL, which can never be served again, and export the
// count so the cap being hit is visible in /metrics.
func TestMemoCapsEntriesAndDropsExpired(t *testing.T) {
	c := &memo[string, int]{ttl: 40 * time.Millisecond, max: 2}
	compute := func(_ context.Context, q string) (int, error) { return len(q), nil }
	get := func(q string) {
		t.Helper()
		if _, err := c.get(context.Background(), q, compute); err != nil {
			t.Fatalf("get %q: %v", q, err)
		}
	}
	// A third distinct query evicts the first: it is the least recently used.
	get("a")
	get("b")
	get("c")
	if len(c.entries) != 2 {
		t.Fatalf("entries = %d, want the cap of 2", len(c.entries))
	}
	if _, ok := c.entries["a"]; ok {
		t.Error("least recently used query survived eviction")
	}
	// Serving b again makes c the least recently used entry.
	get("b")
	get("d")
	if _, ok := c.entries["c"]; ok {
		t.Error("eviction did not follow use recency")
	}
	var sb strings.Builder
	c.write(&sb, "unstick")
	if !strings.Contains(sb.String(), "buzzsaw_unstick_cache_entries 2\n") {
		t.Errorf("metrics missing entry-count gauge:\n%s", sb.String())
	}
	// Entries past the TTL can never be served again; a later insert drops them.
	time.Sleep(50 * time.Millisecond)
	get("e")
	if len(c.entries) != 1 {
		t.Errorf("expired entries not dropped: %d held", len(c.entries))
	}
	if _, ok := c.entries["e"]; !ok {
		t.Error("fresh query not memoised")
	}
}

func TestMemoPanicReleasesFlight(t *testing.T) {
	c := &memo[string, int]{ttl: time.Hour}
	func() {
		defer func() { _ = recover() }()
		_, _ = c.get(context.Background(), "q", func(context.Context, string) (int, error) { panic("boom") })
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v, err := c.get(ctx, "q", func(context.Context, string) (int, error) { return 7, nil })
	if err != nil || v != 7 {
		t.Fatalf("get after panic = %d, %v; want 7, nil", v, err)
	}
	if len(c.inflight) != 0 {
		t.Errorf("inflight entries leaked: %d", len(c.inflight))
	}
}

func TestMemoFollowerSurvivesLeaderCancel(t *testing.T) {
	c := &memo[string, int]{ttl: time.Hour}
	leaderCtx, cancelLeader := context.WithCancel(context.Background())
	started := make(chan struct{})
	leaderDone := make(chan struct{})
	go func() {
		defer close(leaderDone)
		_, _ = c.get(leaderCtx, "q", func(ctx context.Context, _ string) (int, error) {
			close(started)
			<-ctx.Done()
			return 0, ctx.Err()
		})
	}()
	<-started
	res := make(chan error, 1)
	go func() {
		v, err := c.get(context.Background(), "q", func(context.Context, string) (int, error) { return 9, nil })
		if err == nil && v != 9 {
			err = context.DeadlineExceeded
		}
		res <- err
	}()
	time.Sleep(50 * time.Millisecond)
	cancelLeader()
	<-leaderDone
	select {
	case err := <-res:
		if err != nil {
			t.Fatalf("follower inherited leader failure: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("follower never completed")
	}
}
