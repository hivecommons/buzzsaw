package citrigger_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/mergeq/citrigger"
)

func TestWebhookSignsAndPostsTarget(t *testing.T) {
	secret := []byte("s3cret")
	var got citrigger.Target
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		m := hmac.New(sha256.New, secret)
		m.Write(b)
		if r.Header.Get("X-Buzzsaw-Signature-256") != "sha256="+hex.EncodeToString(m.Sum(nil)) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.Unmarshal(b, &got)
	}))
	defer srv.Close()
	err := citrigger.Webhook{URL: srv.URL, Secret: secret}.Trigger(context.Background(), citrigger.Target{Ref: "r", SHA: "abc", PRs: []int{7}})
	if err != nil || got.SHA != "abc" || got.PRs[0] != 7 {
		t.Fatalf("err=%v got=%+v", err, got)
	}
	if err := (citrigger.Webhook{URL: srv.URL, Secret: []byte("wrong")}).Trigger(context.Background(), citrigger.Target{}); err == nil {
		t.Fatal("a rejected webhook must surface as an error")
	}
}

func TestGitHubActionsDispatchesWorkflow(t *testing.T) {
	var path, auth string
	var body struct {
		Ref    string            `json:"ref"`
		Inputs map[string]string `json:"inputs"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, auth = r.URL.Path, r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	g := citrigger.GitHubActions{Owner: "o", Repo: "r", Workflow: "ci.yml", Token: "tok", BaseURL: srv.URL}
	if err := g.Trigger(context.Background(), citrigger.Target{Ref: "buzzsaw/queue/t1", SHA: "abc", Base: "main", PRs: []int{1, 2}}); err != nil {
		t.Fatal(err)
	}
	if path != "/repos/o/r/actions/workflows/ci.yml/dispatches" || auth != "Bearer tok" ||
		body.Ref != "buzzsaw/queue/t1" || body.Inputs["sha"] != "abc" || body.Inputs["prs"] != "[1,2]" {
		t.Fatalf("path=%s auth=%s body=%+v", path, auth, body)
	}
	if err := (citrigger.GitHubActions{}).Trigger(context.Background(), citrigger.Target{}); err == nil {
		t.Fatal("missing config must error")
	}
}

func TestGitHubActionsSurfacesHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) }))
	defer srv.Close()
	g := citrigger.GitHubActions{Owner: "o", Repo: "r", Workflow: "ci.yml", BaseURL: srv.URL}
	if err := g.Trigger(context.Background(), citrigger.Target{}); err == nil {
		t.Fatal("404 must surface as an error")
	}
}

// A non-2xx dispatch quotes a bounded prefix of the response body, so the
// host's reason (a workflow that does not declare workflow_dispatch, a
// missing input, an unknown ref) reaches the tick's error log instead of only
// the status line.
func TestNon2xxQuotesBoundedBodyReason(t *testing.T) {
	triggers := []struct {
		name  string
		build func(url string) citrigger.Trigger
	}{
		{"github-actions", func(u string) citrigger.Trigger {
			return citrigger.GitHubActions{Owner: "o", Repo: "r", Workflow: "ci.yml", BaseURL: u}
		}},
		{"tekton", func(u string) citrigger.Trigger {
			return citrigger.Tekton{URL: u, Repo: "o/r"}
		}},
	}
	responses := []struct {
		name   string
		status int
		body   string
		check  func(*testing.T, error)
	}{
		{"reason", http.StatusUnprocessableEntity, `{"message":"Workflow does not have 'workflow_dispatch' trigger"}`,
			func(t *testing.T, err error) {
				if !strings.Contains(err.Error(), "422") || !strings.Contains(err.Error(), "workflow_dispatch") {
					t.Fatalf("error %q, want the status and the body's reason", err)
				}
			}},
		{"bounded", http.StatusInternalServerError, strings.Repeat("x", 2000),
			func(t *testing.T, err error) {
				if n := strings.Count(err.Error(), "x"); n > 300 {
					t.Fatalf("error quotes %d body bytes, want at most 300", n)
				}
			}},
		{"empty-body", http.StatusBadGateway, "",
			func(t *testing.T, err error) {
				if strings.HasSuffix(err.Error(), ": ") {
					t.Fatalf("error %q, want the status alone on an empty body", err)
				}
			}},
	}
	for _, tr := range triggers {
		for _, rc := range responses {
			t.Run(tr.name+"/"+rc.name, func(t *testing.T) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
					w.WriteHeader(rc.status)
					_, _ = w.Write([]byte(rc.body))
				}))
				defer srv.Close()
				err := tr.build(srv.URL).Trigger(context.Background(), citrigger.Target{Ref: "r", SHA: "s"})
				if err == nil {
					t.Fatalf("%d must surface as an error", rc.status)
				}
				rc.check(t, err)
			})
		}
	}
}

func TestTriggerImplementations(t *testing.T) {
	var _ citrigger.Trigger = citrigger.Noop{}
	var _ citrigger.Trigger = citrigger.Webhook{}
	var _ citrigger.Trigger = citrigger.GitHubActions{}
	var _ citrigger.Trigger = citrigger.Tekton{}
}
