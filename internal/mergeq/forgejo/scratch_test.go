package forgejo_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forgejo"
)

func TestGitMergeScratchIsReportedLoggedAndRemoved(t *testing.T) {
	tests := []struct {
		name       string
		operator   bool
		wantLogged bool
		wantKept   bool
	}{
		{name: "temporary repository is removed on shutdown", wantLogged: true},
		{name: "operator supplied GitDir is kept", operator: true, wantKept: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			remote, tips := gitRemote(t)
			e := newEnv(t, "forgejo")
			var logged []string
			cfg := forgejo.Config{BaseURL: e.srv.URL + "/api/v1", Repo: "o/r", GitMerge: true, GitRemote: remote,
				RetryPause: time.Millisecond, Log: func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }}
			if tc.operator {
				cfg.GitDir = filepath.Join(t.TempDir(), "scratch.git")
			}
			fj := forgejo.New(cfg)
			if _, err := fj.CreateTempRef(context.Background(), gitTestBatch, tips["main"], []forge.PR{{Number: pr1, HeadSHA: tips["p1"]}}); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(forgejo.RemoveScratch)
			var out bytes.Buffer
			forgejo.WriteScratchMetrics(&out)
			if !strings.Contains(out.String(), "buzzsaw_gitmerge_scratch_bytes ") || strings.Contains(out.String(), "buzzsaw_gitmerge_scratch_bytes 0\n") {
				t.Fatalf("gauge missing or zero:\n%s", out.String())
			}
			if got := len(logged) > 0; got != tc.wantLogged {
				t.Fatalf("logged = %v (%v), want %v", got, logged, tc.wantLogged)
			}
			dir := cfg.GitDir
			if dir == "" {
				dir = strings.Fields(logged[0])[len(strings.Fields(logged[0]))-4]
			}
			forgejo.RemoveScratch()
			_, err := os.Stat(dir)
			if kept := err == nil; kept != tc.wantKept {
				t.Fatalf("scratch %s kept = %v, want %v", dir, kept, tc.wantKept)
			}
		})
	}
}
