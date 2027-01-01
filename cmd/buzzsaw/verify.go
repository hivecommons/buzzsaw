package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/hivecommons/buzzsaw/internal/app"
	"github.com/hivecommons/buzzsaw/internal/measure"
	"github.com/hivecommons/buzzsaw/internal/recommend"
)

func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var src app.Source
	sourceFlags(fs, &src)
	fs.IntVar(&src.MinSamples, "min-samples", measure.DefaultMinSamples, "minimum merged changes with full job timestamps before the per change CI wait/run split is reported")
	id := fs.String("id", "", "recommendation ID to verify, for example bz-0123456789ab (required)")
	minHeads := fs.Int("min-heads", recommend.MinVerifyHeads, "minimum post-merge heads required before reporting a verdict")
	baseline := fs.Float64("baseline", 0, "baseline minutes per head (measured); 0 measures the baseline window before --since")
	baselineSince := fs.String("baseline-since", "", "baseline window start, YYYY-MM-DD or RFC3339")
	baselineUntil := fs.String("baseline-until", "", "baseline window end, YYYY-MM-DD or RFC3339 (default: --since)")
	expectedSaving := fs.Float64("expected-saving", 0, "minimum minutes saved per head to meet acceptance (default: issue estimate or >0)")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if src.Repo == "" {
		fmt.Fprintln(stderr, "verify: --repo is required")
		return 2
	}
	if *id == "" {
		fmt.Fprintln(stderr, "verify: --id is required")
		return 2
	}
	if *minHeads <= 0 {
		fmt.Fprintf(stderr, "verify: invalid --min-heads %d\n", *minHeads)
		return 2
	}
	ctx, stop := signalContext()
	defer stop()
	v := &app.Verifier{
		Source:         src,
		Now:            now(),
		Baseline:       *baseline,
		BaselineSince:  *baselineSince,
		BaselineUntil:  *baselineUntil,
		ExpectedSaving: *expectedSaving,
	}
	res, err := v.Verify(ctx, src.Repo, *id, *minHeads)
	if err != nil {
		fmt.Fprintln(stderr, "verify:", err)
		return 1
	}
	if *asJSON {
		if err := writeJSON(stdout, res); err != nil {
			fmt.Fprintln(stderr, "verify:", err)
			return 1
		}
		return 0
	}
	writeVerifyResult(stdout, src.Repo, *minHeads, res)
	return 0
}

func writeVerifyResult(w io.Writer, repo string, minHeads int, v recommend.Verification) {
	fmt.Fprintf(w, "Buzzsaw verify: %s (%s)\n", repo, v.ID)
	fmt.Fprintf(w, "  heads measured:  %d (min %d)\n", v.HeadsMeasured, minHeads)
	fmt.Fprintf(w, "  baseline:        %.2f min/head (measured)\n", v.BaselinePerHead)
	fmt.Fprintf(w, "  after:           %.2f min/head (measured)\n", v.AfterPerHead)
	fmt.Fprintf(w, "  saving:          %.2f min/head (measured)\n", v.MeasuredSaving)
	switch {
	case v.InsufficientData:
		fmt.Fprintf(w, "  acceptance:      insufficient data (%d < %d heads)\n", v.HeadsMeasured, minHeads)
	case v.MeetsAcceptance:
		fmt.Fprintln(w, "  acceptance:      pass")
	default:
		fmt.Fprintln(w, "  acceptance:      fail")
	}
}
