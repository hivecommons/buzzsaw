package ghforge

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

	"github.com/hivecommons/buzzsaw/internal/mergeq/github"
	"github.com/hivecommons/buzzsaw/internal/unstick"
)

// serve returns a writable adapter for o/r backed by h.
func serve(t *testing.T, h http.HandlerFunc) *Forge {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return New(github.New(github.Config{BaseURL: srv.URL, Repo: "o/r"}))
}

// Every head-moving or landing write must carry the head that was classified,
// so GitHub refuses it if the PR has moved since.
func TestWritesPinExpectedHead(t *testing.T) {
	var got []string
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		body := map[string]string{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Errorf("body %q: %v", raw, err)
			}
		}
		got = append(got, fmt.Sprintf("%s %s %v", r.Method, r.URL.Path, body))
		w.Write([]byte(`{}`))
	})
	ctx := context.Background()
	for _, err := range []error{
		f.Merge(ctx, 7, "abc", "squash"),
		f.UpdateBranch(ctx, 7, "abc"),
		f.RerunFailed(ctx, 99),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"PUT /repos/o/r/pulls/7/merge map[merge_method:squash sha:abc]",
		"PUT /repos/o/r/pulls/7/update-branch map[expected_head_sha:abc]",
		"POST /repos/o/r/actions/runs/99/rerun-failed-jobs map[]",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("writes = %q\nwant     %q", got, want)
	}
}

func TestListingsFollowPages(t *testing.T) {
	cases := []struct {
		name      string
		full      int // full pages served before a one-item page
		maxPages  int
		wantPages int
	}{
		{"short second page ends the PR list", 1, maxPRPages, 2},
		{"short second page ends the file list", 1, maxFilePages, 2},
		{"PR list stops at its page cap", maxPRPages + 1, maxPRPages, maxPRPages},
		{"file list stops at its page cap", maxFilePages + 1, maxFilePages, maxFilePages},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pages := 0
			f := serve(t, func(w http.ResponseWriter, r *http.Request) {
				pages++
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				n := 1
				if page <= tc.full {
					n = perPage
				}
				w.Write([]byte("[" + strings.TrimSuffix(strings.Repeat("{},", n), ",") + "]"))
			})
			var items int
			var err error
			if tc.maxPages == maxPRPages {
				var prs []unstick.PR
				prs, err = f.ListOpenPRs(context.Background(), "main")
				items = len(prs)
			} else {
				var files []string
				files, err = f.Files(context.Background(), 1)
				items = len(files)
			}
			if err != nil {
				t.Fatal(err)
			}
			want := perPage * tc.wantPages
			if tc.full < tc.maxPages {
				want = perPage*tc.full + 1
			}
			if pages != tc.wantPages || items != want {
				t.Errorf("pages = %d, items = %d, want %d and %d", pages, items, tc.wantPages, want)
			}
		})
	}
}

// Fork and Bot decide what unstick may touch, and GitHub computes
// mergeable_state lazily, so "unknown" is asked for once more.
func TestPRDetail(t *testing.T) {
	const same = `"base":{"repo":{"full_name":"o/r"}},"head":{"repo":{"full_name":"o/r"}}`
	cases := []struct {
		name      string
		answers   []string
		fork, bot bool
		state     string
	}{
		{"same repo human", []string{`{` + same + `,"user":{"login":"dev","type":"User"},"mergeable_state":"clean"}`}, false, false, "clean"},
		{"fork head", []string{`{"base":{"repo":{"full_name":"o/r"}},"head":{"repo":{"full_name":"x/r"}},"mergeable_state":"clean"}`}, true, false, "clean"},
		{"deleted fork", []string{`{"base":{"repo":{"full_name":"o/r"}},"head":{"repo":null},"mergeable_state":"clean"}`}, true, false, "clean"},
		{"bot by type", []string{`{` + same + `,"user":{"login":"app","type":"Bot"},"mergeable_state":"clean"}`}, false, true, "clean"},
		{"bot by login", []string{`{` + same + `,"user":{"login":"app[bot]","type":"User"},"mergeable_state":"clean"}`}, false, true, "clean"},
		{"unknown is retried", []string{`{` + same + `,"mergeable_state":"unknown"}`, `{` + same + `,"mergeable_state":"dirty"}`}, false, false, "dirty"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			f := serve(t, func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(tc.answers[min(calls, len(tc.answers)-1)]))
				calls++
			})
			p, err := f.PRDetail(context.Background(), 1)
			if err != nil {
				t.Fatal(err)
			}
			if p.Fork != tc.fork || p.Bot != tc.bot || p.MergeableState != tc.state || calls != len(tc.answers) {
				t.Errorf("fork = %v, bot = %v, state = %q, calls = %d", p.Fork, p.Bot, p.MergeableState, calls)
			}
		})
	}
}

// Anything that did not finish successfully must never read as green.
func TestConclusions(t *testing.T) {
	cases := []struct{ status, conclusion, want string }{
		{"completed", "success", unstick.CheckSuccess},
		{"completed", "neutral", unstick.CheckSuccess},
		{"completed", "cancelled", unstick.CheckFailure},
		{"completed", "timed_out", unstick.CheckFailure},
		{"completed", "action_required", unstick.CheckFailure},
		{"queued", "", unstick.CheckPending},
	}
	for _, tc := range cases {
		assertConclusion(t, tc.status, tc.conclusion, tc.want)
	}
	f := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/status") {
			w.Write([]byte(`{"statuses":[{"context":"a","state":"success"},{"context":"b","state":"failure"},{"context":"c","state":"error"}]}`))
			return
		}
		w.Write([]byte(`{}`))
	})
	got, err := f.Checks(context.Background(), "abc")
	if err != nil {
		t.Fatal(err)
	}
	want := []unstick.Check{{Name: "a", Conclusion: unstick.CheckSuccess},
		{Name: "b", Conclusion: unstick.CheckFailure}, {Name: "c", Conclusion: unstick.CheckFailure}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("checks = %+v, want %+v", got, want)
	}
}

func assertConclusion(t *testing.T, status, conclusion, want string) {
	t.Helper()
	got := runConclusion(status, conclusion)
	if got != want {
		t.Errorf("runConclusion(%q, %q) = %q, want %q", status, conclusion, got, want)
	}
}
