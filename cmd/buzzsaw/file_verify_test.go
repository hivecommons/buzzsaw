package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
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
