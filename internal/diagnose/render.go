package diagnose

import (
	"fmt"
	"io"

	"github.com/hivecommons/buzzsaw/internal/recommend"
)

// WriteTable renders a human-readable diagnosis.
func (d Diagnosis) WriteTable(w io.Writer) {
	fmt.Fprintf(w, "Buzzsaw diagnose: %s (%s), %d heads, %.1f runner min per head\n\nTop minute sinks:\n", d.Repo, d.Backend, d.Heads, d.MinutesPerHead)
	for _, s := range d.Sinks {
		fmt.Fprintf(w, "  %5.1f min/head  %5.1f%%  [%s] %s\n", s.MinutesPerHead, s.Share*100, s.Kind, s.Name)
	}
	d.writeCache(w)
	if len(d.Recommendations) == 0 {
		fmt.Fprintln(w, "\nNo recommendations: no rule fired on this window.")
		return
	}
	fmt.Fprintf(w, "\nRecommendations (%d), by estimated minutes saved per head:\n", len(d.Recommendations))
	for i, r := range d.Recommendations {
		fmt.Fprintf(w, "\n%d. %s  [%s, size %s]\n   id %s | saves %.2f min/head (%s)", i+1, r.Title, r.Rule, r.Size, r.ID, r.EstMinutesSaved.Value, r.EstMinutesSaved.Label)
		if r.EstWallSaved != nil {
			fmt.Fprintf(w, " | wall %.2f min/head (%s)", r.EstWallSaved.Value, r.EstWallSaved.Label)
		}
		fmt.Fprintf(w, "\n   %s\n   safety replay: %s (%d PRs checked, %d affected)\n", r.Evidence.Summary, r.SafetyCheck.Replay.Status, r.SafetyCheck.Replay.PRsChecked, r.SafetyCheck.Replay.PRsAffected)
	}
}

func (d Diagnosis) writeCache(w io.Writer) {
	c := d.Cache
	if c == nil {
		return
	}
	fmt.Fprintf(w, "\nActions cache (%s): %.1f GB in %d caches, %.0f%% of the included %.0f GB cap, eviction risk %s", c.Label, c.ActiveGB, c.ActiveCount, c.CapPct*100, c.IncludedCapGB, c.EvictionRisk)
	if c.OverageGB > 0 {
		fmt.Fprintf(w, ", %.1f GB over cap (%s %.2f USD/month if paid)", c.OverageGB, c.EstOverageUSDMonth.Label, c.EstOverageUSDMonth.Value)
	}
	fmt.Fprintln(w)
	if c.Note != "" {
		fmt.Fprintf(w, "  note: %s\n", c.Note)
	}
	if len(c.TopKeys) > 0 {
		fmt.Fprintln(w, "  largest keys:")
		for _, k := range c.TopKeys {
			reuse := "never restored after save"
			if k.Reused {
				reuse = "restored after save"
			}
			fmt.Fprintf(w, "    %6.2f GB  %-20s %s (%s, last access %.0f d ago)\n", k.SizeGB, k.Ref, k.Key, reuse, k.AgeDays)
		}
	}
	if len(c.DuplicateFamilies) > 0 {
		fmt.Fprintln(w, "  key families with copies or ORAS candidates:")
		for _, f := range c.DuplicateFamilies {
			flag := ""
			if f.ORASCandidate {
				flag = "  [ORAS candidate]"
			}
			fmt.Fprintf(w, "    %6.2f GB dup  %d copies on %d refs  %s%s\n", f.DuplicateGB, f.Count, f.Refs, f.Family, flag)
		}
	}
}

// Issues renders each recommendation as an issue. Nothing is created.
func (d Diagnosis) Issues() []recommend.Issue {
	out := make([]recommend.Issue, 0, len(d.Recommendations))
	for _, r := range d.Recommendations {
		out = append(out, recommend.ToIssue(r))
	}
	return out
}

// WriteIssues prints issues as markdown separated by rules.
func WriteIssues(w io.Writer, issues []recommend.Issue) {
	for i, is := range issues {
		if i > 0 {
			fmt.Fprint(w, "\n=====\n\n")
		}
		fmt.Fprintf(w, "Title: %s\nLabels: %v\n\n%s", is.Title, is.Labels, is.Body)
	}
	if len(issues) == 0 {
		fmt.Fprintln(w, "No recommendations to render.")
	}
}
