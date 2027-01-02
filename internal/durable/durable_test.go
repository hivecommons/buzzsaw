package durable_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/durable"
)

func TestSave(t *testing.T) {
	cases := []struct {
		name    string
		pattern string
		perm    os.FileMode
		data    string
		nested  bool
	}{
		{name: "cache file with prefixed temp name", pattern: ".history-*", perm: 0o644, data: `{"version":1}`},
		{name: "state file next to its final name", pattern: "loop.json.tmp-*", perm: 0o600, data: "{}"},
		{name: "empty document", pattern: ".capacity-*", perm: 0o644, data: ""},
		{name: "nested directory is created", pattern: ".repostats-*", perm: 0o644, data: "[]", nested: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.nested {
				dir = filepath.Join(dir, "deep", "er")
			}
			path := filepath.Join(dir, "store.json")
			if err := durable.Save(path, tc.pattern, []byte(tc.data), tc.perm); err != nil {
				t.Fatalf("save: %v", err)
			}
			// A second save replaces the first and still leaves nothing
			// behind but the store file itself.
			if err := durable.Save(path, tc.pattern, []byte("second"), tc.perm); err != nil {
				t.Fatalf("resave: %v", err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != "second" {
				t.Fatalf("content = %q, want %q", got, "second")
			}
			fi, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode().Perm() != tc.perm {
				t.Fatalf("mode %v, want %v", fi.Mode().Perm(), tc.perm)
			}
			ents, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(ents) != 1 {
				t.Fatalf("save must leave only the store file, found %d entries", len(ents))
			}
		})
	}
}

func TestSaveFailureCleansUp(t *testing.T) {
	sabotages := []struct {
		name string
		set  func(t *testing.T) (dir string, path string)
	}{
		{
			name: "parent path is a regular file",
			set: func(t *testing.T) (string, string) {
				parent := filepath.Join(t.TempDir(), "not-a-dir")
				if err := os.WriteFile(parent, []byte("busy"), 0o644); err != nil {
					t.Fatal(err)
				}
				return filepath.Dir(parent), filepath.Join(parent, "store.json")
			},
		},
		{
			name: "final path is a non-empty directory",
			set: func(t *testing.T) (string, string) {
				dir := t.TempDir()
				path := filepath.Join(dir, "store.json")
				if err := os.MkdirAll(filepath.Join(path, "child"), 0o755); err != nil {
					t.Fatal(err)
				}
				return dir, path
			},
		},
	}
	for _, s := range sabotages {
		t.Run(s.name, func(t *testing.T) {
			dir, path := s.set(t)
			if err := durable.Save(path, ".history-*", []byte("payload"), 0o644); err == nil {
				t.Fatal("sabotaged save must fail")
			}
			ents, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(ents) != 1 {
				t.Fatalf("failed save must leave no temp file, found %d entries", len(ents))
			}
		})
	}
}

func TestSyncDir(t *testing.T) {
	if err := durable.SyncDir(t.TempDir()); err != nil {
		t.Fatalf("sync an existing dir: %v", err)
	}
	if err := durable.SyncDir(filepath.Join(t.TempDir(), "absent")); err == nil {
		t.Fatal("syncing a missing dir must be an error")
	}
}
