package capacity

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadStateMissingFileIsEmpty(t *testing.T) {
	st, err := LoadState(filepath.Join(t.TempDir(), "absent.json"))
	if err != nil {
		t.Fatalf("missing file: %v", err)
	}
	if st.Active || st.Issue != nil {
		t.Fatalf("missing file should give empty state, got %+v", st)
	}
}

func TestLoadStateCorruptJSONIsAnError(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(p, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadState(p); err == nil {
		t.Fatal("corrupt state file must return an error, not an empty state")
	}
}

func TestLoadStateUnreadablePathIsAnError(t *testing.T) {
	// A directory at the state path fails ReadFile with an error other than ErrNotExist.
	if _, err := LoadState(t.TempDir()); err == nil {
		t.Fatal("reading a directory must return an error")
	}
}

func TestSaveStateRoundTripCreatesDirAndLeavesNoTemp(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "dir")
	p := filepath.Join(dir, "state.json")
	want := State{Version: stateVersion, Active: true, Severity: SeverityCritical, LastAction: ActionOpen}
	if err := SaveState(p, want); err != nil {
		t.Fatalf("save: %v", err)
	}
	got, err := LoadState(p)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if got.Active != want.Active || got.Severity != want.Severity || got.LastAction != want.LastAction {
		t.Fatalf("round trip: got %+v, want %+v", got, want)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 {
		t.Fatalf("expected only the state file, found %d entries", len(ents))
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != statePerm {
		t.Fatalf("mode %v, want %v", fi.Mode().Perm(), os.FileMode(statePerm))
	}
}

func TestSaveStateFailsWhenDirIsAFile(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SaveState(filepath.Join(blocker, "state.json"), State{}); err == nil {
		t.Fatal("expected an error when the parent path is a regular file")
	}
}

func TestSaveStateFailsWhenTargetIsANonEmptyDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "state.json")
	if err := os.MkdirAll(filepath.Join(p, "child"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SaveState(p, State{}); err == nil {
		t.Fatal("rename over a non-empty directory must fail")
	}
	ents, _ := os.ReadDir(filepath.Dir(p))
	if len(ents) != 1 {
		t.Fatalf("failed save must not leave a temp file, found %d entries", len(ents))
	}
}
