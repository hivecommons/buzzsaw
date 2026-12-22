// Command relnotes assembles changelog.d fragments into docs release notes.
//
// The default mode folds every fragment under changelog.d into
// docs/release-notes-<version>.md and deletes the consumed fragments, so a
// fragment exists only between the PR that adds it and the release that
// consumes it. -check validates fragment names and bodies without changing
// anything. -drift fails when a fragment already existed at the latest v*
// tag, which means a release was cut without consuming it.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	fragmentDirDefault = "changelog.d"
	notesDirDefault    = "docs"
	notesPrefix        = "release-notes-"
)

// categoryOrder is the section order of the assembled notes.
var categoryOrder = []string{"added", "changed", "fixed"}

// categoryTitle maps a fragment category to its notes heading.
var categoryTitle = map[string]string{
	"added":   "Added",
	"changed": "Changed",
	"fixed":   "Fixed",
}

// fragmentName matches added-queue-rate-budget.md style file names.
var fragmentName = regexp.MustCompile(`^(added|changed|fixed)-([a-z0-9]+(?:-[a-z0-9]+)*)\.md$`)

// versionRE accepts v0.5 and v0.5.0 style versions.
var versionRE = regexp.MustCompile(`^v[0-9]+\.[0-9]+(\.[0-9]+)?$`)

type fragment struct {
	name     string // file name, for example added-queue-rate-budget.md
	category string
	body     string
}

func main() {
	var (
		version  = flag.String("version", "", "release version of the assembled notes, for example v0.5.0 (assemble mode)")
		fragDir  = flag.String("fragments", fragmentDirDefault, "changelog fragment directory")
		notesDir = flag.String("notes-dir", notesDirDefault, "directory that receives the assembled notes file")
		check    = flag.Bool("check", false, "validate fragment names, categories and bodies only")
		drift    = flag.Bool("drift", false, "fail when fragments survive the latest v* tag, meaning a release never consumed them")
		dryRun   = flag.Bool("dry-run", false, "print the assembly plan without writing or deleting anything")
	)
	flag.Parse()

	var err error
	if *check {
		err = runCheck(*fragDir)
	}
	if err == nil && *drift {
		err = runDrift(*fragDir)
	}
	if err == nil && !*check && !*drift {
		err = runAssemble(*version, *fragDir, *notesDir, *dryRun)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "relnotes:", err)
		os.Exit(1)
	}
}

// runCheck loads and validates every fragment, reporting all problems at once.
func runCheck(dir string) error {
	_, err := loadFragments(dir)
	return err
}

// runAssemble folds the fragments into the notes file and deletes them.
func runAssemble(version, fragDir, notesDir string, dryRun bool) error {
	if !versionRE.MatchString(version) {
		return fmt.Errorf("-version must look like v0.5.0, got %q", version)
	}
	frags, err := loadFragments(fragDir)
	if err != nil {
		return err
	}
	if len(frags) == 0 {
		return fmt.Errorf("no changelog fragments under %s, nothing to assemble", fragDir)
	}
	notesPath := filepath.Join(notesDir, notesPrefix+notesVersion(version)+".md")
	if dryRun {
		fmt.Printf("would assemble %d fragments into %s and delete them\n", len(frags), notesPath)
		for _, f := range frags {
			fmt.Println("  ", f.name)
		}
		return nil
	}
	existing, err := os.ReadFile(notesPath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	notes := string(existing)
	if notes == "" {
		notes = renderNotes(version, frags)
	} else {
		notes, err = mergeNotes(notes, version, frags)
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(notesDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(notesPath, []byte(notes), 0o644); err != nil {
		return err
	}
	for _, f := range frags {
		if err := os.Remove(filepath.Join(fragDir, f.name)); err != nil {
			return err
		}
	}
	fmt.Printf("assembled %d fragments into %s and deleted the consumed fragments\n", len(frags), notesPath)
	return nil
}

// runDrift fails when a fragment file already existed in the tree of the
// latest v* tag, because assembling a release deletes every fragment: a
// fragment present at a tag survived that release unconsumed.
func runDrift(dir string) error {
	if _, err := os.Stat(dir); err != nil {
		return err
	}
	// Every git command runs inside the fragment directory, so the tool
	// works from anywhere inside the repository that owns it.
	gitDir := func(args ...string) *exec.Cmd {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		return cmd
	}
	out, err := gitDir("rev-parse", "--show-toplevel").Output()
	if err != nil {
		return fmt.Errorf("locate repository root: %w", err)
	}
	root := strings.TrimSpace(string(out))
	tagsOut, err := gitDir("tag", "-l", "v*", "--sort=-v:refname").Output()
	if err != nil {
		return fmt.Errorf("list tags: %w", err)
	}
	tags := strings.Fields(string(tagsOut))
	if len(tags) == 0 {
		return nil // no release yet, nothing to compare against
	}
	latest := tags[0]
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	relDir, err := filepath.Rel(root, absDir)
	if err != nil || strings.HasPrefix(relDir, "..") {
		return fmt.Errorf("fragment directory %s is outside the repository at %s", dir, root)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var stale []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		ref := latest + ":" + filepath.ToSlash(filepath.Join(relDir, e.Name()))
		if err := gitDir("cat-file", "-e", ref).Run(); err == nil {
			stale = append(stale, e.Name())
		}
	}
	if len(stale) == 0 {
		return nil
	}
	sort.Strings(stale)
	return fmt.Errorf("%d fragments existed at tag %s and were never consumed by a release: %s; run 'make release-notes VERSION=<next>' to assemble and delete them",
		len(stale), latest, strings.Join(stale, ", "))
}

// loadFragments reads dir and validates every .md file in it as a fragment.
// It reports every problem, not just the first, so a check run is useful.
func loadFragments(dir string) ([]fragment, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("fragment directory %s does not exist", dir)
		}
		return nil, err
	}
	var (
		frags    []fragment
		problems []string
	)
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			problems = append(problems, fmt.Sprintf("%s: not a .md fragment file", e.Name()))
			continue
		}
		match := fragmentName.FindStringSubmatch(e.Name())
		if match == nil {
			problems = append(problems, fmt.Sprintf("%s: name must be <category>-<slug>.md with category added, changed or fixed and a lowercase slug", e.Name()))
			continue
		}
		body, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", e.Name(), err))
			continue
		}
		if strings.TrimSpace(string(body)) == "" {
			problems = append(problems, fmt.Sprintf("%s: body is empty", e.Name()))
			continue
		}
		frags = append(frags, fragment{name: e.Name(), category: match[1], body: string(body)})
	}
	if len(problems) > 0 {
		return frags, fmt.Errorf("invalid fragments:\n  %s", strings.Join(problems, "\n  "))
	}
	sort.Slice(frags, func(i, j int) bool { return frags[i].name < frags[j].name })
	return frags, nil
}

