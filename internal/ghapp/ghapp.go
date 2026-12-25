// Package ghapp mints GitHub App installation tokens from the App's private
// key and refreshes them before they expire, so a long-running process can use
// the App's own rate-limit budget instead of a human token.
package ghapp

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrCredential marks a failure that retrying will not fix: GitHub answered
// 401, 403 or 404 on an installation endpoint (rotated or wrong App key,
// suspended or uninstalled installation). Test with errors.Is.
var ErrCredential = errors.New("ghapp: credential rejected")

// Process-wide mint series, exposed by WriteMetrics.
var (
	mintsOK     atomic.Int64
	mintsErr    atomic.Int64
	expiryNanos atomic.Int64 // unix nanoseconds of the cached token expiry; 0 when unset
)

const (
	defaultBaseURL = "https://api.github.com"
	jwtLifetime    = 9 * time.Minute
	jwtSkew        = time.Minute
	// refreshBefore renews a token this long before it expires.
	refreshBefore = 10 * time.Minute
	httpTimeout   = 30 * time.Second
	maxBody       = 300
)

// Config identifies the App and the narrowest token it should mint.
type Config struct {
	AppID          int64
	InstallationID int64  // 0: discover from Repo
	Repo           string // owner/name; the token is scoped to this repository
	// Permissions narrows the token, for example {"contents":"write"}. Nil keeps the installation's.
	Permissions map[string]string
	BaseURL     string
	Key         []byte // PEM, PKCS1 or PKCS8
	HTTPClient  *http.Client
	Now         func() time.Time
	// Log, when set, receives the first mint failure and the first success
	// after a failure.
	Log func(format string, args ...any)
}

// Source returns a valid installation token, minting a new one when needed.
type Source struct {
	c       Config
	key     *rsa.PrivateKey
	mu      sync.Mutex
	token   string
	expires time.Time
	failing bool
}

// New parses the key.
func New(c Config) (*Source, error) {
	if c.AppID == 0 {
		return nil, errors.New("ghapp: app id is required")
	}
	if c.Repo == "" || !strings.Contains(c.Repo, "/") {
		return nil, errors.New("ghapp: repo must be OWNER/REPO")
	}
	key, err := parseKey(c.Key)
	if err != nil {
		return nil, err
	}
	if c.BaseURL == "" {
		c.BaseURL = defaultBaseURL
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	if c.HTTPClient == nil {
		c.HTTPClient = &http.Client{Timeout: httpTimeout}
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	return &Source{c: c, key: key}, nil
}

func parseKey(pemBytes []byte) (*rsa.PrivateKey, error) {
	blk, _ := pem.Decode(pemBytes)
	if blk == nil {
		return nil, errors.New("ghapp: key is not PEM")
	}
	if k, err := x509.ParsePKCS1PrivateKey(blk.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(blk.Bytes)
	if err != nil {
		return nil, errors.New("ghapp: unsupported private key")
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("ghapp: key is not RSA")
	}
	return rk, nil
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (s *Source) appJWT() (string, error) {
	now := s.c.Now()
	hdr, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	pl, _ := json.Marshal(map[string]any{"iat": now.Add(-jwtSkew).Unix(), "exp": now.Add(jwtLifetime).Unix(), "iss": s.c.AppID})
	msg := b64(hdr) + "." + b64(pl)
	sum := sha256.Sum256([]byte(msg))
	sig, err := rsa.SignPKCS1v15(rand.Reader, s.key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return msg + "." + b64(sig), nil
}

func (s *Source) call(ctx context.Context, jwt, method, path string, in, out any) error {
	var rd io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, s.c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+jwt)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := s.c.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		err := fmt.Errorf("ghapp: %s %s: HTTP %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(body[:min(len(body), maxBody)])))
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
			return fmt.Errorf("%w: %w", ErrCredential, err)
		}
		return err
	}
	return json.Unmarshal(body, out)
}

// Token returns a token valid for at least refreshBefore, minting one if
// needed. A failed early renewal serves the still-valid cached token: the
// refreshBefore margin exists to absorb exactly that transient failure. A
// credential error, or any failure once the cached token has expired, is
// returned.
func (s *Source) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.token != "" && s.c.Now().Add(refreshBefore).Before(s.expires) {
		return s.token, nil
	}
	tok, err := s.mint(ctx)
	if err != nil {
		mintsErr.Add(1)
		if !s.failing && s.c.Log != nil {
			s.c.Log("ghapp: installation token mint failed: %v", err)
		}
		s.failing = true
		if !errors.Is(err, ErrCredential) && s.token != "" && s.c.Now().Before(s.expires) {
			return s.token, nil
		}
		return "", err
	}
	mintsOK.Add(1)
	if s.failing && s.c.Log != nil {
		s.c.Log("ghapp: installation token mint recovered")
	}
	s.failing = false
	return tok, nil
}

// mint discovers the installation if needed and mints a fresh token.
func (s *Source) mint(ctx context.Context) (string, error) {
	jwt, err := s.appJWT()
	if err != nil {
		return "", err
	}
	if s.c.InstallationID == 0 {
		var inst struct {
			ID int64 `json:"id"`
		}
		if err := s.call(ctx, jwt, http.MethodGet, "/repos/"+s.c.Repo+"/installation", nil, &inst); err != nil {
			return "", err
		}
		s.c.InstallationID = inst.ID
	}
	req := map[string]any{"repositories": []string{s.c.Repo[strings.Index(s.c.Repo, "/")+1:]}}
	if s.c.Permissions != nil {
		req["permissions"] = s.c.Permissions
	}
	var out struct {
		Token     string    `json:"token"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := s.call(ctx, jwt, http.MethodPost, fmt.Sprintf("/app/installations/%d/access_tokens", s.c.InstallationID), req, &out); err != nil {
		return "", err
	}
	if out.Token == "" {
		return "", errors.New("ghapp: empty installation token")
	}
	s.token, s.expires = out.Token, out.ExpiresAt
	expiryNanos.Store(out.ExpiresAt.UnixNano())
	return s.token, nil
}

// WriteMetrics emits the mint counters and the cached token expiry gauge. It
// writes nothing until a token has been requested. The gauge is seconds until
// expiry, negative when no token is cached.
func WriteMetrics(w io.Writer) {
	ok, bad := mintsOK.Load(), mintsErr.Load()
	if ok+bad == 0 {
		return
	}
	fmt.Fprintln(w, "# HELP buzzsaw_token_mints_total GitHub App installation token mint attempts by result.")
	fmt.Fprintln(w, "# TYPE buzzsaw_token_mints_total counter")
	fmt.Fprintf(w, "buzzsaw_token_mints_total{result=\"ok\"} %d\n", ok)
	fmt.Fprintf(w, "buzzsaw_token_mints_total{result=\"error\"} %d\n", bad)
	left := -1.0
	if n := expiryNanos.Load(); n != 0 {
		left = time.Until(time.Unix(0, n)).Seconds()
	}
	fmt.Fprintln(w, "# HELP buzzsaw_token_expiry_seconds Seconds until the cached installation token expires (measured at exposition; negative when unset).")
	fmt.Fprintln(w, "# TYPE buzzsaw_token_expiry_seconds gauge")
	fmt.Fprintf(w, "buzzsaw_token_expiry_seconds %.0f\n", left)
}
