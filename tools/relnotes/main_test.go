package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// copyFragments copies the named testdata fragments into a fresh fragment
// directory, so assembly can delete them without touching testdata.
func copyFragments(t *testing.T, names ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "changelog.d")
	addFragments(t, dir, names...)
	return dir
}

// addFragments copies the named testdata fragments into dir.
func addFragments(t *testing.T, dir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// wantErrContains fails when err is nil or its text misses any of subs.
func wantErrContains(t *testing.T, err error, subs ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("want an error, got nil")
	}
	for _, s := range subs {
		if !strings.Contains(err.Error(), s) {
			t.Fatalf("error %v does not mention %q", err, s)
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestNotesVersion(t *testing.T) {
	for _, tc := range []struct {
		version string
		want    string
	}{
		{"v0.5.0", "v0.5"},
		{"v0.5", "v0.5"},
		{"v0.5.1", "v0.5.1"},
		{"v0.10.0", "v0.10"},
	} {
		if got := notesVersion(tc.version); got != tc.want {
			t.Errorf("notesVersion(%q) = %q, want %q", tc.version, got, tc.want)
		}
	}
}

func TestRunCheck(t *testing.T) {
	for _, tc := range []struct {
		name    string
		files   map[string]string
		wantErr string
	}{
		{
			name:    "valid single fragment",
			files:   map[string]string{"added-gauge.md": "A gauge.\n"},
			wantErr: "",
		},
		{
			name:    "non-md file",
			files:   map[string]string{"added-gauge.md": "A gauge.\n", "notes.txt": "x\n"},
			wantErr: "notes.txt",
		},
		{
			name:    "unknown category",
			files:   map[string]string{"docs-guide.md": "A doc.\n"},
			wantErr: "docs-guide.md",
		},
		{
			name:    "uppercase slug",
			files:   map[string]string{"added-Gauge.md": "A gauge.\n"},
			wantErr: "added-Gauge.md",
		},
		{
			name:    "empty body",
			files:   map[string]string{"added-gauge.md": "\n  \n"},
			wantErr: "added-gauge.md",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "changelog.d")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			for name, body := range tc.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			err := runCheck(dir)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("runCheck: %v", err)
				}
				return
			}
			wantErrContains(t, err, tc.wantErr)
		})
	}
}

func TestRunAssemble(t *testing.T) {
	dir := copyFragments(t, "added-example-gauge.md", "changed-example-log.md", "fixed-example-cache.md")
	notesDir := filepath.Join(filepath.Dir(dir), "docs")
	if err := runAssemble("v0.5.0", dir, notesDir, false); err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(notesDir, "release-notes-v0.5.md"))
	if want := read(t, filepath.Join("testdata", "expected-v0.5.0.md")); got != want {
		t.Fatalf("assembled notes:\n%s\nwant:\n%s", got, want)
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("consumed fragments not deleted: %v", left)
	}
}

func TestRunAssemblePatchKeepsFullVersion(t *testing.T) {
	dir := copyFragments(t, "fixed-example-cache.md")
	notesDir := filepath.Join(filepath.Dir(dir), "docs")
	if err := runAssemble("v0.5.1", dir, notesDir, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(notesDir, "release-notes-v0.5.1.md")); err != nil {
		t.Fatalf("patch release notes file: %v", err)
	}
}

