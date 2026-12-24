package unstick

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const prRulesYAML = `version: 1
pr_rules:
  - {id: fork, match: {fork: true}, class: needs-human, action: skip, reason: "fork PR"}
  - {id: bot-dirty, match: {bot: true, mergeable_state: [dirty]}, class: conflict, action: comment, reason: "bot conflict"}
  - {id: draft, match: {draft: true}, class: pending, action: skip, reason: "draft"}
  - {id: label, match: {labels_any: [Hold]}, class: needs-human, action: skip, reason: "held"}
  - {id: author, match: {author_regex: "^dependabot"}, class: pending, action: skip, reason: "dependabot"}
  - {id: docs-only, match: {files_any: ["docs/**", "**/*.md"]}, class: needs-human, action: skip, reason: "docs touched"}
`

func mustRules(t *testing.T) *Rules {
	t.Helper()
	r, err := ParseRules([]byte(prRulesYAML))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestMatchPR(t *testing.T) {
	r := mustRules(t)
	cases := []struct {
		name string
		pr   PR
		rule string
	}{
		{"fork", PR{Number: 1, Fork: true}, "fork"},
		{"bot dirty", PR{Number: 2, Bot: true, MergeableState: "dirty"}, "bot-dirty"},
		{"bot with unknown mergeable state skips the state rule", PR{Number: 3, Bot: true}, ""},
		{"bot clean does not match the dirty rule", PR{Number: 4, Bot: true, MergeableState: "clean"}, ""},
		{"draft", PR{Number: 5, Draft: true}, "draft"},
		{"label is case insensitive", PR{Number: 6, Labels: []string{"hold"}}, "label"},
		{"author regex", PR{Number: 7, Author: "dependabot[bot]"}, "author"},
		{"nothing matches", PR{Number: 8, Author: "alice"}, ""},
		// Several rules can match at once; the earliest one in pr_rules must
		// win, so reordering the rules changes the recommendation.
		{"fork wins over draft", PR{Number: 9, Fork: true, Draft: true}, "fork"},
		{"bot-dirty wins over draft", PR{Number: 10, Bot: true, MergeableState: "dirty", Draft: true}, "bot-dirty"},
	}
	for _, c := range cases {
		rec, ok := r.MatchPR(Input{PR: c.pr})
		if (c.rule != "") != ok {
			t.Errorf("%s: matched=%v want %v", c.name, ok, c.rule != "")
			continue
		}
		if ok && rec.Evidence.Rule != c.rule {
			t.Errorf("%s: rule %q want %q", c.name, rec.Evidence.Rule, c.rule)
		}
		if ok && rec.PR != c.pr.Number {
			t.Errorf("%s: PR %d want %d", c.name, rec.PR, c.pr.Number)
		}
	}
}

func TestMatchFiles(t *testing.T) {
	r := mustRules(t)
	pr := PR{Number: 9}
	t.Run("no file loader", func(t *testing.T) {
		if _, ok := r.matchFiles(Input{PR: pr}); ok {
			t.Error("matched without a Files func")
		}
	})
	t.Run("loader error is reported, not fatal", func(t *testing.T) {
		rec, ok := r.matchFiles(Input{PR: pr, Files: func() ([]string, error) { return nil, errors.New("boom") }})
		if !ok || rec.Class != ClassUnknown || rec.RecommendedAction != ActSkip {
			t.Fatalf("got %+v ok=%v", rec, ok)
		}
	})
	t.Run("file hit records the file", func(t *testing.T) {
		calls := 0
		rec, ok := r.matchFiles(Input{PR: pr, Files: func() ([]string, error) {
			calls++
			return []string{"main.go", "pkg/readme.md"}, nil
		}})
		if !ok || rec.Evidence.Rule != "docs-only" {
			t.Fatalf("got %+v ok=%v", rec, ok)
		}
		wantNotes := []string{"matched file pkg/readme.md"}
		if !slices.Equal(rec.Evidence.Notes, wantNotes) {
			t.Errorf("notes %v, want %v", rec.Evidence.Notes, wantNotes)
		}
		if calls != 1 {
			t.Errorf("Files called %d times, want 1", calls)
		}
	})
	t.Run("no file hit", func(t *testing.T) {
		_, ok := r.matchFiles(Input{PR: pr, Files: func() ([]string, error) { return []string{"main.go"}, nil }})
		if ok {
			t.Error("matched unrelated files")
		}
	})
}

func TestGlobAny(t *testing.T) {
	assertGlob := func(globs []string, file string, want bool) {
		t.Helper()
		if got := globAny(globs, file); got != want {
			t.Errorf("globAny(%v, %q) = %v, want %v", globs, file, got, want)
		}
	}
	assertGlob([]string{"**/*.md"}, "a/b/c/readme.md", true)
	assertGlob([]string{"**/*.md"}, "readme.md", true)
	assertGlob([]string{"**/*.md"}, "readme.go", false)
	assertGlob([]string{"docs/*"}, "docs/a.txt", true)
	assertGlob([]string{"docs/*"}, "docs/sub/a.txt", false)
	assertGlob([]string{"*.yaml"}, "deploy/x.yaml", true)
	assertGlob([]string{"deploy/*.yaml"}, "other/x.yaml", false)
	assertGlob(nil, "a", false)
}

func TestOwnershipAcknowledged(t *testing.T) {
	if !(OwnershipRules{}).Acknowledged("") {
		t.Error("no governor must need no acknowledgement")
	}
	o := OwnershipRules{Governor: "hive"}
	if !o.External() || o.Acknowledged("") || o.Acknowledged("other") || !o.Acknowledged("hive") {
		t.Error("an external governor must be acknowledged by name")
	}
}

func TestResolveAndAllowed(t *testing.T) {
	if r, err := Resolve("", ""); err != nil || r == nil {
		t.Fatalf("default profile: %v", err)
	}
	if _, err := Resolve("no-such-profile", ""); err == nil {
		t.Error("unknown profile accepted")
	}
	for _, bad := range []string{"../x", "a.b", `a\b`} {
		if _, err := LoadProfile(bad); err == nil {
			t.Errorf("profile name %q accepted", bad)
		}
	}
	p := filepath.Join(t.TempDir(), "rules.yaml")
	if err := os.WriteFile(p, []byte("version: 1\napply: {allowed_actions: [comment]}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r, err := Resolve("ignored-when-path-set", p)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Allowed(ActComment) || r.Allowed(ActMerge) {
		t.Error("allowlist not honoured")
	}
	if _, err := LoadRulesFile(filepath.Join(t.TempDir(), "missing.yaml")); err == nil {
		t.Error("missing file accepted")
	}
}
