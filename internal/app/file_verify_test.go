package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ci"
	"github.com/hivecommons/buzzsaw/internal/diagnose"
	"github.com/hivecommons/buzzsaw/internal/recommend"
)

type verifyFakeAdapter struct {
	repo string
	runs []ci.Run
}

func (a *verifyFakeAdapter) Name() string { return "fake" }
func (a *verifyFakeAdapter) Repo() string { return a.repo }
func (a *verifyFakeAdapter) ListRuns(_ context.Context, q ci.Query) ([]ci.Run, error) {
	var out []ci.Run
	for _, r := range a.runs {
		if !q.Since.IsZero() && r.CreatedAt.Before(q.Since) {
			continue
		}
		if !q.Until.IsZero() && !r.CreatedAt.Before(q.Until) {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
func (a *verifyFakeAdapter) PullRequest(_ context.Context, n int) (ci.PullRequest, error) {
	return ci.PullRequest{Number: n, Merged: true}, nil
}
func (a *verifyFakeAdapter) PullRequestFiles(_ context.Context, _ int) ([]string, error) {
	return nil, nil
}

type fakeFiler struct {
	filed []recommend.Issue
}

func (f *fakeFiler) File(_ context.Context, repo string, is recommend.Issue) (string, bool, error) {
	f.filed = append(f.filed, is)
	return fmt.Sprintf("https://example.test/%s/issues/%d", repo, len(f.filed)), true, nil
}

type failingFiler struct {
	failedAfter int
	filed       int
}

func (f *failingFiler) File(_ context.Context, _ string, is recommend.Issue) (string, bool, error) {
	f.filed++
	if f.filed > f.failedAfter {
		return "", false, fmt.Errorf("filer unavailable")
	}
	return fmt.Sprintf("https://example.test/issues/%d", f.filed), true, nil
}

func makeTimedRun(id int64, sha string, at time.Time, mins float64, cancelled bool, workflow string) ci.Run {
	concl := ci.ConclusionSuccess
	if cancelled {
		concl = ci.ConclusionCancelled
	}
	end := at.Add(time.Duration(mins * float64(time.Minute)))
	return ci.Run{
		ID:         id,
		Workflow:   workflow,
		Event:      ci.EventPullRequest,
		HeadSHA:    sha,
		Conclusion: concl,
		CreatedAt:  at,
		Attempt:    1,
		Jobs: []ci.Job{{
			Name:        "test",
			Conclusion:  concl,
			CreatedAt:   at,
			StartedAt:   at,
			CompletedAt: end,
		}},
	}
}

// cancelledRunSet builds six cancelled one-job heads across two workflows, so
// diagnose files one cancelled-waste recommendation per workflow.
func cancelledRunSet(now time.Time) []ci.Run {
	var runs []ci.Run
	for i := 0; i < 6; i++ {
		at := now.Add(-time.Duration(i+1) * time.Hour)
		wf := "ci"
		if i%2 == 1 {
			wf = "ci2"
		}
		runs = append(runs, makeTimedRun(int64(i+1), fmt.Sprintf("sha-%d", i), at, 10, true, wf))
	}
	return runs
}

func TestFileFiltersAndFilesRecommendations(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	runs := cancelledRunSet(now)
	ad := &verifyFakeAdapter{repo: "o/r", runs: runs}
	ff := &fakeFiler{}
	src := Source{Repo: "o/r", Adapter: ad}
	res, err := File(context.Background(), src, now, FileOptions{
		Diagnose: diagnose.Options{MinSamples: 5},
		Filer:    ff,
	})
	if err != nil {
		t.Fatalf("File() error = %v", err)
	}
	if len(res) == 0 || len(ff.filed) != len(res) {
		t.Fatalf("expected filed recommendations, got res=%d filed=%d", len(res), len(ff.filed))
	}

	ff2 := &fakeFiler{}
	res2, err := File(context.Background(), src, now, FileOptions{
		Diagnose: diagnose.Options{MinSamples: 5},
		Filer:    ff2,
		Rules:    []string{"nonexistent-rule"},
	})
	if err != nil {
		t.Fatalf("File() filtered error = %v", err)
	}
	if len(res2) != 0 || len(ff2.filed) != 0 {
		t.Fatalf("expected 0 results for unmatched rule filter, got %d", len(res2))
	}
}

func appendRuns(runs []ci.Run, count int, idBase int64, prefix string, start time.Time, mins float64) []ci.Run {
	for i := 0; i < count; i++ {
		at := start.Add(time.Duration(i) * time.Hour)
		runs = append(runs, makeTimedRun(idBase+int64(i), fmt.Sprintf("%s-%d", prefix, i), at, mins, false, "ci"))
	}
	return runs
}

func TestVerifier(t *testing.T) {
	now := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	var runs []ci.Run
	runs = appendRuns(runs, 20, 100, "base", time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC), 12)
	runs = appendRuns(runs, 20, 200, "after", time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), 8)
	ad := &verifyFakeAdapter{repo: "o/r", runs: runs}
	src := Source{Repo: "o/r", Since: "2026-06-15", Until: "2026-06-20", Adapter: ad}

	tests := []struct {
		name             string
		baseline         float64
		expected         float64
		minHeads         int
		wantInsufficient bool
		wantMeets        bool
		wantSaving       float64
	}{
		{"meets acceptance over 20 heads with inferred baseline window", 0, 3, recommend.MinVerifyHeads, false, true, 4},
		{"insufficient data when heads below minHeads", 0, 3, 25, true, false, 4},
		{"fails acceptance when saving below expected", 0, 5, recommend.MinVerifyHeads, false, false, 4},
		{"explicit baseline skips baseline window fetch", 15, 6, recommend.MinVerifyHeads, false, true, 7},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := Verifier{Source: src, Now: now, Baseline: tc.baseline, ExpectedSaving: tc.expected}
			got, err := v.Verify(context.Background(), "o/r", "bz-0123456789ab", tc.minHeads)
			if err != nil {
				t.Fatalf("Verify() error = %v", err)
			}
			if got.InsufficientData != tc.wantInsufficient {
				t.Errorf("InsufficientData = %v, want %v", got.InsufficientData, tc.wantInsufficient)
			}
			if got.MeetsAcceptance != tc.wantMeets {
				t.Errorf("MeetsAcceptance = %v, want %v", got.MeetsAcceptance, tc.wantMeets)
			}
			if got.MeasuredSaving != tc.wantSaving {
				t.Errorf("MeasuredSaving = %v, want %v", got.MeasuredSaving, tc.wantSaving)
			}
		})
	}
}

