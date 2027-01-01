package fjforge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forgejo"
	"github.com/hivecommons/buzzsaw/internal/testutil"
	"github.com/hivecommons/buzzsaw/internal/unstick"
)

// serve returns a writable adapter for o/r backed by h.
func serve(t *testing.T, h http.HandlerFunc) *Forge {
	t.Helper()
	srv := testutil.ServeHTTP(t, h)
	return New(forgejo.New(forgejo.Config{BaseURL: srv.URL, Repo: "o/r"}))
}

// pull builds one v1 pull response. headRepo "o/r" is the same repository,
// anything else a fork, and "" a deleted head repository.
func pull(n int, title, base, headRepo string) string {
	return pullBy(n, title, base, headRepo, "dev")
}

// pullBy is pull with the author's login.
func pullBy(n int, title, base, headRepo, login string) string {
	head := fmt.Sprintf(`"repo":{"full_name":%q}`, headRepo)
	if headRepo == "" {
		head = `"repo":null`
	}
	return fmt.Sprintf(`{"number":%d,"title":%q,"html_url":"https://h/o/r/pulls/%d",`+
		`"updated_at":"2026-12-01T00:00:00Z","user":{"login":%q},"labels":[{"name":"queue"}],`+
		`"head":{"sha":"aaa%d","ref":"feature-%d",%s},"base":{"ref":%q,"repo":{"full_name":"o/r"}}}`,
		n, title, n, login, n, n, head, base)
}

// compare answers the host's compare of base...sha: nothing left to merge for
// a head in landed, one commit ahead otherwise. It reports whether r was one.
func compare(w http.ResponseWriter, r *http.Request, landed ...string) bool {
	if !strings.HasPrefix(r.URL.Path, "/repos/o/r/compare/") {
		return false
	}
	n := 1
	for _, sha := range landed {
		if strings.HasSuffix(r.URL.Path, "..."+sha) {
			n = 0
		}
	}
	fmt.Fprintf(w, `{"total_commits":%d}`, n)
	return true
}

func TestListOpenPRs(t *testing.T) {
	list := "[" + strings.Join([]string{
		pull(1, "Fix", "main", "o/r"),
		pull(2, "On another base", "dev", "o/r"),
		strings.Replace(pull(3, "A misleading title is irrelevant", "main", "o/r"), `"ref":"feature-3"`, `"ref":"buzzsaw/scratch/abc-merge"`, 1),
		pull(4, "WIP: not ready", "main", "o/r"),
		pull(5, "Draft: also held", "main", "o/r"),
		pull(6, "From a fork", "main", "x/r"),
		pull(7, "Deleted head repository", "main", ""),
		pull(8, "Landed in a queue batch, still open", "main", "o/r"),
		strings.Replace(pull(9, "buzzsaw: lookalike title", "main", "x/r"), `"ref":"feature-9"`, `"ref":"buzzsaw/scratch/abc-merge"`, 1),
	}, ",") + "]"
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if compare(w, r, "aaa8") {
			return
		}
		io.WriteString(w, list)
	})
	got, err := f.ListOpenPRs(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	// The other-base pull request, the queue's scratch pull request and a
	// pull request whose head already landed on the base (the host leaves a
	// batch member open) stay out; a WIP or Draft title counts as a draft, the queue's hold; a head
	// on another repository, or a deleted one, is a fork.
	want := []struct {
		number int
		draft  bool
		fork   bool
	}{{1, false, false}, {4, true, false}, {5, true, false}, {6, false, true}, {7, false, true}, {9, false, true}}
	if len(got) != len(want) {
		t.Fatalf("listed %d pull requests (%+v), want %d", len(got), got, len(want))
	}
	for i, w := range want {
		p := got[i]
		if p.Number != w.number || p.Draft != w.draft || p.Fork != w.fork {
			t.Errorf("pull request %d = number %d draft %v fork %v, want %d %v %v", i, p.Number, p.Draft, p.Fork, w.number, w.draft, w.fork)
		}
		if p.Title == "" || p.Author != "dev" || p.HeadSHA == "" || !reflect.DeepEqual(p.Labels, []string{"queue"}) {
			t.Errorf("pull request %d lost a field: %+v", i, p)
		}
		if !p.Updated.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
			t.Errorf("pull request %d updated_at = %v", i, p.Updated)
		}
	}
}