func TestRunAssembleDryRun(t *testing.T) {
	dir := copyFragments(t, "added-example-gauge.md")
	notesDir := filepath.Join(filepath.Dir(dir), "docs")
	if err := runAssemble("v0.5.0", dir, notesDir, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(notesDir); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote the notes directory: %v", err)
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 1 {
		t.Fatalf("dry run changed the fragments: %v", left)
	}
}

func TestRunAssembleInvalidFragment(t *testing.T) {
	dir := copyFragments(t, "added-example-gauge.md")
	if err := os.WriteFile(filepath.Join(dir, "misc-oops.md"), []byte("No category.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	notesDir := filepath.Join(filepath.Dir(dir), "docs")
	if err := runAssemble("v0.5.0", dir, notesDir, false); err == nil {
		t.Fatal("runAssemble accepted an invalid fragment")
	}
	if _, err := os.Stat(notesDir); !os.IsNotExist(err) {
		t.Fatalf("invalid input still wrote notes: %v", err)
	}
}

func TestRunAssembleNoFragments(t *testing.T) {
	dir := copyFragments(t)
	notesDir := filepath.Join(filepath.Dir(dir), "docs")
	if err := os.MkdirAll(notesDir, 0o755); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(notesDir, "release-notes-v0.5.md")
	if err := os.WriteFile(notes, []byte("# Buzzsaw v0.5.0 release notes\n\n## Added\n\n- Old entry.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := runAssemble("v0.5.0", dir, notesDir, false)
	if err == nil || !strings.Contains(err.Error(), "nothing to assemble") {
		t.Fatalf("runAssemble error = %v, want nothing to assemble", err)
	}
	if got := read(t, notes); !strings.Contains(got, "Old entry.") {
		t.Fatalf("empty assembly clobbered existing notes:\n%s", got)
	}
}

func TestRunAssembleMergesIntoExisting(t *testing.T) {
	dir := copyFragments(t, "added-example-gauge.md", "fixed-example-cache.md")
	root := filepath.Dir(dir)
	notesDir := filepath.Join(root, "docs")
	if err := runAssemble("v0.5.0", dir, notesDir, false); err != nil {
		t.Fatal(err)
	}
	// Fragments that land after the first assembly must fold into the
	// existing notes, not replace them.
	addFragments(t, dir, "added-second-gauge.md", "changed-example-log.md")
	if err := runAssemble("v0.5.0", dir, notesDir, false); err != nil {
		t.Fatal(err)
	}
	got := read(t, filepath.Join(notesDir, "release-notes-v0.5.md"))
	if want := read(t, filepath.Join("testdata", "expected-merged.md")); got != want {
		t.Fatalf("merged notes:\n%s\nwant:\n%s", got, want)
	}
	left, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(left) != 0 {
		t.Fatalf("consumed fragments not deleted: %v", left)
	}
}

func TestRunDrift(t *testing.T) {
	git := func(t *testing.T, dir string, args ...string) {
		t.Helper()
		args = append([]string{"-C", dir, "-c", "user.email=relnotes@example.com", "-c", "user.name=relnotes"}, args...)
		cmd := exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	write := func(t *testing.T, dir, name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("no tags yet", func(t *testing.T) {
		repo := t.TempDir()
		git(t, repo, "init", "-q", "-b", "main")
		write(t, repo, "changelog.d/added-gauge.md", "A gauge.\n")
		git(t, repo, "add", "-A")
		git(t, repo, "commit", "-q", "-m", "fragment")
		if err := runDrift(filepath.Join(repo, "changelog.d")); err != nil {
			t.Fatalf("runDrift with no tags: %v", err)
		}
	})

	t.Run("fragment survived the release", func(t *testing.T) {
		repo := t.TempDir()
		git(t, repo, "init", "-q", "-b", "main")
		write(t, repo, "changelog.d/added-old.md", "Old.\n")
		git(t, repo, "add", "-A")
		git(t, repo, "commit", "-q", "-m", "old fragment")
		git(t, repo, "tag", "v0.4.0")
		write(t, repo, "changelog.d/added-new.md", "New.\n")
		git(t, repo, "add", "-A")
		git(t, repo, "commit", "-q", "-m", "new fragment")
		err := runDrift(filepath.Join(repo, "changelog.d"))
		wantErrContains(t, err, "added-old.md", "v0.4.0")
	})

	t.Run("only fragments newer than the tag", func(t *testing.T) {
		repo := t.TempDir()
		git(t, repo, "init", "-q", "-b", "main")
		write(t, repo, "README.md", "x\n")
		git(t, repo, "add", "-A")
		git(t, repo, "commit", "-q", "-m", "root")
		git(t, repo, "tag", "v0.4.0")
		write(t, repo, "changelog.d/added-new.md", "New.\n")
		git(t, repo, "add", "-A")
		git(t, repo, "commit", "-q", "-m", "new fragment")
		if err := runDrift(filepath.Join(repo, "changelog.d")); err != nil {
			t.Fatalf("runDrift with only new fragments: %v", err)
		}
	})
}
