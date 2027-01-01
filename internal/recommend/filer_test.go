package recommend

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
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
			existing:    []map[string]any{{"number": 7, "html_url": "https://example.test/o/r/issues/7", "body": Marker("bz-222222222222") + "\n\nold"}},
			issue:       Issue{ID: "bz-222222222222", Title: "[buzzsaw] New title", Body: Marker("bz-222222222222") + "\n\nnew", Labels: []string{BaseLabel}},
			wantURL:     "https://example.test/o/r/issues/7",
			wantCreated: false,
			wantPatch:   1,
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
		})
	}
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
