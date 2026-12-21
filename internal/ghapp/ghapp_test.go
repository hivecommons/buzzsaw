package ghapp_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/ghapp"
)

func TestTokenIsCachedThenRefreshedBeforeExpiry(t *testing.T) {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
	var mints atomic.Int32
	var scope map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") || strings.Count(r.Header.Get("Authorization"), ".") != 2 {
			t.Errorf("want an app JWT")
		}
		switch {
		case r.URL.Path == "/repos/o/r/installation":
			_, _ = w.Write([]byte(`{"id":7}`))
		case r.URL.Path == "/app/installations/7/access_tokens":
			_ = json.NewDecoder(r.Body).Decode(&scope)
			n := mints.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "t" + string(rune('0'+n)), "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	now := time.Now()
	s, err := ghapp.New(ghapp.Config{AppID: 1, Repo: "o/r", Key: pemKey, BaseURL: srv.URL,
		Permissions: map[string]string{"contents": "write"}, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, _ := s.Token(ctx)
	b, _ := s.Token(ctx)
	if a != b || mints.Load() != 1 {
		t.Fatalf("second call must reuse the token: %q %q mints=%d", a, b, mints.Load())
	}
	if repos, _ := scope["repositories"].([]any); len(repos) != 1 || repos[0] != "r" {
		t.Fatalf("token must be scoped to the repository: %v", scope)
	}
	now = now.Add(55 * time.Minute)
	if c, _ := s.Token(ctx); c == a || mints.Load() != 2 {
		t.Fatalf("a token near expiry must be renewed: %q mints=%d", c, mints.Load())
	}
}

func TestMintFailureIsClassifiedCountedAndLogged(t *testing.T) {
	k, _ := rsa.GenerateKey(rand.Reader, 2048)
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
	var status atomic.Int32
	status.Store(401)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := int(status.Load()); code != 200 {
			w.WriteHeader(code)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"token": "t", "expires_at": time.Now().Add(time.Hour).UTC().Format(time.RFC3339)})
	}))
	defer srv.Close()
	var logs []string
	s, err := ghapp.New(ghapp.Config{AppID: 1, InstallationID: 7, Repo: "o/r", Key: pemKey, BaseURL: srv.URL,
		Log: func(f string, a ...any) { logs = append(logs, f) }})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, code := range []int32{401, 403, 404} {
		status.Store(code)
		if _, err := s.Token(ctx); !errors.Is(err, ghapp.ErrCredential) {
			t.Fatalf("HTTP %d must be ErrCredential, got %v", code, err)
		}
	}
	status.Store(500)
	if _, err := s.Token(ctx); err == nil || errors.Is(err, ghapp.ErrCredential) {
		t.Fatalf("a 5xx is transient, got %v", err)
	}
	if len(logs) != 1 {
		t.Fatalf("only the first failure is logged, got %d lines", len(logs))
	}
	status.Store(200)
	if _, err := s.Token(ctx); err != nil {
		t.Fatal(err)
	}
	if len(logs) != 2 {
		t.Fatalf("recovery must be logged once, got %d lines", len(logs))
	}
	var sb strings.Builder
	ghapp.WriteMetrics(&sb)
	out := sb.String()
	for _, want := range []string{`buzzsaw_token_mints_total{result="ok"}`, `buzzsaw_token_mints_total{result="error"}`, "buzzsaw_token_expiry_seconds "} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q:\n%s", want, out)
		}
	}
}
