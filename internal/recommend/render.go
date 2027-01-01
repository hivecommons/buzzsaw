package recommend

import (
	"fmt"
	"io"
	"text/tabwriter"
)

// ungroundedLabel marks a measured number taken over a window below the
// minimum heads: it is measured, but no verdict rests on it.
const ungroundedLabel = "measured, below min heads"

// WriteTable renders a human-readable verification of repo's recommendation
// against minHeads, the minimum heads each window needs for a verdict. A
// per-head number from a window below minHeads is labeled ungrounded rather
// than plain measured, matching the withheld verdict.
func (v Verification) WriteTable(w io.Writer, repo string, minHeads int) {
	fmt.Fprintf(w, "Buzzsaw verify: %s (%s)\n", repo, v.ID)
	afterThin := v.HeadsMeasured < minHeads
	// A thin measured baseline is the reason for insufficient data when the
	// after window is not thin; BaselineHeads is 0 for an explicit
	// --baseline, which is not gated.
	baseThin := v.InsufficientData && (!afterThin || (v.BaselineHeads > 0 && v.BaselineHeads < minHeads))
	label := func(thin bool) string {
		if thin {
			return ungroundedLabel
		}
		return "measured"
	}
	rows := [][2]string{{"heads measured", fmt.Sprintf("%d (min %d)", v.HeadsMeasured, minHeads)}}
	if v.BaselineHeads > 0 {
		rows = append(rows, [2]string{"baseline heads", fmt.Sprintf("%d", v.BaselineHeads)})
	}
	rows = append(rows,
		[2]string{"baseline", fmt.Sprintf("%.2f min/head (%s)", v.BaselinePerHead, label(baseThin))},
		[2]string{"after", fmt.Sprintf("%.2f min/head (%s)", v.AfterPerHead, label(afterThin))},
		[2]string{"saving", fmt.Sprintf("%.2f min/head (%s)", v.MeasuredSaving, label(afterThin || baseThin))},
	)
	for _, n := range v.Notes {
		rows = append(rows, [2]string{"note", n})
	}
	var verdict string
	switch {
	case v.InsufficientData && afterThin:
		verdict = fmt.Sprintf("insufficient data (%d < %d heads)", v.HeadsMeasured, minHeads)
	case v.InsufficientData:
		verdict = fmt.Sprintf("insufficient data (baseline window has %d < %d heads)", v.BaselineHeads, minHeads)
	case v.MeetsAcceptance:
		verdict = "pass"
	default:
		verdict = "fail"
	}
	rows = append(rows, [2]string{"acceptance", verdict})
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	for _, r := range rows {
		fmt.Fprintf(tw, "  %s:\t%s\n", r[0], r[1])
	}
	tw.Flush()
}