func TestVerifierBaselineHeadsGate(t *testing.T) {
	now := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)
	var runs []ci.Run
	runs = appendRuns(runs, 4, 100, "base", time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC), 12)
	runs = appendRuns(runs, 20, 200, "after", time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC), 8)
	ad := &verifyFakeAdapter{repo: "o/r", runs: runs}
	src := Source{Repo: "o/r", Since: "2026-06-15", Until: "2026-06-20", Adapter: ad}

	v := Verifier{Source: src, Now: now, ExpectedSaving: 3}
	got, err := v.Verify(context.Background(), "o/r", "bz-0123456789ab", recommend.MinVerifyHeads)
	if err != nil {
		t.Fatalf("Verify() error = %v", err)
	}
	if !got.InsufficientData {
		t.Error("InsufficientData = false, want true for a baseline window below the minimum heads")
	}
	if got.MeetsAcceptance {
		t.Error("MeetsAcceptance = true, want no verdict over a thin baseline window")
	}
	if got.BaselineHeads != 4 {
		t.Errorf("BaselineHeads = %d, want 4", got.BaselineHeads)
	}
}

func TestFileReturnsPartialResultsWithError(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	runs := cancelledRunSet(now)
	ad := &verifyFakeAdapter{repo: "o/r", runs: runs}
	src := Source{Repo: "o/r", Adapter: ad}

	all := &fakeFiler{}
	resAll, err := File(context.Background(), src, now, FileOptions{
		Diagnose: diagnose.Options{MinSamples: 5},
		Filer:    all,
	})
	if err != nil {
		t.Fatalf("File() error = %v", err)
	}
	if len(resAll) < 2 {
		t.Fatalf("test setup needs at least 2 recommendations, got %d", len(resAll))
	}

	ff := &failingFiler{failedAfter: len(resAll) - 1}
	res, err := File(context.Background(), src, now, FileOptions{
		Diagnose: diagnose.Options{MinSamples: 5},
		Filer:    ff,
	})
	if err == nil {
		t.Fatal("File() error = nil, want the filer failure")
	}
	if len(res) != len(resAll)-1 {
		t.Fatalf("partial results = %d, want %d", len(res), len(resAll)-1)
	}
}

