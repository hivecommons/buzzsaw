package capacity

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// logRecorder collects Manager log lines.
type logRecorder struct{ lines []string }

func (l *logRecorder) log(format string, args ...any) {
	l.lines = append(l.lines, fmt.Sprintf(format, args...))
}

// has reports whether any collected line contains s.
func (l *logRecorder) has(s string) bool {
	for _, line := range l.lines {
		if strings.Contains(line, s) {
			return true
		}
	}
	return false
}

// logStep is one Tick: the observation at minute min, with err optionally
// planted on a Fake forge before the tick.
type logStep struct {
	min int
	o   Observation
	err error
}

func TestManagerLogsActionsAndFailuresByCase(t *testing.T) {
	breach := func(min int) Observation { return obs(at(min), 13, 0, 0) }
	calm := func(min int) Observation { return obs(at(min), 1, 0, 0) }
	sustained := []logStep{{0, breach(0), nil}, {15, breach(15), nil}}
	cases := []struct {
		name  string
		file  bool       // FileIssues
		forge IssueForge // nil means filing without a token
		setup func(t *testing.T, m *Manager)
		steps []logStep
		want  []string
	}{
		{
			name:  "dry run would-open action",
			file:  false,
			forge: &Fake{},
			steps: sustained,
			want:  []string{"org/app: dry run: would open issue in hivecommons/hive (breach sustained)"},
		},
		{
			name:  "filing without a token",
			file:  true,
			forge: nil,
			steps: sustained,
			want:  []string{"org/app: filing is enabled but no token is available (set BUZZSAW_CAPACITY_TOKEN or GH_TOKEN)"},
		},
		{
			name:  "opened issue",
			file:  true,
			forge: &Fake{},
			steps: sustained,
			want:  []string{"org/app: opened hivecommons/hive#1"},
		},
		{
			name:  "failed write",
			file:  true,
			forge: &Fake{},
			steps: []logStep{{0, breach(0), nil}, {15, breach(15), errors.New("api down")}},
			want:  []string{"org/app: capacity open failed: api down"},
		},
		{
			name:  "commented on issue",
			file:  true,
			forge: &Fake{},
			steps: []logStep{{0, breach(0), nil}, {15, breach(15), nil}, {75, breach(75), nil}},
			want:  []string{"org/app: commented on hivecommons/hive#1"},
		},
		{
			name:  "recovered and closed issue",
			file:  true,
			forge: &Fake{},
			steps: []logStep{{0, breach(0), nil}, {15, breach(15), nil}, {75, breach(75), nil}, {90, calm(90), nil}, {119, calm(119), nil}, {120, calm(120), nil}},
			want:  []string{"org/app: recovered, closed hivecommons/hive#1"},
		},
		{
			name:  "recovered with no open issue",
			file:  true,
			forge: &Fake{},
			steps: []logStep{{0, breach(0), nil}, {15, breach(15), errors.New("api down")}, {20, calm(20), nil}, {50, calm(50), nil}},
			want:  []string{"org/app: recovered with no open issue"},
		},
		{
			name:  "state not saved",
			file:  false,
			forge: &Fake{},
			setup: func(t *testing.T, m *Manager) {
				blocker := filepath.Join(t.TempDir(), "blocker")
				if err := os.WriteFile(blocker, []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
				m.StatePath = filepath.Join(blocker, "state.json")
			},
			steps: []logStep{{0, breach(0), nil}},
			want:  []string{"org/app: capacity state not saved"},
		},
		{
			name:  "state not loaded",
			file:  false,
			forge: &Fake{},
			setup: func(t *testing.T, m *Manager) {
				m.StatePath = filepath.Join(t.TempDir(), "state.json")
				if err := os.WriteFile(m.StatePath, []byte("not json"), 0o644); err != nil {
					t.Fatal(err)
				}
			},
			steps: []logStep{{0, breach(0), nil}},
			want:  []string{"org/app: capacity state not loaded, starting empty"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := Default()
			cfg.FileIssues = c.file
			rec := &logRecorder{}
			m := &Manager{Cfg: cfg, Repo: "org/app", Forge: c.forge, Log: rec.log}
			if c.setup != nil {
				c.setup(t, m)
			}
			f, _ := c.forge.(*Fake)
			ctx := context.Background()
			for _, s := range c.steps {
				if f != nil {
					f.Err = s.err
				}
				m.Tick(ctx, s.o, at(s.min))
			}
			for _, want := range c.want {
				if !rec.has(want) {
					t.Fatalf("no log line contains %q, got %q", want, rec.lines)
				}
			}
		})
	}
}

// TestManagerLogLevels pins which hook each line reaches: failures go to
// LogErr, a state that cannot be loaded to LogWarn, ordinary actions to Log,
// and a Manager with only Log set still receives every line.
func TestManagerLogLevels(t *testing.T) {
	breach := obs(at(0), 13, 0, 0)
	sustained := obs(at(15), 13, 0, 0)
	run := func(m *Manager) {
		m.Tick(context.Background(), breach, at(0))
		m.Tick(context.Background(), sustained, at(15))
	}

	t.Run("filing failure reaches LogErr only", func(t *testing.T) {
		cfg := Default()
		cfg.FileIssues = true
		f := &Fake{Err: errors.New("boom")}
		info, warn, errs := &logRecorder{}, &logRecorder{}, &logRecorder{}
		m := &Manager{Cfg: cfg, Repo: "org/app", Forge: f, Log: info.log, LogWarn: warn.log, LogErr: errs.log}
		run(m)
		if !errs.has("org/app: capacity open failed: boom") {
			t.Fatalf("failure not at error level, err=%q info=%q", errs.lines, info.lines)
		}
		if info.has("failed") || warn.has("failed") {
			t.Fatalf("failure leaked to a lower level: info=%q warn=%q", info.lines, warn.lines)
		}
	})

	t.Run("missing token reaches LogErr", func(t *testing.T) {
		cfg := Default()
		cfg.FileIssues = true
		info, errs := &logRecorder{}, &logRecorder{}
		m := &Manager{Cfg: cfg, Repo: "org/app", Log: info.log, LogErr: errs.log}
		run(m)
		if !errs.has("no token is available") || info.has("no token is available") {
			t.Fatalf("err=%q info=%q", errs.lines, info.lines)
		}
	})

	t.Run("unloadable state reaches LogWarn", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "state.json")
		if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		info, warn := &logRecorder{}, &logRecorder{}
		m := &Manager{Cfg: Default(), Repo: "org/app", StatePath: path, Log: info.log, LogWarn: warn.log}
		run(m)
		if !warn.has("capacity state not loaded") || info.has("capacity state not loaded") {
			t.Fatalf("warn=%q info=%q", warn.lines, info.lines)
		}
	})

	t.Run("successful action stays at Log", func(t *testing.T) {
		info, errs := &logRecorder{}, &logRecorder{}
		m := &Manager{Cfg: Default(), Repo: "org/app", Log: info.log, LogErr: errs.log}
		run(m)
		if !info.has("dry run: would open issue") || len(errs.lines) != 0 {
			t.Fatalf("info=%q err=%q", info.lines, errs.lines)
		}
	})

	t.Run("only Log set keeps every line", func(t *testing.T) {
		cfg := Default()
		cfg.FileIssues = true
		info := &logRecorder{}
		m := &Manager{Cfg: cfg, Repo: "org/app", Log: info.log}
		run(m)
		if !info.has("no token is available") {
			t.Fatalf("fallback lost the line: %q", info.lines)
		}
	})
}
