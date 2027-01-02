package main

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/testutil"
)

// The metrics and healthz listener closes a keep-alive connection that goes
// idle after a request, so a caller that can reach --metrics-addr cannot
// hold descriptors without bound (issue #630).
func TestServeMetricsClosesIdleConnections(t *testing.T) {
	old := metricsIdleTimeout
	metricsIdleTimeout = 100 * time.Millisecond
	t.Cleanup(func() { metricsIdleTimeout = old })

	addr := freeAddr(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	serveMetrics(ctx, addr, func(w io.Writer) { io.WriteString(w, "buzzsaw_queue_up 1\n") }, nil, io.Discard)
	awaitGet(t, addr, "/metrics", 5*time.Second)
	testutil.AssertIdleConnClosed(t, addr, "/metrics", 5*time.Second)
}
