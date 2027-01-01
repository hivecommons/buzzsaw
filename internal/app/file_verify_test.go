package app

import (
	"context"
	"fmt"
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

func makeTimedRun(id int64, sha string, at time.Time, mins float64, cancelled bool) ci.Run {
	concl := ci.ConclusionSuccess
	if cancelled {
		concl = ci.ConclusionCancelled
	}
	end := at.Add(time.Duration(mins * float64(time.Minute)))
	return ci.Run{
		ID:         id,
		Workflow:   "ci",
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

func TestFileFiltersAndFilesRecommendations(t *testing.T) {
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, time.UTC)
	var runs []ci.Run
	for i := 0; i < 6; i++ {
		at := now.Add(-time.Duration(i+1) * time.Hour)
		runs = append(runs, makeTimedRun(int64(i+1), fmt.Sprintf("sha-%d", i), at, 10, true))
	}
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
		runs = append(runs, makeTimedRun(idBase+int64(i), fmt.Sprintf("%s-%d", prefix, i), at, mins, false))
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
