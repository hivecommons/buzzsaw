package gitlab_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
	"github.com/hivecommons/buzzsaw/internal/mergeq/gitlab"
)

// wantMergeRetries mirrors the adapter's mergeRetries budget, and
// statusCheckingRaw the merge status that never settles; both are unexported
// in the package under test.
const (
	wantMergeRetries  = 3
	statusCheckingRaw = "checking"
)

// logLines collects the diagnostics lines Config.Log receives. Every call
// site runs on the test goroutine, so it needs no lock.
type logLines []string

func (l *logLines) logf(format string, args ...any) { *l = append(*l, fmt.Sprintf(format, args...)) }

// newLogged is newScripted with the diagnostics log captured and, when
// mergeStatus is non-zero, every merge PUT refused with it.
func newLogged(t *testing.T, status, mergeErr string, mergeStatus int) (*gitlab.Forge, *logLines) {
	t.Helper()
	s := &scripted{status: status, mergeErr: mergeErr, mergeStatus: mergeStatus}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	logs := &logLines{}
	return gitlab.New(gitlab.Config{BaseURL: srv.URL + "/api/v4", Repo: "g/p",
		RetryPause: time.Millisecond, Log: logs.logf}), logs
}

// A merge the host keeps refusing is retried once per round, each round
// counted and logged, before it surfaces as a conflict.
func TestRefusedMergeRoundsAreCountedAndLogged(t *testing.T) {
	gl, logs := newLogged(t, "mergeable", "", http.StatusMethodNotAllowed)
	_, err := gl.CreateTempRef(context.Background(), "buzzsaw/queue/x", baseTip, []forge.PR{{Number: 2, HeadSHA: memberSHA}})
	var ce *forge.ConflictError
	if !errors.As(err, &ce) || ce.PR != 2 {
		t.Fatalf("want ConflictError for PR 2, got %v", err)
	}
	if got := gl.RetryStats().NotFoundRetries; got != wantMergeRetries {
		t.Fatalf("refused merge retries = %d, want %d", got, wantMergeRetries)
	}
	lines := *logs
	if len(lines) != wantMergeRetries {
		t.Fatalf("logged %d lines, want one per retry round:\n%s", len(lines), strings.Join(lines, "\n"))
	}
	for i, line := range lines {
		if !strings.Contains(line, "refused") || !strings.Contains(line, fmt.Sprintf("round %d of %d", i+1, wantMergeRetries)) {
			t.Fatalf("line %d = %q, want the refusal and the round", i, line)
		}
	}
}

// A mergeability check that never settles burns the poll budget in plain
// sight: the exhausted budget is counted and logged once, and the terminal
// error still names the status.
func TestExhaustedPollBudgetIsCountedAndLogged(t *testing.T) {
	gl, logs := newLogged(t, statusCheckingRaw, "", 0)
	_, err := gl.CreateTempRef(context.Background(), "buzzsaw/queue/x", baseTip, []forge.PR{{Number: 2, HeadSHA: memberSHA}})
	if err == nil || !strings.Contains(err.Error(), statusCheckingRaw) {
		t.Fatalf("want a cannot-be-merged error naming %q, got %v", statusCheckingRaw, err)
	}
	if got := gl.RetryStats().NotFoundExhausted; got != 1 {
		t.Fatalf("exhausted poll budgets = %d, want 1", got)
	}
	lines := *logs
	if len(lines) != 1 || !strings.Contains(lines[0], "mergeability") || !strings.Contains(lines[0], statusCheckingRaw) {
		t.Fatalf("logged %q, want one line naming the poll budget and the status", lines)
	}
}

// A 429 with Retry-After is waited out before the next request, instead of
// failing every tick and retrying at the poll interval against a host that
// asked the queue to back off.
func TestThrottleWaitHonorsRetryAfter(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"commit":{"id":"abc"}}`))
	}))
	defer srv.Close()
	gl := gitlab.New(gitlab.Config{BaseURL: srv.URL + "/api/v4", Repo: "g/p"})
	ctx := context.Background()
	if _, err := gl.BaseTip(ctx, "main"); err == nil {
		t.Fatal("first call is throttled")
	}
	start := time.Now()
	if tip, err := gl.BaseTip(ctx, "main"); err != nil || tip != "abc" {
		t.Fatalf("%q %v", tip, err)
	}
	if time.Since(start) < 500*time.Millisecond {
		t.Fatal("second call must wait out the Retry-After instead of hitting the API at once")
	}
}

// A throttle wait long enough to look like a stall is announced before it
// blocks; a short one is normal pacing and logs nothing. The context cuts
// each wait short.
func TestThrottleWaitLogging(t *testing.T) {
	cases := []struct {
		name       string
		retryAfter string
		wantLine   bool
	}{
		{name: "wait above threshold logs one line", retryAfter: "3600", wantLine: true},
		{name: "short wait is normal pacing and logs nothing", retryAfter: "1", wantLine: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var lines []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", tc.retryAfter)
				w.WriteHeader(http.StatusTooManyRequests)
			}))
			defer srv.Close()
			gl := gitlab.New(gitlab.Config{BaseURL: srv.URL + "/api/v4", Repo: "g/p",
				Log: func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }})
			if _, err := gl.BaseTip(context.Background(), "main"); err == nil {
				t.Fatal("first call is throttled")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			if _, err := gl.BaseTip(ctx, "main"); err == nil {
				t.Fatal("second call must wait out the Retry-After")
			}
			if !tc.wantLine {
				if len(lines) != 0 {
					t.Fatalf("short wait logged %q, want nothing", lines)
				}
				return
			}
			if len(lines) != 1 || !strings.Contains(lines[0], "throttling") {
				t.Fatalf("logged %q, want one line naming the throttle wait", lines)
			}
		})
	}
}
