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
	if d.Artifacts != nil {
		d.Artifacts.writeTable(w)
	}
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

// writeTable renders the artifact storage section.
func (r *ArtifactReport) writeTable(w io.Writer) {
	fmt.Fprintf(w, "\nArtifacts (%s): %d uploaded, %.2f GB, %d expired; storage about $%.2f/month (%s); %.2f uploads/head (%s), %.2f per merged PR (%s)\n", r.Label, r.Count, r.GB, r.Expired, r.EstMonthlyCostUSD.Value, r.EstMonthlyCostUSD.Label, r.UploadsPerHead, r.Label, r.UploadsPerMergedPR.Value, r.UploadsPerMergedPR.Label)
	if r.Truncated {
		fmt.Fprintln(w, "  truncated: the artifact list stopped at the API ceiling before the start of the window; counts, GB and cost are lower bounds")
	}
	if len(r.RetentionDays) > 0 {
		fmt.Fprint(w, "  retention:")
		for _, b := range r.RetentionDays {
			fmt.Fprintf(w, " %dd x%d (%.2f GB)", b.Days, b.Count, b.GB)
		}
		fmt.Fprintln(w)
	}
	for _, s := range append(append([]ArtifactSink{}, r.ByWorkflow...), r.ByName...) {
		note := ""
		if s.Allowlisted {
			note = "  (allowlisted)"
		}
		fmt.Fprintf(w, "  %7.2f GB  %6d artifacts  retention p50 %3.0fd max %3.0fd  [%s] %s%s\n", s.GB, s.Count, s.RetentionDaysP50, s.RetentionDaysMax, s.Kind, s.Name, note)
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
