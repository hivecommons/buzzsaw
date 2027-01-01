package recommend

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ghrest"
)

func TestGitHubFiler(t *testing.T) {
	tests := []struct {
		name        string
		existing    []map[string]any
		dryRun      bool
		issue       Issue
		wantURL     string
		wantCreated bool
		wantPost    int
		wantPatch   int
		wantReopen  bool
		wantLabels  []string
	}{
		{
			name:        "creates when no matching open issue exists",
			existing:    []map[string]any{{"number": 1, "html_url": "https://example.test/o/r/issues/1", "body": "unrelated"}},
			issue:       Issue{ID: "bz-111111111111", Title: "[buzzsaw] Skip docs", Body: Marker("bz-111111111111") + "\n\nbody", Labels: []string{"ci"}},
			wantURL:     "https://example.test/o/r/issues/2",
			wantCreated: true,
			wantPost:    1,
			wantLabels:  []string{BaseLabel, "ci"},
		},
		{
			name:        "updates existing open issue matching marker",
			existing:    []map[string]any{{"number": 7, "html_url": "https://example.test/o/r/issues/7", "state": "open", "body": Marker("bz-222222222222") + "\n\nold"}},
			issue:       Issue{ID: "bz-222222222222", Title: "[buzzsaw] New title", Body: Marker("bz-222222222222") + "\n\nnew", Labels: []string{BaseLabel}},
			wantURL:     "https://example.test/o/r/issues/7",
			wantCreated: false,
			wantPatch:   1,
		},
		{
			name:        "reopens a closed issue matching the marker instead of filing a duplicate",
			existing:    []map[string]any{{"number": 7, "html_url": "https://example.test/o/r/issues/7", "state": "closed", "body": Marker("bz-222222222222") + "\n\nold"}},
			issue:       Issue{ID: "bz-222222222222", Title: "[buzzsaw] New title", Body: Marker("bz-222222222222") + "\n\nnew", Labels: []string{BaseLabel}},
			wantURL:     "https://example.test/o/r/issues/7",
			wantCreated: false,
			wantPatch:   1,
			wantReopen:  true,
		},
		{
			name:        "skips pull requests when deduplicating",
			existing:    []map[string]any{{"number": 3, "html_url": "https://example.test/o/r/pull/3", "body": Marker("bz-333333333333"), "pull_request": map[string]any{"url": "x"}}},
			issue:       Issue{ID: "bz-333333333333", Title: "[buzzsaw] Fix", Body: Marker("bz-333333333333"), Labels: []string{BaseLabel}},
			wantURL:     "https://example.test/o/r/issues/2",
			wantCreated: true,
			wantPost:    1,
			wantLabels:  []string{BaseLabel},
		},
		{
			name:        "dry run does not post or patch",
			existing:    nil,
			dryRun:      true,
			issue:       Issue{ID: "bz-444444444444", Title: "[buzzsaw] Fix", Body: Marker("bz-444444444444"), Labels: []string{BaseLabel}},
			wantURL:     "",
			wantCreated: true,
			wantPost:    0,
			wantPatch:   0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var posts, patches int
			var gotLabels []string
			var patchState string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/issues":
					if tc.existing == nil {
						_, _ = w.Write([]byte("[]"))
						return
					}
					_ = json.NewEncoder(w).Encode(tc.existing)
				case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/issues":
					posts++
					var body struct {
						Labels []string `json:"labels"`
					}
					_ = json.NewDecoder(r.Body).Decode(&body)
					gotLabels = body.Labels
					_ = json.NewEncoder(w).Encode(map[string]any{"number": 2, "html_url": "https://example.test/o/r/issues/2"})
				case r.Method == http.MethodPatch && r.URL.Path == "/repos/o/r/issues/7":
					patches++
					var body struct {
						State string `json:"state"`
					}
					_ = json.NewDecoder(r.Body).Decode(&body)
					patchState = body.State
					_ = json.NewEncoder(w).Encode(map[string]any{"number": 7, "html_url": "https://example.test/o/r/issues/7"})
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			filer := NewGitHubFiler(srv.URL, "tok")
			filer.DryRun = tc.dryRun
			url, created, err := filer.File(context.Background(), "o/r", tc.issue)
			if err != nil {
				t.Fatalf("File() error = %v", err)
			}
			if url != tc.wantURL || created != tc.wantCreated {
				t.Errorf("got (%q, %v), want (%q, %v)", url, created, tc.wantURL, tc.wantCreated)
			}
			if posts != tc.wantPost || patches != tc.wantPatch {
				t.Errorf("got posts=%d patches=%d, want posts=%d patches=%d", posts, patches, tc.wantPost, tc.wantPatch)
			}
			if tc.wantLabels != nil && !slices.Equal(gotLabels, tc.wantLabels) {
				t.Errorf("labels = %v, want %v", gotLabels, tc.wantLabels)
			}
			if tc.wantReopen && patchState != "open" {
				t.Errorf("patch state = %q, want %q for a closed issue", patchState, "open")
			}
			if !tc.wantReopen && patchState != "" {
				t.Errorf("patch state = %q, want none for an open issue", patchState)
			}
		})
	}
}

