package main

import (
	"io"
	"strings"
	"testing"
)

// forgeFlagCommands pairs each command whose --forge flag derives from the
// capability registry with its entry point.
var forgeFlagCommands = []struct {
	name string
	run  func(args []string, stdout, stderr io.Writer) int
}{
	{"unstick", runUnstick},
	{"loop", runLoop},
}

// TestUnstickLoopForgeFlagValidation pins the honest --forge flag surface
// the capability registry gives unstick and loop: a forge the command
// cannot serve is rejected at flag validation with the gap named, instead
// of passing flag parsing on the queue's wider list and failing later at
// the adapter switch.
func TestUnstickLoopForgeFlagValidation(t *testing.T) {
	for _, cmd := range forgeFlagCommands {
		for _, tt := range []struct {
			name    string
			args    []string
			wantErr string
		}{
			{"queue-only forge", []string{"--repo", "o/r", "--forge", "gitlab"},
				"--forge gitlab is not supported by " + cmd.name + " yet (supported: github); the merge queue supports it"},
			{"unknown forge", []string{"--repo", "o/r", "--forge", "sourcehut"},
				`unknown --forge "sourcehut" (want one of github, forgejo, gitea, gitlab)`},
		} {
			var out, errOut strings.Builder
			code := cmd.run(tt.args, &out, &errOut)
			if code != 2 || out.String() != "" {
				t.Fatalf("%s %s: code %d, stdout %q, want code 2 and no stdout (stderr: %s)",
					cmd.name, tt.name, code, out.String(), errOut.String())
			}
			if !strings.Contains(errOut.String(), tt.wantErr) {
				t.Fatalf("%s %s: stderr %q, want it to contain %q", cmd.name, tt.name, errOut.String(), tt.wantErr)
			}
		}
	}
}

// TestUnstickLoopForgeHelpListsServedForges pins the help text itself: it
// derives from the same registry as the validation, so it names only the
// host the command honors and never the queue-only forges.
func TestUnstickLoopForgeHelpListsServedForges(t *testing.T) {
	for _, cmd := range forgeFlagCommands {
		var out, errOut strings.Builder
		cmd.run([]string{"-h"}, &out, &errOut)
		if !strings.Contains(errOut.String(), "git host: github") {
			t.Fatalf("%s help does not list the served forge: %s", cmd.name, errOut.String())
		}
		for _, queueOnly := range []string{"forgejo", "gitea", "gitlab"} {
			if strings.Contains(errOut.String(), queueOnly) {
				t.Fatalf("%s help advertises %s, a forge the command rejects: %s", cmd.name, queueOnly, errOut.String())
			}
		}
	}
}
