package ghactions

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ci"
)

// pagedAPI answers by path substring with the pages in order, and records the
// paths it was asked for.
type pagedAPI struct {
	pages map[string][]string
	paths []string
	err   error
}

func (p *pagedAPI) Get(ctx context.Context, path string, v any) error {
	p.paths = append(p.paths, path)
	if p.err != nil {
		return p.err
	}
	for marker, pages := range p.pages {
		if strings.Contains(path, marker) {
			var n int
			if i := strings.LastIndex(path, "page="); i >= 0 {
				fmt.Sscanf(path[i:], "page=%d", &n)
			}
			if n < 1 || n > len(pages) {
				return fmt.Errorf("no page %d for %s", n, path)
			}
			return (&fakeAPI{routes: map[string]string{"": pages[n-1]}}).Get(ctx, path, v)
		}
	}
	return fmt.Errorf("unexpected path %s", path)
}

func fileRows(n int, prefix string) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"filename":"%s%d.go"}`, prefix, i)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

func TestPullRequestFilesPagesAndCaches(t *testing.T) {
	api := &pagedAPI{pages: map[string][]string{"repos/o/r/pulls/5/files": {fileRows(perPage, "a"), fileRows(2, "b")}}}
	ad := New("o/r", api, &memCache{m: map[string]any{}})
	files, err := ad.PullRequestFiles(context.Background(), 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != perPage+2 || files[0] != "a0.go" || files[len(files)-1] != "b1.go" {
		t.Fatalf("got %d files, first %q last %q", len(files), files[0], files[len(files)-1])
	}
	if len(api.paths) != 2 {
		t.Fatalf("want 2 page requests, got %v", api.paths)
	}
	again, err := ad.PullRequestFiles(context.Background(), 5)
	if err != nil || len(again) != len(files) || len(api.paths) != 2 {
		t.Fatalf("second call must come from cache: %d files, err %v, calls %v", len(again), err, api.paths)
	}
}

func TestPullRequestFilesShortFirstPageStops(t *testing.T) {
	api := &pagedAPI{pages: map[string][]string{"pulls/9/files": {fileRows(1, "x")}}}
	files, err := New("o/r", api, nil).PullRequestFiles(context.Background(), 9)
	if err != nil || len(files) != 1 || len(api.paths) != 1 {
		t.Fatalf("files %v err %v calls %v", files, err, api.paths)
	}
}

func TestPullRequestFilesError(t *testing.T) {
	cache := &memCache{m: map[string]any{}}
	api := &pagedAPI{err: fmt.Errorf("boom")}
	if _, err := New("o/r", api, cache).PullRequestFiles(context.Background(), 1); err == nil {
		t.Fatal("want the API error")
	}
	if len(cache.m) != 0 {
		t.Fatalf("a failed listing must not be cached: %v", cache.m)
	}
}

func prRow(num int, base, created, updated string, merged string) string {
	m := "null"
	if merged != "" {
		m = `"` + merged + `"`
	}
	return fmt.Sprintf(`{"number":%d,"created_at":%q,"updated_at":%q,"merged_at":%s,"base":{"ref":%q}}`, num, created, updated, m, base)
}

func TestMergedPRsFiltersWindowAndBranch(t *testing.T) {
	since := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	until := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	page := "[" + strings.Join([]string{
		prRow(1, "main", "2026-12-11T00:00:00Z", "2026-12-15T00:00:00Z", "2026-12-15T00:00:00Z"), // kept
		prRow(2, "main", "2026-12-11T00:00:00Z", "2026-12-16T00:00:00Z", ""),                     // closed unmerged
		prRow(3, "dev", "2026-12-11T00:00:00Z", "2026-12-16T00:00:00Z", "2026-12-16T00:00:00Z"),  // other branch
		prRow(4, "main", "2026-12-11T00:00:00Z", "2026-12-25T00:00:00Z", "2026-12-24T00:00:00Z"), // merged after until
		prRow(5, "main", "2026-11-01T00:00:00Z", "2026-12-12T00:00:00Z", "2026-12-09T00:00:00Z"), // merged before since
		prRow(6, "main", "2026-11-01T00:00:00Z", "2026-12-01T00:00:00Z", "2026-12-01T00:00:00Z"), // stale, stops the walk
	}, ",") + "]"
	api := &pagedAPI{pages: map[string][]string{"state=closed": {page}}}
	ad := New("o/r", api, nil)
	q := ci.Query{Branch: "main", Since: since, Until: until}
	prs, err := ad.MergedPRs(context.Background(), q)
	if err != nil {
		t.Fatal(err)
	}
	if len(prs) != 1 || prs[0].Number != 1 || !prs[0].MergedAt.Equal(time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("got %+v", prs)
	}
	n, err := ad.MergedPRCount(context.Background(), q)
	if err != nil || n != 1 {
		t.Fatalf("count %d err %v", n, err)
	}
}

func TestMergedPRsPagesUntilStale(t *testing.T) {
	since := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	full := make([]string, perPage)
	for i := range full {
		full[i] = prRow(i+1, "main", "2026-12-11T00:00:00Z", "2026-12-15T00:00:00Z", "2026-12-15T00:00:00Z")
	}
	page1 := "[" + strings.Join(full, ",") + "]"
	page2 := "[" + prRow(1000, "main", "2026-12-11T00:00:00Z", "2026-12-12T00:00:00Z", "2026-12-12T00:00:00Z") + "]"
	api := &pagedAPI{pages: map[string][]string{"state=closed": {page1, page2}}}
	prs, err := New("o/r", api, nil).MergedPRs(context.Background(), ci.Query{Since: since})
	if err != nil || len(prs) != perPage+1 || len(api.paths) != 2 {
		t.Fatalf("got %d prs, err %v, calls %v", len(prs), err, api.paths)
	}
}

func TestMergedPRsError(t *testing.T) {
	_, err := New("o/r", &pagedAPI{err: fmt.Errorf("boom")}, nil).MergedPRs(context.Background(), ci.Query{})
	if err == nil {
		t.Fatal("want the API error")
	}
	if n, err := New("o/r", &pagedAPI{err: fmt.Errorf("boom")}, nil).MergedPRCount(context.Background(), ci.Query{}); err == nil || n != 0 {
		t.Fatalf("count %d err %v", n, err)
	}
}

func TestAdapterIdentity(t *testing.T) {
	ad := New("o/r", &pagedAPI{}, nil)
	if ad.Name() != "github-actions" || ad.Repo() != "o/r" {
		t.Fatalf("%q %q", ad.Name(), ad.Repo())
	}
	if ev := ad.ListedEvents(); len(ev) != 1 || ev[0] != runsListEvent {
		t.Fatalf("events %v", ev)
	}
	ad.Estimated.Store(3)
	if ad.EstimatedRuns() != 3 {
		t.Fatalf("estimated %d", ad.EstimatedRuns())
	}
}

type memCache struct{ m map[string]any }

func (c *memCache) Load(key string, v any) bool {
	got, ok := c.m[key]
	if !ok {
		return false
	}
	if p, ok := v.(*[]string); ok {
		*p = got.([]string)
	}
	return true
}

func (c *memCache) Save(key string, v any) { c.m[key] = v }
