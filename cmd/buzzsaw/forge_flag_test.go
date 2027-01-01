package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestForgeFlagListsOnlyHonoredForges pins that unstick and loop advertise
// only the forges they can run on, and reject the others as a usage error
// naming the command, before any other flag is looked at.
func TestForgeFlagListsOnlyHonoredForges(t *testing.T) {
	for name, run := range map[string]func([]string, io.Writer, io.Writer) int{"unstick": runUnstick, "loop": runLoop} {
		var help strings.Builder
		run([]string{"-h"}, io.Discard, &help)
		if !strings.Contains(help.String(), "git host: github (default), forgejo") {
			t.Errorf("%s help must list github and forgejo as the only git hosts:\n%s", name, help.String())
		}
		for forge, want := range map[string]string{
			// Gitea shares the v1 API but is not enabled yet: it follows the
			// same adapter pattern once the interface has proved out on
			// Forgejo, so the rejection must name it as known but unserved.
			"gitea":     "--forge gitea is not supported by " + name + " yet (supported: github, forgejo)",
			"gitlab":    "--forge gitlab is not supported by " + name + " yet (supported: github, forgejo)",
			"bitbucket": `unknown --forge "bitbucket" (want one of github, forgejo)`,
		} {
			var stderr strings.Builder
			if code := run([]string{"--forge", forge}, io.Discard, &stderr); code != 2 {
				t.Errorf("%s --forge %s: exit %d, want 2", name, forge, code)
			}
			if !strings.Contains(stderr.String(), want) {
				t.Errorf("%s --forge %s: stderr %q, want %q", name, forge, stderr.String(), want)
			}
		}
	}
}

// TestUnstickRunsOnForgejo wires the CLI's --forge forgejo path against a
// fake v1 API: the run must classify through the Forgejo adapter, not stop
// at the adapter choice, and the report must name the forge.
func TestUnstickRunsOnForgejo(t *testing.T) {
	t.Setenv("FORGEJO_TOKEN", "tok")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/repos/o/r/branches/main":
			io.WriteString(w, `{"commit":{"id":"baseref"}}`)
		case r.URL.Path == "/repos/o/r/pulls":
			io.WriteString(w, `[{"number":1,"title":"Fix","html_url":"https://h/o/r/pulls/1",`+
				`"updated_at":"2026-12-01T00:00:00Z","user":{"login":"dev"},"labels":[],`+
				`"head":{"sha":"head1","repo":{"full_name":"o/r"}},"base":{"ref":"main","repo":{"full_name":"o/r"}}}]`)
		case r.URL.Path == "/repos/o/r/pulls/1":
			io.WriteString(w, `{"number":1,"title":"Fix","head":{"sha":"head1","repo":{"full_name":"o/r"}},"base":{"ref":"main","repo":{"full_name":"o/r"}},"mergeable":true}`)
		case strings.HasSuffix(r.URL.Path, "/status"):
			io.WriteString(w, `{"statuses":[{"context":"ci","status":"success"}]}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	stdout, stderr := newSyncBuffer(), newSyncBuffer()
	code := runUnstick([]string{"--forge", "forgejo", "--repo", "o/r", "--api-url", srv.URL, "--no-cache"}, stdout, stderr)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	for _, want := range []string{`"forge": "forgejo"`, `"class": "merge-ready"`} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("output is missing %q:\n%s", want, stdout.String())
		}
	}
}