// TestListFollowsPages pins that every page of the open pull request list is
// read, and that the listing stops at its page cap instead of looping.
func TestListFollowsPages(t *testing.T) {
	runPages[unstick.PR](t, maxPRPages, pull(1, "Fix", "main", "o/r"),
		func(f *Forge) ([]unstick.PR, error) { return f.ListOpenPRs(context.Background(), "main") })
}

// runPages is the shared shape of a paged-listing test: the server serves
// item on full pages and then a one-item page, list walks the listing, and
// the pages walked and items returned are asserted against the case. A
// listing whose every page is full stops at maxPages instead of looping.
func runPages[T any](t *testing.T, maxPages int, item string, list func(f *Forge) ([]T, error)) {
	t.Helper()
	cases := []struct {
		name      string
		full      int // full pages served before a one-item page
		wantItems int
		wantPages int
	}{
		{"short second page ends the list", 1, perPage + 1, 2},
		{"list stops at its page cap", maxPages, perPage * maxPages, maxPages},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pages := 0
			f := serve(t, func(w http.ResponseWriter, r *http.Request) {
				if compare(w, r) {
					return
				}
				pages++
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				n := 1
				if page <= tc.full {
					n = perPage
				}
				io.WriteString(w, "["+strings.TrimSuffix(strings.Repeat(item+",", n), ",")+"]")
			})
			items, err := list(f)
			if err != nil {
				t.Fatal(err)
			}
			if pages != tc.wantPages {
				t.Errorf("pages = %d, want %d", pages, tc.wantPages)
			}
			if len(items) != tc.wantItems {
				t.Errorf("items = %d, want %d", len(items), tc.wantItems)
			}
		})
	}
}

// Forgejo computes mergeability asynchronously and serves one bit where
// GitHub serves mergeable_state, so null is asked for once more. A mergeable
// pull request whose merge base no longer matches the base tip is behind.
func TestPRDetail(t *testing.T) {
	cases := []struct {
		name     string
		answers  []string
		state    string
		wantCall int
	}{
		{"mergeable", []string{`{"number":1,"mergeable":true}`}, "clean", 1},
		{"conflict", []string{`{"number":1,"mergeable":false}`}, "dirty", 1},
		{"behind", []string{`{"number":1,"mergeable":true,"merge_base":"old","base":{"sha":"new"}}`}, "behind", 1},
		{"dirty wins over behind", []string{`{"number":1,"mergeable":false,"merge_base":"old","base":{"sha":"new"}}`}, "dirty", 1},
		{"older host omits ancestry", []string{`{"number":1,"mergeable":true}`}, "clean", 1},
		{"computing then mergeable", []string{`{"number":1,"mergeable":null}`, `{"number":1,"mergeable":true}`}, "clean", 2},
		{"never settles", []string{`{"number":1,"mergeable":null}`}, "unknown", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			f := serve(t, func(w http.ResponseWriter, r *http.Request) {
				io.WriteString(w, tc.answers[min(calls, len(tc.answers)-1)])
				calls++
			})
			p, err := f.PRDetail(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			if p.MergeableState != tc.state || calls != tc.wantCall {
				t.Errorf("state = %q after %d calls, want %q after %d", p.MergeableState, calls, tc.state, tc.wantCall)
			}
		})
	}
}

