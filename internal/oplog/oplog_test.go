package oplog

import (
	"strings"
	"testing"

	"log/slog"
)

// TestParseLevel covers the level the BUZZSAW_LOG_LEVEL value names, table
// driven: the four names resolve, and anything else keeps the default so a
// typo cannot silence the failure lines.
func TestParseLevel(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want slog.Level
	}{
		{"empty keeps default", "", slog.LevelInfo},
		{"debug", "debug", slog.LevelDebug},
		{"debug is case insensitive", "DEBUG", slog.LevelDebug},
		{"info", "info", slog.LevelInfo},
		{"warn", "warn", slog.LevelWarn},
		{"warning", "warning", slog.LevelWarn},
		{"error", "error", slog.LevelError},
		{"unknown keeps default", "verbose", slog.LevelInfo},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ParseLevel(tc.in); got != tc.want {
				t.Errorf("ParseLevel(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

// TestLevelEnvIsTheTunable checks that the level comes from the documented
// environment variable, so raising verbosity needs no code edit.
func TestLevelEnvIsTheTunable(t *testing.T) {
	if LevelEnv != "BUZZSAW_LOG_LEVEL" {
		t.Errorf("LevelEnv = %q, want BUZZSAW_LOG_LEVEL", LevelEnv)
	}
}

// TestLinesCarrySeverity checks that each helper tags its line with the
// right severity and keeps the key=value text format, table driven.
func TestLinesCarrySeverity(t *testing.T) {
	tests := []struct {
		name  string
		log   func(format string, args ...any)
		level string
	}{
		{"error", Errorf, "level=ERROR"},
		{"warn", Warnf, "level=WARN"},
		{"info", Infof, "level=INFO"},
		{"debug", Debugf, "level=DEBUG"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf strings.Builder
			restore := Swap(New(&buf, slog.LevelDebug))
			defer restore()
			tc.log("repo=%s: %v", "o/r", "boom")
			if !strings.Contains(buf.String(), tc.level) {
				t.Errorf("log %q missing %q", buf.String(), tc.level)
			}
			if !strings.Contains(buf.String(), `msg="repo=o/r: boom"`) {
				t.Errorf("log %q missing the formatted message", buf.String())
			}
		})
	}
}

// TestDebugSuppressedAtDefaultLevel checks the default (info) level drops
// debug lines, so the per-request success lines stay opt-in.
func TestDebugSuppressedAtDefaultLevel(t *testing.T) {
	var buf strings.Builder
	restore := Swap(New(&buf, defaultLevel))
	defer restore()
	Debugf("per-request line")
	if buf.String() != "" {
		t.Errorf("debug line logged at default level: %q", buf.String())
	}
}

// TestSwapRestores checks Swap hands back the previous logger, so a test
// redirect cannot leak into the next test.
func TestSwapRestores(t *testing.T) {
	before := Default()
	restore := Swap(New(&strings.Builder{}, slog.LevelError))
	restore()
	if Default() != before {
		t.Error("Swap restore did not return the previous logger")
	}
}
