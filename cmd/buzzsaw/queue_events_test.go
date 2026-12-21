package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeLines writes n fixed-width lines through w, so a test can predict the
// byte count each rotation boundary falls on (a line is 9 bytes).
func writeLines(t *testing.T, w io.Writer, first, n int) {
	t.Helper()
	for i := first; i < first+n; i++ {
		if _, err := fmt.Fprintf(w, "line-%03d\n", i); err != nil {
			t.Fatal(err)
		}
	}
}

// countLines sums the lines in the files named.
func countLines(t *testing.T, paths ...string) int {
	t.Helper()
	var total int
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		total += bytes.Count(b, []byte("\n"))
	}
	return total
}

// A line is 9 bytes, so a 27-byte cap rotates every third line: with 10 lines
// the file rotates before writes 4, 7 and 10, and prune deletes the oldest
// rotated file beyond keep. Every line that survives lands in exactly one
// file, and the current path always holds the newest line.
func TestOpenEventsRotatesOnSize(t *testing.T) {
	const maxBytes = 27
	tests := []struct {
		name  string
		max   int64 // rotation cap, 0 never rotates
		keep  int   // rotated files kept
		lines int   // lines written
		want  int   // rotated files expected afterwards
		kept  int   // lines expected across current and rotated files
	}{
		{name: "no cap never rotates", max: 0, keep: 2, lines: 9, want: 0, kept: 9},
		{name: "one rotation", max: maxBytes, keep: 2, lines: 5, want: 1, kept: 5},
		{name: "several rotations bounded by keep", max: maxBytes, keep: 2, lines: 10, want: 2, kept: 7},
		{name: "keep one file", max: maxBytes, keep: 1, lines: 10, want: 1, kept: 4},
		{name: "keep none", max: maxBytes, keep: 0, lines: 10, want: 0, kept: 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "events.jsonl")
			w, closeFn, err := openEvents(path, io.Discard, tc.max, tc.keep)
			if err != nil {
				t.Fatal(err)
			}
			writeLines(t, w, 1, tc.lines)
			closeFn()

			rotated := rotatedStamps(path)
			if len(rotated) != tc.want {
				t.Fatalf("got %d rotated files (%v), want %d", len(rotated), rotated, tc.want)
			}
			all := append([]string{path}, rotated...)
			if got := countLines(t, all...); got != tc.kept {
				t.Fatalf("kept %d lines across %d files, want %d", got, len(all), tc.kept)
			}
			cur, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(cur), fmt.Sprintf("line-%03d", tc.lines)) {
				t.Fatalf("the current file must hold the newest line, got %q", cur)
			}
			if tc.max > 0 && strings.Contains(string(cur), "line-001") {
				t.Fatalf("the first line must have rotated out of the current file, got %q", cur)
			}
		})
	}
}

// A path reused across runs keeps its old events, so they must count toward
// the cap: the first write past it rotates the old events aside rather than
// appending to a file that is already over the cap.
func TestOpenEventsReusedPathRotatesOldEvents(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	old := strings.Repeat("x", 30) + "\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	w, closeFn, err := openEvents(path, io.Discard, 27, 2)
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, w, 1, 2)
	closeFn()

	rotated := rotatedStamps(path)
	if len(rotated) != 1 {
		t.Fatalf("got %d rotated files (%v), want 1", len(rotated), rotated)
	}
	if b, err := os.ReadFile(rotated[0]); err != nil || string(b) != old {
		t.Fatalf("the rotated file must hold the old events, got %q (%v)", b, err)
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "line-001\nline-002\n" {
		t.Fatalf("the fresh file must hold the new events, got %q (%v)", b, err)
	}
}

// Prune only touches names it named itself: a file sharing the directory and
// even the path prefix, but without the rotation stamp, survives rotation.
func TestOpenEventsPruneLeavesForeignFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	foreign := filepath.Join(dir, "events.jsonl-notes")
	if err := os.WriteFile(foreign, []byte("operator notes\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	w, closeFn, err := openEvents(path, io.Discard, 27, 0)
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, w, 1, 10)
	closeFn()
	if b, err := os.ReadFile(foreign); err != nil || string(b) != "operator notes\n" {
		t.Fatalf("prune must leave foreign files alone, got %q (%v)", b, err)
	}
}
