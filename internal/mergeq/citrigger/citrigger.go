// Package citrigger abstracts how CI is told to build a temporary ref. Most CI
// systems start on push to the temp branch (GitHub Actions, GitLab CI, Forgejo
// Actions, Tekton Pipelines as Code), so Noop is the default. Webhook covers
// systems that need an explicit call (Tekton EventListener, Jenkins, custom).
package citrigger

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Target identifies what to build.
type Target struct {
	Ref  string `json:"ref"`
	SHA  string `json:"sha"`
	Base string `json:"base"`
	PRs  []int  `json:"prs"`
}

// Trigger starts CI for a target.
type Trigger interface {
	Trigger(ctx context.Context, t Target) error
}

// Noop relies on push-triggered CI.
type Noop struct{}

func (Noop) Trigger(context.Context, Target) error { return nil }

const (
	signatureHeader = "X-Buzzsaw-Signature-256"
	webhookTimeout  = 15 * time.Second
	maxErrBody      = 300
	redactedCred    = "[redacted]"
)

// statusError reports a non-2xx dispatch response, quoting a bounded prefix of
// the body so the host's reason (a workflow that does not declare
// workflow_dispatch, a missing input, an unknown ref) reaches the tick's error
// log instead of only the status line. cred lists the credentials the adapter
// sent with the request; each is redacted first, because a misbehaving endpoint
// can echo what it was given. The GitLab adapter passes the body up unread
// instead: its host can quote the private token in prose, which no list of
// known values can redact.
func statusError(what string, resp *http.Response, cred ...string) error {
	b, rerr := io.ReadAll(io.LimitReader(resp.Body, maxErrBody))
	msg := strings.TrimSpace(string(b))
	for _, c := range cred {
		if c != "" {
			msg = strings.ReplaceAll(msg, c, redactedCred)
		}
	}
	if rerr != nil || msg == "" {
		return fmt.Errorf("citrigger: %s returned %s", what, resp.Status)
	}
	return fmt.Errorf("citrigger: %s returned %s: %s", what, resp.Status, msg)
}

// Webhook POSTs the target as JSON, signed with HMAC-SHA256 when Secret is set.
type Webhook struct {
	URL    string
	Secret []byte
	Client *http.Client
}

func (w Webhook) Trigger(ctx context.Context, t Target) error {
	if t.PRs == nil {
		t.PRs = []int{}
	}
	body, err := json.Marshal(t)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if len(w.Secret) > 0 {
		m := hmac.New(sha256.New, w.Secret)
		m.Write(body)
		req.Header.Set(signatureHeader, "sha256="+hex.EncodeToString(m.Sum(nil)))
	}
	c := w.Client
	if c == nil {
		c = &http.Client{Timeout: webhookTimeout}
	}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("citrigger: webhook returned %s", resp.Status)
	}
	return nil
}
