package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/app"
	"github.com/hivecommons/buzzsaw/internal/recommend"
)

type flagErrCase struct {
	name    string
	args    []string
	wantErr string
}

func assertFlagErrors(t *testing.T, fn func([]string, io.Writer, io.Writer) int, tests []flagErrCase) {
	t.Helper()
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errBuf bytes.Buffer
			code := fn(tc.args, &out, &errBuf)
			if code != 2 {
				t.Errorf("code = %d, want 2 (stderr=%q)", code, errBuf.String())
			}
			if !strings.Contains(errBuf.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want %q", errBuf.String(), tc.wantErr)
			}
		})
	}
}

func TestRunFileFlags(t *testing.T) {
	assertFlagErrors(t, runFile, []flagErrCase{
		{"missing repo", nil, "--repo is required"},
		{"negative job cap", []string{"--repo", "o/r", "--job-cap", "-1"}, "invalid --job-cap"},
	})
}

func TestRunVerifyFlags(t *testing.T) {
	assertFlagErrors(t, runVerify, []flagErrCase{
		{"missing repo", []string{"--id", "bz-1234567890ab"}, "--repo is required"},
		{"missing id", []string{"--repo", "o/r"}, "--id is required"},
		{"invalid min-heads", []string{"--repo", "o/r", "--id", "bz-1234567890ab", "--min-heads", "0"}, "invalid --min-heads"},
	})
}

func TestWriteFileResults(t *testing.T) {
	var empty bytes.Buffer
	writeFileResults(&empty, "o/r", nil)
	if !strings.Contains(empty.String(), "no recommendations matched") {
		t.Errorf("empty output = %q", empty.String())
	}

	var buf bytes.Buffer
	writeFileResults(&buf, "o/r", []app.FileResult{
		{ID: "bz-1", Rule: "docs-only-skip", Title: "[buzzsaw] Skip docs", URL: "https://example.test/1", Created: true},
		{ID: "bz-2", Rule: "cancelled-waste", Title: "[buzzsaw] Cancel", DryRun: true, Created: true},
	})
	got := buf.String()
	for _, want := range []string{"created", "would create", "bz-1", "bz-2", "https://example.test/1"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}

func TestWriteVerifyResult(t *testing.T) {
	tests := []struct {
		name string
		v    recommend.Verification
		want string
	}{
		{"pass", recommend.Verification{ID: "bz-1", HeadsMeasured: 22, BaselinePerHead: 10, AfterPerHead: 7, MeasuredSaving: 3, MeetsAcceptance: true}, "pass"},
		{"fail", recommend.Verification{ID: "bz-1", HeadsMeasured: 22, BaselinePerHead: 10, AfterPerHead: 9.5, MeasuredSaving: 0.5, MeetsAcceptance: false}, "fail"},
		{"insufficient", recommend.Verification{ID: "bz-1", HeadsMeasured: 5, InsufficientData: true}, "insufficient data (5 < 20 heads)"},
		{"insufficient baseline window", recommend.Verification{ID: "bz-1", HeadsMeasured: 25, BaselineHeads: 4, InsufficientData: true}, "insufficient data (baseline window has 4 < 20 heads)"},
		{"notes are printed", recommend.Verification{ID: "bz-1", HeadsMeasured: 25, MeetsAcceptance: true, Notes: []string{"issue lookup failed: rate limited"}}, "note:            issue lookup failed: rate limited"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			writeVerifyResult(&buf, "o/r", recommend.MinVerifyHeads, tc.v)
			if !strings.Contains(buf.String(), tc.want) {
				t.Errorf("output = %q, want %q", buf.String(), tc.want)
			}
			if !strings.Contains(buf.String(), "(measured)") {
				t.Errorf("output missing (measured) label:\n%s", buf.String())
			}
		})
	}
}
