package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/hivecommons/buzzsaw/internal/app"
	"github.com/hivecommons/buzzsaw/internal/recommend"
)

func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var src app.Source
	sourceFlags(fs, &src)
	id := fs.String("id", "", "recommendation ID to verify, for example bz-0123456789ab (required)")
	minHeads := fs.Int("min-heads", recommend.MinVerifyHeads, "minimum heads required in the after and baseline windows before reporting a verdict")
	baseline := fs.Float64("baseline", 0, "baseline minutes per head (measured); 0 measures a baseline window as long as the after window, ending at --since")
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
	res.WriteTable(stdout, src.Repo, *minHeads)
	return 0
}