func TestFindIssue(t *testing.T) {
	closedAt := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	issue := func(n int, body string, extra ...map[string]any) map[string]any {
		m := map[string]any{"number": n, "html_url": fmt.Sprintf("https://example.test/o/r/issues/%d", n), "state": "open", "body": body}
		for _, e := range extra {
			for k, v := range e {
				m[k] = v
			}
		}
		return m
	}
	tests := []struct {
		name       string
		pages      [][]map[string]any
		status     int
		wantNil    bool
		wantErr    bool
		wantNumber int
		wantClosed *time.Time
	}{
		{
			name:       "returns the issue carrying the marker",
			pages:      [][]map[string]any{{issue(1, "unrelated"), issue(7, Marker("bz-222222222222"))}},
			wantNumber: 7,
		},
		{
			name:       "skips pull requests carrying the marker",
			pages:      [][]map[string]any{{issue(3, Marker("bz-222222222222"), map[string]any{"pull_request": map[string]any{"url": "x"}}), issue(9, Marker("bz-222222222222"))}},
			wantNumber: 9,
		},
		{
			name:    "returns nil when no labeled issue carries the marker",
			pages:   [][]map[string]any{{issue(1, "unrelated")}},
			wantNil: true,
		},
		{
			name:       "keeps scanning past a full first page",
			pages:      [][]map[string]any{filler(100), {issue(42, Marker("bz-222222222222"))}},
			wantNumber: 42,
		},
		{
			name:    "stops after scanMaxPages when earlier pages are full",
			pages:   [][]map[string]any{filler(100), filler(100), filler(100), filler(100), filler(100), {issue(601, Marker("bz-222222222222"))}},
			wantNil: true,
		},
		{
			name:       "carries the closed state and close time of a closed issue",
			pages:      [][]map[string]any{{issue(7, Marker("bz-222222222222"), map[string]any{"state": "closed", "closed_at": closedAt})}},
			wantNumber: 7,
			wantClosed: &closedAt,
		},
		{
			name:    "propagates a failed listing",
			pages:   nil,
			status:  http.StatusInternalServerError,
			wantErr: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var gotQuery string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status != 0 {
					http.Error(w, "boom", tc.status)
					return
				}
				gotQuery = r.URL.RawQuery
				page, _ := strconv.Atoi(r.URL.Query().Get("page"))
				if page < 1 || page > len(tc.pages) {
					_ = json.NewEncoder(w).Encode([]map[string]any{})
					return
				}
				_ = json.NewEncoder(w).Encode(tc.pages[page-1])
			}))
			defer srv.Close()

			c := &ghrest.Client{BaseURL: srv.URL, Token: "tok"}
			got, err := FindIssue(context.Background(), c, "o/r", "bz-222222222222")
			if tc.wantErr {
				if err == nil {
					t.Fatalf("FindIssue() error = nil, want one")
				}
				return
			}
			if err != nil {
				t.Fatalf("FindIssue() error = %v", err)
			}
			for _, want := range []string{"labels=buzzsaw", "state=all", "sort=updated"} {
				if !strings.Contains(gotQuery, want) {
					t.Errorf("query = %q, want it to contain %q", gotQuery, want)
				}
			}
			if tc.wantNil {
				if got != nil {
					t.Fatalf("FindIssue() = %+v, want nil", got)
				}
				return
			}
			if got == nil {
				t.Fatal("FindIssue() = nil, want an issue")
			}
			if got.Number != tc.wantNumber {
				t.Errorf("Number = %d, want %d", got.Number, tc.wantNumber)
			}
			if tc.wantClosed == nil && got.ClosedAt != nil {
				t.Errorf("ClosedAt = %v, want nil", got.ClosedAt)
			}
			if tc.wantClosed != nil && (got.ClosedAt == nil || !got.ClosedAt.Equal(*tc.wantClosed)) {
				t.Errorf("ClosedAt = %v, want %v", got.ClosedAt, *tc.wantClosed)
			}
		})
	}
}

// filler builds n unrelated labeled issues to fill a page.
func filler(n int) []map[string]any {
	out := make([]map[string]any, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, map[string]any{"number": 1000 + i, "html_url": fmt.Sprintf("https://example.test/o/r/issues/%d", 1000+i), "state": "open", "body": "unrelated"})
	}
	return out
}

func TestExtractEstimatedSaving(t *testing.T) {
	r := Recommendation{
		ID:              "bz-0123456789ab",
		Rule:            RuleDocsOnlySkip,
		Title:           "Skip docs",
		Size:            SizeS,
		Labels:          []string{BaseLabel},
		EstMinutesSaved: Saving{Value: 4.25, Label: LabelEstimate, Basis: "test"},
	}
	is := ToIssue(r)
	got, ok := ExtractEstimatedSaving(is.Body)
	if !ok || got != 4.25 {
		t.Fatalf("ExtractEstimatedSaving() = (%v, %v), want (4.25, true)", got, ok)
	}
	if _, ok := ExtractEstimatedSaving("no saving here"); ok {
		t.Fatal("expected false for body without estimated saving")
	}
}
