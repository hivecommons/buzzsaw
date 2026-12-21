package ghactions

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type cachePayload struct {
	N int    `json:"n"`
	S string `json:"s"`
}

func TestDirCacheRoundTrip(t *testing.T) {
	c := DirCache{Dir: filepath.Join(t.TempDir(), "nested", "cache")}
	var got cachePayload
	if c.Load("k", &got) {
		t.Fatal("expected miss before save")
	}
	c.Save("k", cachePayload{N: 3, S: "x"})
	if !c.Load("k", &got) || got.N != 3 || got.S != "x" {
		t.Fatalf("round trip got %+v", got)
	}
	var other cachePayload
	if c.Load("other", &other) {
		t.Fatal("distinct keys must not collide")
	}
}

func TestDirCacheOverwriteLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	c := DirCache{Dir: dir}
	c.Save("k", cachePayload{N: 1})
	c.Save("k", cachePayload{N: 2})
	var got cachePayload
	if !c.Load("k", &got) || got.N != 2 {
		t.Fatalf("got %+v", got)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ents) != 1 {
		t.Fatalf("want 1 file, got %d", len(ents))
	}
}

func TestDirCacheCorruptEntryIsMiss(t *testing.T) {
	c := DirCache{Dir: t.TempDir()}
	if err := os.WriteFile(c.path("k"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got cachePayload
	if c.Load("k", &got) {
		t.Fatal("corrupt entry must be a miss")
	}
}

func TestDirCacheSaveFailuresAreIgnored(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// Dir is a regular file, so MkdirAll fails; Save must not panic.
	DirCache{Dir: file}.Save("k", cachePayload{N: 1})
	// Unmarshalable value: Save must not write anything.
	c := DirCache{Dir: filepath.Join(dir, "c")}
	c.Save("k", make(chan int))
	var got cachePayload
	if c.Load("k", &got) {
		t.Fatal("unmarshalable value must not be cached")
	}
}

func TestNopCacheNeverHits(t *testing.T) {
	var c Cache = NopCache{}
	c.Save("k", cachePayload{N: 1})
	var got cachePayload
	if c.Load("k", &got) {
		t.Fatal("NopCache must always miss")
	}
}

// resetCacheStats clears the process-wide counters so a test can assert
// exact values.
func resetCacheStats(t *testing.T) {
	t.Helper()
	cacheCounters = cacheCounterSet{hits: map[string]uint64{}, misses: map[string]uint64{}}
}

// TestDirCacheCountsHitsAndMissesBySurface covers the /metrics counters: one
// miss before the save and one hit after, filed under the surface label each
// key prefix maps to. The label set must stay closed, so an unknown prefix
// lands under "other" instead of a new label.
func TestDirCacheCountsHitsAndMissesBySurface(t *testing.T) {
	resetCacheStats(t)
	tests := []struct {
		key     string
		surface string
	}{
		{"jobs/o/r/123", "jobs"},
		{"pr/o/r/45", "pr"},
		{"files/o/r/45", "files"},
		{"run/o/r/123", "run"},
		{"unstick/checks/o/r/deadbeef", "unstick_checks"},
		{"somewhere/else", "other"},
	}
	for _, tt := range tests {
		c := DirCache{Dir: t.TempDir()}
		var got cachePayload
		if c.Load(tt.key, &got) {
			t.Fatalf("%s: expected miss before save", tt.key)
		}
		c.Save(tt.key, cachePayload{N: 1})
		if !c.Load(tt.key, &got) {
			t.Fatalf("%s: expected hit after save", tt.key)
		}
	}
	snap := ReadCacheStats()
	for _, tt := range tests {
		if snap.Hits[tt.surface] != 1 || snap.Misses[tt.surface] != 1 {
			t.Errorf("surface %q: hits=%d misses=%d, want 1 and 1", tt.surface, snap.Hits[tt.surface], snap.Misses[tt.surface])
		}
	}
	if len(snap.Hits) != len(tests) || len(snap.Misses) != len(tests) {
		t.Errorf("labels = %d hits, %d misses, want %d each", len(snap.Hits), len(snap.Misses), len(tests))
	}
}

// TestDirCacheMaxFromEnv covers the entry cap resolution.
func TestDirCacheMaxFromEnv(t *testing.T) {
	tests := []struct {
		env  string
		want int
	}{
		{"", defaultDirCacheMax},
		{"7", 7},
		{"0", defaultDirCacheMax},
		{"-1", defaultDirCacheMax},
		{"junk", defaultDirCacheMax},
	}
	for _, tt := range tests {
		t.Setenv(DirCacheMaxEnv, tt.env)
		if got := DirCacheMax(); got != tt.want {
			t.Errorf("DirCacheMax() with %s=%q = %d, want %d", DirCacheMaxEnv, tt.env, got, tt.want)
		}
	}
}

// TestDirCacheEvictsOldestWhenCapped covers the bound: once a directory is
// over the cap the entries with the oldest modification times go first, a
// re-saved key keeps its place (the save refreshes its mtime and must not
// grow the count), files without the cache's name shape are never removed
// or counted, and the cap also applies to entries an earlier process left.
func TestDirCacheEvictsOldestWhenCapped(t *testing.T) {
	// setMTimes staggers the modification times of keys so eviction order is
	// deterministic even when the saves shared a timestamp.
	setMTimes := func(t *testing.T, c DirCache, base time.Time, keys ...string) {
		t.Helper()
		for i, k := range keys {
			at := base.Add(time.Duration(i) * time.Minute)
			if err := os.Chtimes(c.path(k), at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	tests := []struct {
		name string
		// pre keys are saved before the mtimes are staggered; newKey is the
		// save that pushes the directory over the cap.
		pre     []string
		newKey  string
		max     int
		keep    []string // keys that must survive, in mtime order
		dropped []string
	}{
		{
			name:    "oldest entries go first",
			pre:     []string{"k1", "k2", "k3"},
			newKey:  "k4",
			max:     3,
			keep:    []string{"k2", "k3", "k4"},
			dropped: []string{"k1"},
		},
		{
			name:    "re-saving a key does not grow the count",
			pre:     []string{"k1", "k2", "k3"},
			newKey:  "k1",
			max:     3,
			keep:    []string{"k2", "k3", "k1"},
			dropped: []string{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			c := DirCache{Dir: dir, MaxEntries: tt.max}
			for i, k := range tt.pre {
				c.Save(k, cachePayload{N: i})
			}
			// A file without the cache's name shape shares the directory
			// (the loop state does); it must survive and stay uncounted.
			foreign := filepath.Join(dir, "loop-o-r.json")
			if err := os.WriteFile(foreign, []byte("{}"), 0o644); err != nil {
				t.Fatal(err)
			}
			// Stagger mtimes so the newest pre key is the most recent, then
			// make the re-saved key the newest of all.
			base := time.Now().Add(-time.Hour)
			setMTimes(t, c, base, tt.pre...)
			c.Save(tt.newKey, cachePayload{N: len(tt.pre)})
			for _, k := range tt.keep {
				var got cachePayload
				if !c.Load(k, &got) {
					t.Errorf("key %q was evicted, want kept", k)
				}
			}
			for _, k := range tt.dropped {
				var got cachePayload
				if c.Load(k, &got) {
					t.Errorf("key %q survived, want evicted", k)
				}
			}
			if _, err := os.Stat(foreign); err != nil {
				t.Errorf("foreign file was removed: %v", err)
			}
			entries, bytes := CacheUsage(dir)
			if entries != tt.max {
				t.Errorf("entries = %d, want the cap %d", entries, tt.max)
			}
			if bytes <= 0 {
				t.Errorf("bytes = %d, want the size of the kept entries", bytes)
			}
		})
	}
}

// TestDirCacheCapsEntriesLeftByAnEarlierProcess covers the first save after a
// restart: the cap applies to entries already on disk, not only to new ones.
func TestDirCacheCapsEntriesLeftByAnEarlierProcess(t *testing.T) {
	dir := t.TempDir()
	c := DirCache{Dir: dir, MaxEntries: 3}
	base := time.Now().Add(-time.Hour)
	for i, k := range []string{"old1", "old2", "old3", "old4"} {
		if err := os.WriteFile(c.path(k), []byte(`{"n":1}`), 0o644); err != nil {
			t.Fatal(err)
		}
		at := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(c.path(k), at, at); err != nil {
			t.Fatal(err)
		}
	}
	c.Save("new", cachePayload{N: 1})
	for _, k := range []string{"old3", "old4", "new"} {
		var got cachePayload
		if !c.Load(k, &got) {
			t.Errorf("key %q was evicted, want kept", k)
		}
	}
	for _, k := range []string{"old1", "old2"} {
		var got cachePayload
		if c.Load(k, &got) {
			t.Errorf("key %q survived, want evicted", k)
		}
	}
	if entries, _ := CacheUsage(dir); entries != 3 {
		t.Errorf("entries = %d, want the cap 3", entries)
	}
}

// TestDirCacheSaveFailureIsLoggedRateLimited covers the operational signal:
// an unwritable cache directory logs one line instead of nothing, and the
// line is rate-limited so a permanently failing directory cannot flood the
// log.
func TestDirCacheSaveFailureIsLoggedRateLimited(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	old := cacheLogf
	cacheLogf = func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, format)
	}
	defer func() { cacheLogf = old }()
	cacheSaveLog.mu.Lock()
	cacheSaveLog.last = time.Time{}
	cacheSaveLog.mu.Unlock()
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	DirCache{Dir: file}.Save("k", cachePayload{N: 1})
	DirCache{Dir: file}.Save("k", cachePayload{N: 1})
	mu.Lock()
	defer mu.Unlock()
	if len(lines) != 1 {
		t.Fatalf("save failures logged %d times, want 1 (rate-limited):\n%v", len(lines), lines)
	}
}

// TestDirCacheCountsEverySaveFailure covers the /metrics signal for a
// failing cache volume: unlike the log line, the counter is not
// rate-limited, so every failed write is counted and a full or read-only
// cache directory is distinguishable from a healthy one by scraping alone.
func TestDirCacheCountsEverySaveFailure(t *testing.T) {
	resetCacheStats(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "afile")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// Dir is a regular file, so MkdirAll fails on every save.
	c := DirCache{Dir: file}
	c.Save("k", cachePayload{N: 1})
	c.Save("k", cachePayload{N: 1})
	c.Save("k", cachePayload{N: 2})
	snap := ReadCacheStats()
	if snap.SaveErrors != 3 {
		t.Errorf("SaveErrors = %d, want 3 (one per failure, not rate-limited)", snap.SaveErrors)
	}
	// A successful save must not count as a failure.
	ok := DirCache{Dir: filepath.Join(dir, "c")}
	ok.Save("k", cachePayload{N: 1})
	if snap := ReadCacheStats(); snap.SaveErrors != 3 {
		t.Errorf("SaveErrors = %d after a successful save, want 3", snap.SaveErrors)
	}
}