// Anything that did not finish successfully must never read as green, and an
// Actions run id is read out of the status target URL.
func TestChecks(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"statuses":[
{"context":"build","status":"success","description":"ok"},
{"context":"lint","state":"failure","description":"boom"},
{"context":"docs","state":"error","description":"bad"},
{"context":"tide","status":"pending","description":""},
{"context":"warn","status":"warning","description":"partial"},
{"context":"actions","status":"failure","target_url":"https://h/o/r/actions/runs/77/jobs/1","description":"toomanyrequests"}]}`)
	})
	got, err := f.Checks(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	want := []unstick.Check{
		{Name: "build", Conclusion: unstick.CheckSuccess, Output: "ok"},
		{Name: "lint", Conclusion: unstick.CheckFailure, Output: "boom"},
		{Name: "docs", Conclusion: unstick.CheckFailure, Output: "bad"},
		{Name: "tide", Conclusion: unstick.CheckPending},
		{Name: "warn", Conclusion: unstick.CheckSuccess, Output: "partial"},
		{Name: "actions", Conclusion: unstick.CheckFailure, RunID: 77, Output: "toomanyrequests"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("checks = %+v, want %+v", got, want)
	}
}

func TestChecksEscapesSHA(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.EscapedPath(); got != "/repos/o/r/commits/a%2F..%2Fb/status" {
			t.Errorf("escaped path = %q", got)
		}
		io.WriteString(w, `{"statuses":[]}`)
	})
	if _, err := f.Checks(context.Background(), "a/../b"); err != nil {
		t.Fatal(err)
	}
}

// TestChecksReadsEveryPage drives Checks against a server that pages the
// status listing: one full page of green contexts, then the deciding failure
// on a short page, so a caller that reads only the first page would see a
// green commit. A listing that fills every page is an error, not a
// truncated green.
func TestChecksReadsEveryPage(t *testing.T) {
	greens := func(n int) []map[string]string {
		list := make([]map[string]string, 0, n)
		for i := range n {
			list = append(list, map[string]string{"context": fmt.Sprintf("green-%03d", i), "status": "success"})
		}
		return list
	}
	late := map[string]string{"context": "late-fail", "status": "failure", "description": "boom"}
	cases := []struct {
		name    string
		full    int  // full pages served before the short page
		wantErr bool // the listing never ends: every page is full
	}{
		{"failure past page one is visible", 1, false},
		{"a listing that fills every page is an error", maxCheckPages, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := serve(t, func(w http.ResponseWriter, r *http.Request) {
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				list := append(greens(perPage-2), late) // a short page
				if page <= tc.full {
					list = greens(perPage)
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"statuses": list})
			})
			cs, err := f.Checks(context.Background(), "abc")
			if !tc.wantErr {
				if err != nil {
					t.Fatal(err)
				}
				last := cs[len(cs)-1]
				if last.Name != "late-fail" || last.Conclusion != unstick.CheckFailure {
					t.Errorf("last check = %+v, want the late failure", last)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "filled all") {
				t.Errorf("err = %v, want it to name the pages the listing filled", err)
			}
		})
	}
}

func TestFilesFollowPages(t *testing.T) {
	runPages[string](t, maxFilePages, `{"filename":"a.go"}`,
		func(f *Forge) ([]string, error) { return f.Files(context.Background(), 1) })
}

// A merge must carry the head and base that were classified. The v1 merge
// call takes no expected head, so the adapter re-reads the pull request and
// refuses a moved head or base itself.
func TestMergePinsHead(t *testing.T) {
	var head string
	var base string
	var mergeBase string
	var merges int
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			merges++
			return
		}
		fmt.Fprintf(w, `{"number":7,"mergeable":true,"head":{"sha":%q},"merge_base":%q,"base":{"sha":%q}}`, head, mergeBase, base)
	})
	ctx := context.Background()
	head = "abc"
	base = "base2"
	mergeBase = "base2"
	if err := f.Merge(ctx, 7, "abc", "squash"); err != nil {
		t.Fatal(err)
	}
	if merges != 1 {
		t.Errorf("%d merges, want one", merges)
	}
	head = "moved"
	err := f.Merge(ctx, 7, "abc", "squash")
	if err == nil || !strings.Contains(err.Error(), "head moved") {
		t.Errorf("err = %v, want a moved head to refuse the merge", err)
	}
	if merges != 1 {
		t.Errorf("a moved head still merged: %d merges", merges)
	}
	head = "abc"
	base = "base3"
	err = f.Merge(ctx, 7, "abc", "squash")
	if err == nil || !strings.Contains(err.Error(), "behind") {
		t.Errorf("err = %v, want a moved base to refuse the merge", err)
	}
	if merges != 1 {
		t.Errorf("a behind pull request still merged: %d merges", merges)
	}
}

func TestLabelWrites(t *testing.T) {
	var calls []string
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(raw))
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/labels":
			io.WriteString(w, `[{"id":3,"name":"queue"},{"id":4,"name":"buzzsaw/needs-author"}]`)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/labels":
			io.WriteString(w, `{"id":9,"name":"buzzsaw/loop-parked"}`)
		}
	})
	ctx := context.Background()
	if err := f.AddLabel(ctx, 7, "queue"); err != nil {
		t.Fatal(err)
	}
	// A label the repository does not have is created first, with the same
	// red the queue gives its failed marker.
	if err := f.AddLabel(ctx, 7, "buzzsaw/loop-parked"); err != nil {
		t.Fatal(err)
	}
	if err := f.RemoveLabel(ctx, 7, "buzzsaw/needs-author"); err != nil {
		t.Fatal(err)
	}
	// A label the repository no longer has is not an error.
	if err := f.RemoveLabel(ctx, 7, "buzzsaw/loop-parked"); err != nil {
		t.Fatal(err)
	}
	// The queue adapter's client serves every path under /repos/o/r.
	want := []string{
		"GET /repos/o/r/labels ",
		"POST /repos/o/r/issues/7/labels " + `{"labels":[3]}`,
		"GET /repos/o/r/labels ",
		"POST /repos/o/r/labels " + `{"color":"#e11d21","name":"buzzsaw/loop-parked"}`,
		"POST /repos/o/r/issues/7/labels " + `{"labels":[9]}`,
		"GET /repos/o/r/labels ",
		"DELETE /repos/o/r/issues/7/labels/4 ",
		"GET /repos/o/r/labels ",
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("label calls = %q, want %q", calls, want)
	}
}

// A label that is already gone from the pull request is not an error.
func TestRemoveLabelAlreadyGone(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, `[{"id":4,"name":"queue"}]`)
	})
	if err := f.RemoveLabel(context.Background(), 7, "queue"); err != nil {
		t.Fatalf("a label already gone from the pull request must not error: %v", err)
	}
}

// The two writes the v1 API cannot serve are refused by name, before any
// request is made.
func TestUnsupportedWrites(t *testing.T) {
	requests := 0
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
	})
	ctx := context.Background()
	for name, err := range map[string]error{
		"update-branch": f.UpdateBranch(ctx, 7, "abc"),
		"rerun-failed":  f.RerunFailed(ctx, 99),
	} {
		if err == nil {
			t.Errorf("%s: the adapter served a write the host has no endpoint for", name)
			continue
		}
		if !strings.Contains(err.Error(), "no endpoint") {
			t.Errorf("%s: err = %v, want it to name the missing endpoint", name, err)
		}
	}
	for _, action := range []string{unstick.ActUpdateBranch, unstick.ActRerunFailed} {
		if err := f.Refuse(action); err == nil {
			t.Errorf("%s was not refused before execution", action)
		}
	}
	if err := f.Refuse(unstick.ActMerge); err != nil {
		t.Errorf("merge was refused: %v", err)
	}
	if requests != 0 {
		t.Errorf("%d requests reached the server", requests)
	}
}

// Read-only is enforced at the transport: reads go through, writes are
// refused before any request leaves, and the rate budget is read from the
// host's response headers.
func TestReadOnlyAndRate(t *testing.T) {
	writes := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writes++
		}
		w.Header().Set("X-RateLimit-Remaining", "400")
		if strings.HasSuffix(r.URL.Path, "/status") {
			io.WriteString(w, `{"statuses":[{"context":"build","status":"success"}]}`)
			return
		}
		io.WriteString(w, `[]`)
	}))
	defer srv.Close()
	t.Setenv("FORGEJO_TOKEN", "tok")
	f, err := Open("o/r", srv.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	if f.Kind() != "forgejo" {
		t.Errorf("kind = %q", f.Kind())
	}
	cs, err := f.Checks(context.Background(), "abc")
	if err != nil || len(cs) != 1 {
		t.Fatalf("checks = %v, err = %v", cs, err)
	}
	if n, ok := f.RateRemaining(); !ok || n != 400 {
		t.Errorf("rate remaining = %d %v", n, ok)
	}
	for name, err := range map[string]error{
		"merge":   f.Merge(context.Background(), 1, "abc", "squash"),
		"comment": f.Comment(context.Background(), 1, "hi"),
		"label":   f.AddLabel(context.Background(), 1, "queue"),
		"update":  f.UpdateBranch(context.Background(), 1, "abc"),
		"rerun":   f.RerunFailed(context.Background(), 1),
	} {
		if err == nil {
			t.Errorf("%s: read-only adapter accepted a write", name)
		}
	}
	if writes != 0 {
		t.Errorf("%d writes reached the server", writes)
	}
}

func TestOpenNeedsURLAndToken(t *testing.T) {
	t.Setenv("FORGEJO_TOKEN", "tok")
	if _, err := Open("o/r", "", true); err == nil || !strings.Contains(err.Error(), "-api-url") {
		t.Errorf("err = %v, want it to name the missing API base URL", err)
	}
	t.Setenv("FORGEJO_TOKEN", "")
	_, err := Open("o/r", "https://host/api/v1", true)
	if err == nil || !strings.Contains(err.Error(), "FORGEJO_TOKEN") {
		t.Errorf("err = %v, want it to name the missing token", err)
	}
}

// TestCommentPostsBody pins the comment body the loop and unstick send.
func TestCommentPostsBody(t *testing.T) {
	var body string
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body = string(raw)
	})
	if err := f.Comment(context.Background(), 7, "diagnosis"); err != nil {
		t.Fatal(err)
	}
	if body != `{"body":"diagnosis"}` {
		t.Errorf("comment body = %q", body)
	}
}

// A failed read must surface, never read as an empty answer.
func TestReadErrorsSurface(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	ctx := context.Background()
	if _, err := f.ListOpenPRs(ctx, "main"); err == nil {
		t.Error("a failed listing must surface")
	}
	if _, err := f.BaseTip(ctx, "main"); err == nil {
		t.Error("a failed base tip read must surface")
	}
	if _, err := f.PRDetail(ctx, 1); err == nil {
		t.Error("a failed pull request read must surface")
	}
	if _, err := f.Checks(ctx, "abc"); err == nil {
		t.Error("a failed status listing must surface")
	}
	if _, err := f.Files(ctx, 1); err == nil {
		t.Error("a failed file listing must surface")
	}
	if err := f.Merge(ctx, 1, "abc", "squash"); err == nil {
		t.Error("a failed pull request read must refuse the merge")
	}
	if err := f.AddLabel(ctx, 1, "queue"); err == nil {
		t.Error("a failed label listing must surface")
	}
}

// TestBotAuthor pins that a "[bot]" login classifies as a bot, so the
// profiles' bot rule matches on Forgejo the way it does on GitHub.
func TestBotAuthor(t *testing.T) {
	list := "[" + pullBy(1, "Bump deps", "main", "o/r", "renovate[bot]") + "," + pull(2, "Fix", "main", "o/r") + "]"
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if compare(w, r) {
			return
		}
		io.WriteString(w, list)
	})
	got, err := f.ListOpenPRs(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Bot || got[1].Bot {
		t.Fatalf("bot flags = %+v, want the [bot] login only", got)
	}
}

// TestListLandedCompareError pins that a failed compare fails the listing
// rather than reporting a pull request that may already have landed.
func TestListLandedCompareError(t *testing.T) {
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/repos/o/r/compare/") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		io.WriteString(w, "["+pull(1, "Fix", "main", "o/r")+"]")
	})
	if _, err := f.ListOpenPRs(context.Background(), "main"); err == nil {
		t.Fatal("listing succeeded on a failed compare")
	}
}
