package main

import (
	"flag"
	"fmt"
	"io"

	"github.com/hivecommons/buzzsaw/internal/app"
	"github.com/hivecommons/buzzsaw/internal/diagnose"
)

func runFile(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("file", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var src app.Source
	sourceFlags(fs, &src)
	var diagOpts diagnose.Options
	selfHosted, allow := diagnoseFlags(fs, &diagOpts)
	rules := fs.String("rule", "", "comma-separated rule names or recommendation IDs to file (default: all)")
	dryRun := fs.Bool("dry-run", false, "check for existing issues and print what would be filed without writing")
	asJSON := fs.Bool("json", false, "emit JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := applyDiagnoseFlags(&diagOpts, *selfHosted, *allow); err != nil {
		fmt.Fprintf(stderr, "file: %v\n", err)
		return 2
	}
	if src.Repo == "" {
		fmt.Fprintln(stderr, "file: --repo is required")
		return 2
	}
	ctx, stop := signalContext()
	defer stop()
	results, err := app.File(ctx, src, now(), app.FileOptions{
		Diagnose: diagOpts,
		Rules:    split(*rules),
		DryRun:   *dryRun,
	})
	if err != nil {
		fmt.Fprintln(stderr, "file:", err)
		// A failed run may already have created or updated issues; print
		// them so the partial filing is visible.
		if len(results) > 0 {
			if *asJSON {
				if jerr := writeJSON(stdout, results); jerr != nil {
					fmt.Fprintln(stderr, "file:", jerr)
				}
			} else {
				app.WriteFileResults(stdout, src.Repo, results)
			}
		}
		return 1
	}
	if *asJSON {
		if err := writeJSON(stdout, results); err != nil {
			fmt.Fprintln(stderr, "file:", err)
			return 1
		}
		return 0
	}
	app.WriteFileResults(stdout, src.Repo, results)
	return 0
}
