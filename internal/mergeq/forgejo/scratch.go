package forgejo

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
)

// scratchSet tracks the bare repositories the git-merge path has used in this
// process, so the queue run exposition can report their size and shutdown can
// remove the ones this process created.
var scratchSet struct {
	mu   sync.Mutex
	dirs map[string]bool // directory -> created here (true) or operator-supplied
}

func trackScratch(dir string, owned bool) {
	scratchSet.mu.Lock()
	defer scratchSet.mu.Unlock()
	if scratchSet.dirs == nil {
		scratchSet.dirs = map[string]bool{}
	}
	scratchSet.dirs[dir] = owned
}

// ScratchBytes is the on-disk size of every scratch repository in use, and
// whether any has been used (an operator-supplied GitDir is measured too).
func ScratchBytes() (int64, bool) {
	scratchSet.mu.Lock()
	defer scratchSet.mu.Unlock()
	var size int64
	for dir := range scratchSet.dirs {
		_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				size += info.Size()
			}
			return nil
		})
	}
	return size, len(scratchSet.dirs) > 0
}

// WriteScratchMetrics emits the label-free scratch repository size gauge. It
// writes nothing until the git-merge path has created a repository.
func WriteScratchMetrics(w io.Writer) {
	size, used := ScratchBytes()
	if !used {
		return
	}
	fmt.Fprintln(w, "# HELP buzzsaw_gitmerge_scratch_bytes Bytes on disk in the git-merge scratch repository (measured at exposition).")
	fmt.Fprintln(w, "# TYPE buzzsaw_gitmerge_scratch_bytes gauge")
	fmt.Fprintf(w, "buzzsaw_gitmerge_scratch_bytes %d\n", size)
}

// RemoveScratch deletes the scratch repositories this process created. An
// operator-supplied GitDir is left in place.
func RemoveScratch() {
	scratchSet.mu.Lock()
	defer scratchSet.mu.Unlock()
	for dir, owned := range scratchSet.dirs {
		if owned {
			_ = os.RemoveAll(dir)
			delete(scratchSet.dirs, dir)
		}
	}
}
