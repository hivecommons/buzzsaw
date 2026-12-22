package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// defaultEventsRotateBytes and defaultEventsRotateKeep bound the event
	// log: the file rotates once it reaches this size and this many rotated
	// files are kept, so the audit trail cannot fill a bounded volume.
	defaultEventsRotateBytes int64 = 512 << 20
	defaultEventsRotateKeep        = 2
)

type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// eventStamp is the suffix a rotated event file carries: UTC, fixed width, so
// the names sort by rotation time and can be fed to queue report by hand.
const eventStamp = "20060102T150405.000000000"

// rotateErrEvery bounds how often a failing rotation reports through onErr:
// rotation is retried on every write past the cap, so a persistent failure
// would otherwise log one line per event. The first failure is reported at
// once, later ones at most once a minute, the same window the recorder
// rate-limits its event write failure lines with.
const rotateErrEvery = time.Minute

// rotatingWriter bounds the event log on disk. When the current file reaches
// maxBytes it is renamed to PATH-STAMP and writing continues in a fresh file
// at PATH, so a long-lived run (the queue appends for weeks, one event per
// admit, build, result, land, eject, cancel and conflict, plus a stats line
// per lane every minute) cannot fill a bounded volume and take the audit
// trail with it. At most keep rotated files are retained, oldest deleted
// beyond that; queue report keeps reading PATH. maxBytes 0 never rotates.
type rotatingWriter struct {
	mu       sync.Mutex
	path     string
	f        *os.File
	size     int64 // bytes in the current file, including a reused file's old events
	maxBytes int64
	keep     int
	now      func() time.Time

	// onErr, when set, receives the first rotation or prune failure and then
	// at most one per minute (rotateErrEvery), so a failing directory cannot
	// flood stderr either. It is called while the writer is locked and must
	// not call back into it. Nil keeps only the counter.
	onErr     func(error)
	lastErrAt time.Time // last failure reported through onErr

	failures atomic.Uint64 // rotations or prunes that failed
}

func (r *rotatingWriter) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.maxBytes > 0 && r.size >= r.maxBytes {
		r.rotate()
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

func (r *rotatingWriter) close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.f.Close()
}

// rotateFailures returns how many rotations or prunes have failed since the
// log was opened. A non-zero count means the size and retention caps are not
// being enforced: writing continues in the current file, which then grows
// past maxBytes while rotated files pile up past keep.
func (r *rotatingWriter) rotateFailures() uint64 { return r.failures.Load() }

// reportErr counts a rotation or prune failure and reports it through onErr
// rate-limited, so a persistently failing rotation (for example a directory
// that is not writable while the event file itself is, so every rename fails
// while every write succeeds) leaves a log line instead of silence. The
// counter still counts every attempt, so a scrape shows the exact number.
func (r *rotatingWriter) reportErr(err error) {
	r.failures.Add(1)
	now := r.now()
	if r.onErr != nil && (r.lastErrAt.IsZero() || !now.Before(r.lastErrAt.Add(rotateErrEvery))) {
		r.lastErrAt = now
		r.onErr(err)
	}
}

// rotate moves the current file aside and opens a fresh one at path. Every
// failure leaves the old file in use and is reported: a failed rename means
// the file is still at path, and a failed open renames it back, so the next
// write retries and the audit trail never loses its writer.
func (r *rotatingWriter) rotate() {
	rotated := r.path + "-" + r.now().UTC().Format(eventStamp)
	if err := os.Rename(r.path, rotated); err != nil {
		r.reportErr(err)
		return
	}
	f, err := os.OpenFile(r.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		os.Rename(rotated, r.path) // best effort: put the log back
		r.reportErr(err)
		return
	}
	r.f.Close()
	r.f = f
	r.size = 0
	r.prune()
}

// prune keeps at most keep rotated files, deleting the oldest beyond that. It
// only ever touches names that parse as PATH-STAMP with the rotation layout,
// so unrelated files sharing the directory are left alone. Failures to list
// the directory or delete a file are reported: when prune cannot run, the
// retention cap is not being enforced either.
func (r *rotatingWriter) prune() {
	rotated, err := rotatedStamps(r.path)
	if err != nil {
		r.reportErr(err)
		return
	}
	for len(rotated) > r.keep {
		if err := os.Remove(rotated[0]); err != nil {
			r.reportErr(err)
		}
		rotated = rotated[1:]
	}
}

// rotatedStamps lists the event log's rotated files, oldest first: names in
// the same directory that parse as PATH-STAMP with the rotation layout (the
// fixed-width stamp sorts by rotation time).
func rotatedStamps(path string) ([]string, error) {
	dir := filepath.Dir(path)
	prefix := filepath.Base(path) + "-"
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		name := e.Name()
		if !strings.HasPrefix(name, prefix) {
			continue
		}
		if _, err := time.Parse(eventStamp, strings.TrimPrefix(name, prefix)); err != nil {
			continue
		}
		out = append(out, filepath.Join(dir, name))
	}
	sort.Strings(out)
	return out, nil
}

// openEvents opens the -events audit trail at path: '-' writes to stdout (no
// rotation, no failure reporting); a file rotates once it reaches maxBytes,
// keeping at most keep rotated files. onErr, when set, receives the writer's
// rate-limited rotation failure lines. The returned function reads the
// rotation failure count for the metrics exposition; it is nil when the log
// cannot rotate, so that exposition omits the family.
func openEvents(path string, stdout io.Writer, maxBytes int64, keep int, onErr func(error)) (io.Writer, func(), func() uint64, error) {
	if path == "-" {
		return &lockedWriter{w: stdout}, func() {}, nil, nil
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, nil, nil, err
	}
	rw := &rotatingWriter{path: path, f: f, maxBytes: maxBytes, keep: keep, now: time.Now, onErr: onErr}
	if st, err := f.Stat(); err == nil {
		rw.size = st.Size() // a reused path keeps its old events, so they count toward the cap
	}
	return rw, func() { _ = rw.close() }, rw.rotateFailures, nil
}

// rotateErrLog wires event log rotation failures to the leveled logger on
// stderr, the same sink and severity the recorder's event write failure lines
// use, so a size cap that is not being enforced is visible even without
// scraping metrics.
func rotateErrLog(stderr io.Writer) func(error) {
	logger := newLogger(stderr)
	return func(err error) { logger.Error("event log rotation failed", "error", err) }
}

// eventsRotateFailuresFamily names the exposition family for the event log's
// rotation failures. It carries no command prefix because one process has one
// event log, whichever command opened it, and no label for the same reason.
const eventsRotateFailuresFamily = "buzzsaw_events_rotate_failures_total"

// withRotateFailures appends the event log's rotation failure counter to an
// exposition, so a scrape shows whether the -events size cap is being
// enforced even before anyone reads the log. failures is nil when the log
// cannot rotate (stdout), and the family is omitted then.
func withRotateFailures(write func(io.Writer), failures func() uint64) func(io.Writer) {
	return func(w io.Writer) {
		write(w)
		if failures == nil {
			return
		}
		fmt.Fprintf(w, "# HELP %s Event log rotations or prunes that failed. Writing continues in the current file, so the -events-rotate-bytes and -events-rotate-keep caps are not being enforced and the log grows past them.\n# TYPE %s counter\n%s %d\n",
			eventsRotateFailuresFamily, eventsRotateFailuresFamily, eventsRotateFailuresFamily, failures())
	}
}