func TestSeedFromIssue(t *testing.T) {
	closed := time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)
	bodyWithSaving := "Estimated saving: **4.5 min per head** (estimate). basis"
	tests := []struct {
		name         string
		since        string
		expected     float64
		iss          *recommend.LabeledIssue
		lookupErr    error
		wantSince    string
		wantExpected float64
		wantNotes    []string
	}{
		{
			name:         "a closed issue seeds the merge time and the estimate",
			iss:          &recommend.LabeledIssue{Body: bodyWithSaving, State: "closed", ClosedAt: &closed},
			wantSince:    closed.Format(time.RFC3339),
			wantExpected: 4.5,
		},
		{
			name:         "an open issue leaves the default window, noted",
			iss:          &recommend.LabeledIssue{Body: bodyWithSaving, State: "open"},
			wantExpected: 4.5,
			wantNotes:    []string{"the labeled issue is still open, so the fix has not merged", defaultWindowNote},
		},
		{
			name:         "an issue closed as not planned leaves the default window, noted",
			iss:          &recommend.LabeledIssue{Body: bodyWithSaving, State: "closed", StateReason: "not_planned", ClosedAt: &closed},
			wantExpected: 4.5,
			wantNotes:    []string{"the labeled issue was closed as not planned, so the fix has not merged", defaultWindowNote},
		},
		{
			name:         "an issue closed as completed seeds the merge time",
			iss:          &recommend.LabeledIssue{Body: bodyWithSaving, State: "closed", StateReason: "completed", ClosedAt: &closed},
			wantSince:    closed.Format(time.RFC3339),
			wantExpected: 4.5,
		},
		{
			name:      "a failed lookup is noted, not fatal",
			lookupErr: fmt.Errorf("rate limited"),
			wantNotes: []string{"issue lookup failed: rate limited", defaultWindowNote},
		},
		{
			name:      "a missing issue is noted",
			wantNotes: []string{"no labeled issue carries the marker for this recommendation", defaultWindowNote},
		},
		{
			name:         "an explicit since keeps its window",
			since:        "2026-06-16",
			iss:          &recommend.LabeledIssue{Body: bodyWithSaving, State: "open"},
			wantSince:    "2026-06-16",
			wantExpected: 4.5,
		},
		{
			name:      "a missing issue with an explicit since notes only the missing marker",
			since:     "2026-06-16",
			wantSince: "2026-06-16",
			wantNotes: []string{"no labeled issue carries the marker for this recommendation"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			since, expected, notes := seedFromIssue(tc.since, tc.expected, tc.iss, tc.lookupErr)
			if since != tc.wantSince {
				t.Errorf("since = %q, want %q", since, tc.wantSince)
			}
			if expected != tc.wantExpected {
				t.Errorf("expected saving = %v, want %v", expected, tc.wantExpected)
			}
			if len(notes) != len(tc.wantNotes) {
				t.Fatalf("notes = %v, want %v", notes, tc.wantNotes)
			}
			for i, want := range tc.wantNotes {
				if notes[i] != want {
					t.Errorf("notes[%d] = %q, want %q", i, notes[i], want)
				}
			}
		})
	}
}

func TestVerifierLookupIssue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, "bad token", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/repos/o/r/issues" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"number": 7, "html_url": "https://example.test/o/r/issues/7", "state": "closed", "closed_at": "2026-06-15T10:00:00Z", "body": recommend.Marker("bz-0123456789ab")},
		})
	}))
	defer srv.Close()

	v := Verifier{IssueAPIURL: srv.URL, IssueToken: "tok", Source: Source{Repo: "o/r"}}
	iss, err := v.lookupIssue(context.Background(), "o/r", "bz-0123456789ab")
	if err != nil {
		t.Fatalf("lookupIssue() error = %v", err)
	}
	if iss == nil || iss.Number != 7 || iss.State != "closed" {
		t.Fatalf("lookupIssue() = %+v, want issue 7 closed", iss)
	}
	if iss.ClosedAt == nil || !iss.ClosedAt.Equal(time.Date(2026, 6, 15, 10, 0, 0, 0, time.UTC)) {
		t.Fatalf("ClosedAt = %v, want 2026-06-15T10:00:00Z", iss.ClosedAt)
	}

	vBad := Verifier{IssueAPIURL: srv.URL + "/missing", IssueToken: "tok", Source: Source{Repo: "o/r"}}
	if iss, err := vBad.lookupIssue(context.Background(), "o/r", "bz-0123456789ab"); err == nil || iss != nil {
		t.Fatalf("lookupIssue() on a bad path = (%v, %v), want an error", iss, err)
	}

	// A non-GitHub-backed source (such as tekton with a forgejo PR source)
	// must not send the GitHub issue lookup to the forgejo API root.
	vTekton := Verifier{
		IssueAPIURL: srv.URL,
		IssueToken:  "tok",
		Source: Source{
			Repo:     "o/r",
			Backend:  "tekton",
			PRSource: "forgejo",
			ForgeURL: "https://forgejo.example.test/api/v1",
		},
	}
	if iss, err := vTekton.lookupIssue(context.Background(), "o/r", "bz-0123456789ab"); err != nil || iss == nil || iss.Number != 7 {
		t.Fatalf("lookupIssue() on non-GitHub-backed source = (%+v, %v), want issue 7", iss, err)
	}
}

