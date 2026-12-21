// Package oplog is buzzsaw's operational log: one process-wide leveled
// logger (log/slog, text handler on stderr, key=value lines), so every
// operational line carries a severity an operator or log pipeline can route
// and alert on, and the verbosity can be raised for diagnosis with the
// BUZZSAW_LOG_LEVEL environment variable instead of a code edit.
package oplog

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
)

// LevelEnv names the environment variable that sets the operational log
// level: debug, info (the default), warn or error. It is a tunable so the
// serve deployment can raise verbosity on a live pod without a rebuild.
const LevelEnv = "BUZZSAW_LOG_LEVEL"

// defaultLevel keeps the log at lifecycle verbosity: failure and degraded
// lines are visible, per-request successes are not, matching what the
// un-leveled logger already wrote.
const defaultLevel = slog.LevelInfo

// level is the level the process-wide logger was built from; Level returns
// it so code that builds its own logger on a custom writer keeps it.
var level = ParseLevel(os.Getenv(LevelEnv))

// logger is the process-wide operational log; Swap replaces it for tests.
var logger = New(os.Stderr, level)

// New returns a logger writing leveled key=value lines to w at level.
// Tests use it to redirect the log the way they redirected the stdlib
// logger before.
func New(w io.Writer, level slog.Level) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: level}))
}

// ParseLevel resolves the level a LevelEnv value names. Unknown values keep
// the default, so a typo cannot silence the failure lines.
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(s) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	}
	return defaultLevel
}

// Default returns the process-wide operational logger.
func Default() *slog.Logger { return logger }

// Level returns the level the process-wide logger was built from.
func Level() slog.Level { return level }

// Swap replaces the process-wide logger and returns a func restoring it.
func Swap(l *slog.Logger) func() {
	old := logger
	logger = l
	return func() { logger = old }
}

// Errorf, Warnf, Infof and Debugf log one line at that severity, printf
// style. They also keep the signature of the existing log injection points
// (ghactions Client.Logf, capacity Manager.Log, mergeq obs ErrLog), which
// gain a level without any other change in behavior.
func Errorf(format string, args ...any) { logger.Error(fmt.Sprintf(format, args...)) }

func Warnf(format string, args ...any) { logger.Warn(fmt.Sprintf(format, args...)) }

func Infof(format string, args ...any) { logger.Info(fmt.Sprintf(format, args...)) }

func Debugf(format string, args ...any) { logger.Debug(fmt.Sprintf(format, args...)) }
