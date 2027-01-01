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
	// DryRun is honored by the GitHub filer File builds when Filer is nil:
	// it reports what would be filed without writing. An injected Filer is
	// left alone and carries its own dry-run switch; FileResult.DryRun then
	// only echoes this option.
	DryRun bool
}

// File runs diagnose and files each matching recommendation as a deduplicated
// GitHub issue. The results of every recommendation filed before a failure
// are returned together with that failure, so issues already created on the
// forge stay visible to the caller.
func File(ctx context.Context, s Source, now time.Time, opts FileOptions) ([]FileResult, error) {
	d, err := Diagnose(ctx, s, now, opts.Diagnose)
	if err != nil {
		return nil, err
	}
	filer := opts.Filer
	if filer == nil {
		// The filer targets the source's API root on a GitHub-backed source
		// (--api-url, so filing works on GitHub Enterprise) and github.com
		// otherwise, and the token is resolved for that root, mirroring
		// capacityForge.
		apiURL := ""
		if s.githubBacked() {
			apiURL = s.forgeURL()
		}
		tok, err := ghactions.TokenForURL(apiURL)
		if err != nil {
			return nil, err
		}
		gf := recommend.NewGitHubFiler(apiURL, tok)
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
