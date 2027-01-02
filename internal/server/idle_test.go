package server

import (
	"context"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/testutil"
)

// Serve closes a keep-alive connection that goes idle after a request, so an
// unauthenticated caller cannot hold descriptors by sending one cheap request
// and then nothing (issue #630).
func TestServeClosesIdleConnections(t *testing.T) {
	old := idleTimeout
	idleTimeout = 100 * time.Millisecond
	t.Cleanup(func() { idleTimeout = old })

	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot listen: %v", err)
	}
	addr := l.Addr().String()
	l.Close()
	// Any response will do: the test is about the connection afterwards.
	h := http.NotFoundHandler()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, addr, h) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := net.Dial("tcp", addr)
		if err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server never listened: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	testutil.AssertIdleConnClosed(t, addr, "/healthz", 5*time.Second)
}

// The API server sets every connection timeout, the idle one included.
func TestNewHTTPServerTimeouts(t *testing.T) {
	srv := newHTTPServer("", http.NotFoundHandler())
	for _, tc := range []struct {
		name      string
		got, want time.Duration
	}{
		{"ReadHeaderTimeout", srv.ReadHeaderTimeout, readTimeout},
		{"WriteTimeout", srv.WriteTimeout, writeTimeout},
		{"IdleTimeout", srv.IdleTimeout, idleTimeout},
	} {
		if tc.got != tc.want || tc.got <= 0 {
			t.Errorf("%s = %v, want %v (positive)", tc.name, tc.got, tc.want)
		}
	}
}
