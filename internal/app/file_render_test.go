package app

import (
	"bytes"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/testutil"
)

func TestWriteFileResultsGolden(t *testing.T) {
	tests := []struct {
		golden  string
		results []FileResult
	}{
		{"file_empty.golden", nil},
		{"file_results.golden", []FileResult{
			{ID: "bz-0123456789ab", Rule: "docs-only-skip", Title: "[buzzsaw] Skip CI on docs-only changes", URL: "https://example.test/o/r/issues/1", Created: true},
			{ID: "bz-123456789abc", Rule: "cancelled-waste", Title: "[buzzsaw] Cancel superseded runs", URL: "https://example.test/o/r/issues/2"},
			{ID: "bz-23456789abcd", Rule: "cache-deps", Title: "[buzzsaw] Cache dependencies", DryRun: true, Created: true},
			{ID: "bz-3456789abcde", Rule: "path-filters", Title: "[buzzsaw] Add path filters", URL: "https://example.test/o/r/issues/3", DryRun: true},
		}},
	}
	for _, tc := range tests {
		t.Run(tc.golden, func(t *testing.T) {
			var buf bytes.Buffer
			WriteFileResults(&buf, "o/r", tc.results)
			testutil.Golden(t, tc.golden, buf.String())
		})
	}
}
