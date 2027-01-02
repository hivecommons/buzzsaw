// Package durable holds the durable write pattern the persisted stores
// share: write a temp file, sync it, rename it over the final path, then
// sync the directory, so a host crash leaves either the old file or the
// new one, not a zero-length or partial file at the final path.
package durable

import (
	"os"
	"path/filepath"
)

// dirMode is the mode the store directory is created with when it does not
// exist yet.
const dirMode = 0o755

// Save writes data to path atomically and durably: the temp file, named by
// pattern (os.CreateTemp syntax) in path's directory, is synced before the
// rename and the directory after it, so a host crash leaves either the old
// file or the new one, not a zero-length or partial file at path. perm is
// applied with Chmod, so it is exact and not narrowed by the process umask.
// Every failure removes the temp file.
func Save(path, pattern string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, dirMode); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	name := tmp.Name()
	// One cleanup path for every failure before the rename: close (best
	// effort, the file may already be closed), remove, and hand the first
	// error back.
	cleanup := func(cause error) error {
		tmp.Close()
		os.Remove(name)
		return cause
	}
	if _, err := tmp.Write(data); err != nil {
		return cleanup(err)
	}
	if err := tmp.Chmod(perm); err != nil {
		return cleanup(err)
	}
	if err := tmp.Sync(); err != nil {
		return cleanup(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return SyncDir(dir)
}

// SyncDir syncs dir so a rename inside it is durable.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		d.Close()
		return err
	}
	return d.Close()
}