// notesVersion names the notes file after the release line: v0.5.0 folds into
// release-notes-v0.5.md like the existing v0.3 and v0.4 notes, while a patch
// release such as v0.5.1 keeps its full version in the file name.
func notesVersion(version string) string {
	return strings.TrimSuffix(version, ".0")
}

// renderNotes writes the full notes document for a fresh release.
func renderNotes(version string, frags []fragment) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Buzzsaw %s release notes\n\n", version)
	writeSections(&b, frags)
	return strings.TrimRight(b.String(), "\n") + "\n"
}

// mergeNotes folds new fragments into an existing notes document. Each entry
// lands at the end of its category section, a missing category section is
// appended after the existing ones, and every other section (and the intro
// prose under the title) is preserved as written. The title line is rewritten
// to the requested version.
func mergeNotes(notes, version string, frags []fragment) (string, error) {
	lines := strings.Split(notes, "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "# ") {
		return "", fmt.Errorf("existing notes have no title line to merge into")
	}
	type section struct {
		heading string
		body    []string
	}
	var (
		preamble []string
		sections []section
	)
	for _, line := range lines[1:] {
		switch {
		case strings.HasPrefix(line, "## "):
			sections = append(sections, section{heading: line})
		case len(sections) == 0:
			preamble = append(preamble, line)
		default:
			sections[len(sections)-1].body = append(sections[len(sections)-1].body, line)
		}
	}
	for _, cat := range categoryOrder {
		group := fragmentsIn(frags, cat)
		if len(group) == 0 {
			continue
		}
		heading := "## " + categoryTitle[cat]
		found := false
		for i := range sections {
			if sections[i].heading != heading {
				continue
			}
			found = true
			if body := trimBlank(sections[i].body); len(body) > 0 {
				sections[i].body = append(body, "")
			}
			sections[i].body = append(sections[i].body, entryLines(group)...)
		}
		if !found {
			sections = append(sections, section{heading: heading, body: entryLines(group)})
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Buzzsaw %s release notes\n\n", version)
	if preamble := trimBlank(preamble); len(preamble) > 0 {
		for _, line := range preamble {
			fmt.Fprintln(&b, line)
		}
		fmt.Fprintln(&b)
	}
	for _, s := range sections {
		fmt.Fprintf(&b, "%s\n\n", s.heading)
		for _, line := range trimBlank(s.body) {
			fmt.Fprintln(&b, line)
		}
		fmt.Fprintln(&b)
	}
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}

// trimBlank drops leading and trailing blank lines.
func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// entryLines renders fragments as markdown list entries.
func entryLines(frags []fragment) []string {
	var lines []string
	for _, f := range frags {
		for i, line := range strings.Split(strings.TrimSpace(f.body), "\n") {
			switch {
			case i == 0:
				lines = append(lines, "- "+line)
			case strings.TrimSpace(line) == "":
				lines = append(lines, "")
			default:
				lines = append(lines, "  "+line)
			}
		}
		lines = append(lines, "")
	}
	return lines
}

func writeSections(b *strings.Builder, frags []fragment) {
	for _, cat := range categoryOrder {
		group := fragmentsIn(frags, cat)
		if len(group) == 0 {
			continue
		}
		fmt.Fprintf(b, "## %s\n\n", categoryTitle[cat])
		writeEntries(b, group)
	}
}

func writeEntries(b *strings.Builder, frags []fragment) {
	for _, line := range entryLines(frags) {
		fmt.Fprintln(b, line)
	}
}

func fragmentsIn(frags []fragment, category string) []fragment {
	var group []fragment
	for _, f := range frags {
		if f.category == category {
			group = append(group, f)
		}
	}
	return group
}