func TestFileNilFilerDryRun(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	runs := cancelledRunSet(now)
	ad := &verifyFakeAdapter{repo: "o/r", runs: runs}

	var posts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/o/r/issues":
			_, _ = w.Write([]byte("[]"))
		case r.Method == http.MethodPost && r.URL.Path == "/repos/o/r/issues":
			posts++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"number":   posts,
				"html_url": fmt.Sprintf("https://example.test/o/r/issues/%d", posts),
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	t.Setenv("GH_TOKEN", "tok")
	src := Source{Repo: "o/r", ForgeURL: srv.URL, Adapter: ad}

	dryRes, err := File(context.Background(), src, now, FileOptions{
		Diagnose: diagnose.Options{MinSamples: 5},
		DryRun:   true,
	})
	if err != nil {
		t.Fatalf("File(DryRun=true) error = %v", err)
	}
	if len(dryRes) == 0 {
		t.Fatal("File(DryRun=true) returned 0 results")
	}
	if posts != 0 {
		t.Fatalf("File(DryRun=true) issued %d POSTs, want 0", posts)
	}
	for _, r := range dryRes {
		if !r.DryRun {
			t.Errorf("result %s DryRun = false, want true", r.ID)
		}
	}

	writeRes, err := File(context.Background(), src, now, FileOptions{
		Diagnose: diagnose.Options{MinSamples: 5},
		DryRun:   false,
	})
	if err != nil {
		t.Fatalf("File(DryRun=false) error = %v", err)
	}
	if posts != len(writeRes) {
		t.Fatalf("File(DryRun=false) issued %d POSTs, want %d", posts, len(writeRes))
	}
	for _, r := range writeRes {
		if r.DryRun {
			t.Errorf("result %s DryRun = true, want false", r.ID)
		}
	}
}

func TestVerifierBaselineWindow(t *testing.T) {
	afterSince := time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)
	afterUntil := time.Date(2026, 6, 20, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name      string
		since     string
		until     string
		wantSince time.Time
		wantUntil time.Time
		wantErr   bool
	}{
		{
			name:      "explicit since and until",
			since:     "2026-06-01",
			until:     "2026-06-10",
			wantSince: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
			wantUntil: time.Date(2026, 6, 10, 0, 0, 0, 0, time.UTC),
		},
		{
			name:      "only since defaults until to afterSince",
			since:     "2026-06-10T12:00:00Z",
			wantSince: time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC),
			wantUntil: afterSince,
		},
		{
			name:      "only until defaults since to DefaultWindow before until",
			until:     "2026-06-12",
			wantSince: time.Date(2026, 6, 11, 0, 0, 0, 0, time.UTC),
			wantUntil: time.Date(2026, 6, 12, 0, 0, 0, 0, time.UTC),
		},
		{
			name:    "invalid baseline-since returns parse error",
			since:   "not-a-date",
			wantErr: true,
		},
		{
			name:    "invalid baseline-until returns parse error",
			until:   "not-a-date",
			wantErr: true,
		},
		{
			name:    "since equal to until returns validation error",
			since:   "2026-06-10",
			until:   "2026-06-10",
			wantErr: true,
		},
		{
			name:    "since after until returns validation error",
			since:   "2026-06-12",
			until:   "2026-06-10",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			v := Verifier{BaselineSince: tc.since, BaselineUntil: tc.until}
			gotSince, gotUntil, err := v.baselineWindow(afterSince, afterUntil)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("baselineWindow() error = nil, want error")
				}
				return
			}
			if err != nil {
				t.Fatalf("baselineWindow() error = %v", err)
			}
			if !gotSince.Equal(tc.wantSince) {
				t.Errorf("gotSince = %v, want %v", gotSince, tc.wantSince)
			}
			if !gotUntil.Equal(tc.wantUntil) {
				t.Errorf("gotUntil = %v, want %v", gotUntil, tc.wantUntil)
			}
		})
	}

	// End-to-end Verify with explicit BaselineSince and BaselineUntil.
	now := afterUntil
	var runs []ci.Run
	runs = appendRuns(runs, 20, 100, "base", time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), 14)
	runs = appendRuns(runs, 20, 200, "after", afterSince, 8)
	ad := &verifyFakeAdapter{repo: "o/r", runs: runs}
	v := Verifier{
		Source:         Source{Repo: "o/r", Since: "2026-06-15", Until: "2026-06-20", Adapter: ad},
		Now:            now,
		BaselineSince:  "2026-06-01",
		BaselineUntil:  "2026-06-10",
		ExpectedSaving: 5,
	}
	res, err := v.Verify(context.Background(), "o/r", "bz-0123456789ab", recommend.MinVerifyHeads)
	if err != nil {
		t.Fatalf("Verify() with explicit baseline window error = %v", err)
	}
	if !res.MeetsAcceptance || res.MeasuredSaving != 6 {
		t.Fatalf("Verify() = %+v, want MeetsAcceptance=true MeasuredSaving=6", res)
	}
}
