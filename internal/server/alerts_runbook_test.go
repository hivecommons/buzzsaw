package server

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestAlertRunbookAnchorsResolve guards the runbook_url of every shipped
// alert: the file must exist and carry a heading whose GitHub anchor is the
// URL fragment, so a page never links to a missing runbook section.
func TestAlertRunbookAnchorsResolve(t *testing.T) {
	b, err := os.ReadFile("../../deploy/buzzsaw-alerts.yaml")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`runbook_url: \S+/blob/main/(runbooks/[a-z]+\.md)#(\S+)`)
	matches := re.FindAllStringSubmatch(string(b), -1)
	if len(matches) == 0 {
		t.Fatal("no runbook_url found in deploy/buzzsaw-alerts.yaml")
	}
	for _, m := range matches {
		doc, err := os.ReadFile("../../" + m[1])
		if err != nil {
			t.Errorf("runbook_url names %s: %v", m[1], err)
			continue
		}
		var found bool
		for _, line := range strings.Split(string(doc), "\n") {
			if h, ok := strings.CutPrefix(line, "## "); ok && strings.ToLower(strings.TrimSpace(h)) == m[2] {
				found = true
			}
		}
		if !found {
			t.Errorf("%s has no heading for anchor #%s", m[1], m[2])
		}
	}
}
