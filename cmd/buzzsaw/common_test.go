package main

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// TestSignalContextCatchesSIGTERM pins the rollout path: Kubernetes sends
// SIGTERM on every image rollout, node drain and eviction, and the command
// context must be cancelled by it so serve drains in-flight requests instead
// of the runtime's default immediate exit.
func TestSignalContextCatchesSIGTERM(t *testing.T) {
	ctx, stop := signalContext()
	defer stop()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("SIGTERM did not cancel the command context")
	}
}
