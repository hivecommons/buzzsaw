package ghtoken

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

const fakeGHMode = 0o755

// writeFakeGH installs an executable gh script in dir.
func writeFakeGH(t *testing.T, dir, script string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake gh is a shell script")
	}
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte(script), fakeGHMode); err != nil {
		t.Fatal(err)
	}
}
