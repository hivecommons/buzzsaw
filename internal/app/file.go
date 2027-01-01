package app

import (
	"context"
	"slices"
	"time"

	"github.com/hivecommons/buzzsaw/internal/diagnose"
	"github.com/hivecommons/buzzsaw/internal/ghactions"
	"github.com/hivecommons/buzzsaw/internal/recommend"
)

// FileResult records the outcome of filing one recommendation.
type FileResult struct {
	ID      string `json:"id"`
	Rule    string `json:"rule"`
	Title   string `json:"title"`
	URL     string `json:"url,omitempty"`
	Created bool   `json:"created"`
	DryRun  bool   `json:"dry_run,omitempty"`
}

// FileOptions tune File.
type FileOptions struct {
	Diagnose diagnose.Options
	Filer    recommend.Filer
	Rules    []string
	DryRun   bool
}

// File runs diagnose and files each matching recommendation as a deduplicated
// GitHub issue.
func File(ctx context.Context, s Source, now time.Time, opts FileOptions) ([]FileResult, error) {
	d, err := Diagnose(ctx, s, now, opts.Diagnose)
	if err != nil {
		return nil, err
	}
	filer := opts.Filer
	if filer == nil {
		tok, err := ghactions.Token()
		if err != nil {
			return nil, err
		}
		gf := recommend.NewGitHubFiler(s.forgeURL(), tok)
		gf.Budget = ghactions.DefaultBudget
		gf.DryRun = opts.DryRun
		filer = gf
	}
	var results []FileResult
	for _, r := range d.Recommendations {
		if len(opts.Rules) > 0 && !slices.Contains(opts.Rules, r.Rule) && !slices.Contains(opts.Rules, r.ID) {
			continue
		}
		is := recommend.ToIssue(r)
		u, created, err := filer.File(ctx, s.Repo, is)
		if err != nil {
			return results, err
		}
		results = append(results, FileResult{
			ID:      r.ID,
			Rule:    r.Rule,
			Title:   is.Title,
			URL:     u,
			Created: created,
			DryRun:  opts.DryRun,
		})
	}
	return results, nil
}
