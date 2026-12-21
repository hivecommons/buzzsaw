package forge

import (
	"net/http"
	"strconv"
	"sync"
	"time"
)

// RateTracker remembers the request budget a host advertises in its rate-limit
// response headers, so each adapter names its two headers instead of carrying
// its own copy of the parsing and locking.
type RateTracker struct {
	remainingHeader, resetHeader string

	mu     sync.Mutex
	budget RateBudget
	known  bool
}

// NewRateTracker reads the remaining count from remainingHeader and the reset
// time (epoch seconds) from resetHeader.
func NewRateTracker(remainingHeader, resetHeader string) *RateTracker {
	return &RateTracker{remainingHeader: remainingHeader, resetHeader: resetHeader}
}

// Note records the budget carried by resp; a response without the remaining
// header leaves the last observation untouched.
func (t *RateTracker) Note(resp *http.Response) {
	n, err := strconv.Atoi(resp.Header.Get(t.remainingHeader))
	if err != nil {
		return
	}
	reset, resetErr := strconv.ParseInt(resp.Header.Get(t.resetHeader), 10, 64)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.budget.Remaining, t.known = n, true
	if resetErr == nil {
		t.budget.Reset = time.Unix(reset, 0)
	}
}

// Budget is the latest observed budget; known is false until a response has
// carried the remaining header.
func (t *RateTracker) Budget() (budget RateBudget, known bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.budget, t.known
}
