package app

import (
	"fmt"
	"io"
	"text/tabwriter"
)

// WriteFileResults renders a human-readable summary of a File run for repo.
func WriteFileResults(w io.Writer, repo string, results []FileResult) {
	if len(results) == 0 {
		fmt.Fprintf(w, "Buzzsaw file: %s: no recommendations matched.\n", repo)
		return
	}
	fmt.Fprintf(w, "Buzzsaw file: %s (%d recommendations):\n", repo, len(results))
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	for _, r := range results {
		fmt.Fprintf(tw, "  %s\t%s\t[%s] %s", r.action(), r.ID, r.Rule, r.Title)
		if r.URL != "" {
			fmt.Fprintf(tw, " (%s)", r.URL)
		}
		fmt.Fprintln(tw)
	}
	tw.Flush()
}

// action names what filing did, or would do on a dry run, to the issue.
func (r FileResult) action() string {
	switch {
	case r.DryRun && r.Created:
		return "would create"
	case r.DryRun:
		return "would update"
	case r.Created:
		return "created"
	default:
		return "updated"
	}
}
