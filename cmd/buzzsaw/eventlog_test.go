package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
			w, closeFn, _, err := openEvents(path, io.Discard, tc.max, tc.keep, nil)
			if err != nil {
				t.Fatal(err)
			}
			writeLines(t, w, 1, tc.lines)
			closeFn()

			rotated, err := rotatedStamps(path)
			if err != nil {
				t.Fatal(err)
			}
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
	w, closeFn, _, err := openEvents(path, io.Discard, 27, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, w, 1, 2)
	closeFn()

	rotated, err := rotatedStamps(path)
	if err != nil {
		t.Fatal(err)
	}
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
	w, closeFn, _, err := openEvents(path, io.Discard, 27, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	writeLines(t, w, 1, 10)
	closeFn()
	if b, err := os.ReadFile(foreign); err != nil || string(b) != "operator notes\n" {
		t.Fatalf("prune must leave foreign files alone, got %q (%v)", b, err)
	}
}

// A rotation that keeps failing is reported once per rate window while the
// counter keeps counting every attempt, and writing continues in the old
// file, so the audit trail never loses its writer: a directory planted at the
// exact name the frozen clock gives the rotated file makes every rename fail
// (POSIX EISDIR) for any user including root, while the open event file
// stays writable, which is the issue's scenario of a directory that is not
// writable while the event file itself is.
func TestRotatingWriterReportsRotateFailures(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "events.jsonl")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{clock, clock.Add(2 * rotateErrEvery)} {
		if err := os.Mkdir(path+"-"+at.UTC().Format(eventStamp), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	var logged []error
	rw := &rotatingWriter{path: path, f: f, maxBytes: 27, keep: 2,
		now:   func() time.Time { return clock },
		onErr: func(err error) { logged = append(logged, err) }}

	writeLines(t, rw, 1, 3) // fills the file to the 27-byte cap, no rotation yet
	writeLines(t, rw, 4, 1) // first failing rotation: reported at once
	if len(logged) != 1 {
		t.Fatalf("got %d log lines after the first failure, want 1 (%v)", len(logged), logged)
	}
	if rw.rotateFailures() != 1 {
		t.Fatalf("got %d counted failures, want 1", rw.rotateFailures())
	}
	writeLines(t, rw, 5, 2) // two more failing rotations inside the window: counted, not logged
	if len(logged) != 1 {
		t.Fatalf("a failing rotation must log at most once per rate window, got %d lines (%v)", len(logged), logged)
	}
	if rw.rotateFailures() != 3 {
		t.Fatalf("got %d counted failures, want 3: every attempt counts", rw.rotateFailures())
	}
	clock = clock.Add(2 * rotateErrEvery)
	writeLines(t, rw, 7, 1) // past the window: the next failure is reported again
	if len(logged) != 2 {
		t.Fatalf("got %d log lines after the window passed, want 2 (%v)", len(logged), logged)
	}
	if rw.rotateFailures() != 4 {
		t.Fatalf("got %d counted failures, want 4", rw.rotateFailures())
	}
	if err := rw.close(); err != nil {
		t.Fatal(err)
	}
	if got := countLines(t, path); got != 7 {
		t.Fatalf("writing must continue in the old file, got %d lines, want 7", got)
	}
}

// Prune reports a retention it cannot enforce: a rotated file it cannot
// delete (a non-empty directory named like one), and a directory it cannot
// list (a regular file where the event log's directory belongs). Both leave
// a counted failure and one log line, so the -events-rotate-keep cap failing
// is visible the way the size cap now is.
func TestRotatingWriterReportsPruneFailures(t *testing.T) {
	stamp := time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC).UTC().Format(eventStamp)
	tests := []struct {
		name string
		path func(t *testing.T, dir, path string) string
	}{
		{name: "undeletable rotated file", path: func(t *testing.T, dir, path string) string {
			stuck := filepath.Join(path + "-" + stamp)
			if err := os.Mkdir(stuck, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(stuck, "inner"), nil, 0o644); err != nil {
				t.Fatal(err)
			}
			return path
		}},
		{name: "unlistable directory", path: func(t *testing.T, dir, path string) string {
			notadir := filepath.Join(dir, "notadir")
			if err := os.WriteFile(notadir, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
			return filepath.Join(notadir, "events.jsonl")
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "events.jsonl")
			f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			var logged int
			rw := &rotatingWriter{path: tc.path(t, dir, path), f: f, keep: 0,
				now:   func() time.Time { return time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC) },
				onErr: func(error) { logged++ }}
			rw.prune()
			if logged != 1 {
				t.Fatalf("got %d log lines, want 1", logged)
			}
			if rw.rotateFailures() != 1 {
				t.Fatalf("got %d counted failures, want 1", rw.rotateFailures())
			}
		})
	}
}

// A file log exposes its rotation failure count for the metrics exposition
// and stdout does not (it cannot rotate), so the family appears exactly when
// the caps apply.
func TestOpenEventsExposesRotateFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.jsonl")
	_, closeFn, failures, err := openEvents(path, io.Discard, 27, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if failures == nil {
		t.Fatal("a file log must expose its rotation failure count")
	}
	if failures() != 0 {
		t.Fatalf("got %d failures on a fresh log, want 0", failures())
	}
	closeFn()

	_, closeFn, failures, err = openEvents("-", io.Discard, 27, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if failures != nil {
		t.Fatal("stdout cannot rotate, so it must not expose a failure count")
	}
	closeFn()
}

// withRotateFailures states the family once after the wrapped exposition
// with the count at exposition time, and omits it when the log cannot rotate.
func TestWithRotateFailures(t *testing.T) {
	wrote := func(w io.Writer) { io.WriteString(w, "buzzsaw_queue_up 1\n") }

	var b bytes.Buffer
	withRotateFailures(wrote, func() uint64 { return 3 })(&b)
	out := b.String()
	if !strings.Contains(out, "# TYPE buzzsaw_events_rotate_failures_total counter\n") {
		t.Errorf("family missing from exposition:\n%s", out)
	}
	if !strings.Contains(out, "buzzsaw_events_rotate_failures_total 3\n") {
		t.Errorf("count missing from exposition:\n%s", out)
	}

	b.Reset()
	withRotateFailures(wrote, nil)(&b)
	if strings.Contains(b.String(), "buzzsaw_events_rotate_failures_total") {
		t.Errorf("family must be omitted when the log cannot rotate:\n%s", b.String())
	}
}
