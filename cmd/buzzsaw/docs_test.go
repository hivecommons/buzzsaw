package main

import (
	"os"
	"strings"
	"testing"
)

// TestWatchEventNamesDocumented keeps the two watch event names in
// docs/event-log.md. They are declared here rather than in
// internal/mergeq/obs, so the obs golden test cannot see them.
func TestWatchEventNamesDocumented(t *testing.T) {
	doc, err := os.ReadFile("../../docs/event-log.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range []string{evRound, evAction} {
		if !strings.Contains(string(doc), "`"+ev+"`") {
			t.Errorf("docs/event-log.md does not document watch event %s", ev)
		}
	}
}
