package forges_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forge"
	"github.com/hivecommons/buzzsaw/internal/mergeq/forges"
	"github.com/hivecommons/buzzsaw/internal/mergeq/policy"
)

func TestOpenSelectsAdapter(t *testing.T) {
	t.Setenv(forges.URLEnv, "")
	cases := []struct {
		forge, url, kind string
		wantErr          bool
	}{
		{"", "", "github", false},
		{"github", "", "github", false},
		{"forgejo", "https://h/api/v1", "forgejo", false},
		{"gitea", "https://h/api/v1", "gitea", false},
		{"gitlab", "", "gitlab", false},
		{"forgejo", "", "", true},
		{"bitbucket", "https://h", "", true},
	}
	for _, c := range cases {
		f, err := forges.Open(forges.Options{Forge: c.forge, Repo: "o/r", APIURL: c.url})
		if (err != nil) != c.wantErr || (err == nil && f.Kind() != c.kind) {
			t.Errorf("Open(%q, %q) = %v, %v; want kind %q err %v", c.forge, c.url, f, err, c.kind, c.wantErr)
		}
	}
}

func TestEnvSuppliesSelfHostedURL(t *testing.T) {
	t.Setenv(forges.URLEnv, "https://git.example.com/api/v1")
	if _, err := forges.Open(forges.Options{Forge: "gitea", Repo: "o/r"}); err != nil {
		t.Fatal(err)
	}
}

// TestOpenRejectsForgeSpecificOptions pins the contract issue #589 reports:
// a per-forge field set for a forge that ignores it is a usage error naming
// the flag and the forges that honor it, mirroring the -app-id and CheckFlag
// style, never a silent drop. The zero value of every field stays valid on
// every forge, so an unset field keeps meaning "forge default".
func TestOpenRejectsForgeSpecificOptions(t *testing.T) {
	cases := []struct {
		name    string
		honored []string
		set     func(*forges.Options)
		wantErr string
	}{
		{"ExcludeBranches", []string{forges.GitHub}, func(o *forges.Options) { o.ExcludeBranches = []string{"sync/"} },
			"-exclude-branches is GitHub only"},
		{"AllowForks", []string{forges.GitHub}, func(o *forges.Options) { o.AllowForks = true },
			"-allow-forks is GitHub only"},
		{"TokenSource", []string{forges.GitHub}, func(o *forges.Options) {
			o.TokenSource = func(context.Context) (string, error) { return "", nil }
		}, "TokenSource is GitHub only"},
		{"ListCacheTTL", []string{forges.Forgejo, forges.Gitea}, func(o *forges.Options) { o.ListCacheTTL = time.Minute },
			"-list-cache is Forgejo and Gitea only"},
		{"GitMerge", []string{forges.Forgejo, forges.Gitea}, func(o *forges.Options) { o.GitMerge = true },
			"-git-merge is Forgejo and Gitea only"},
	}
	for _, forgeName := range forges.Names() {
		if _, err := forges.Open(forges.Options{Forge: forgeName, Repo: "o/r", APIURL: "https://h/api/v1"}); err != nil {
			t.Errorf("Open(%s) with only forge-independent options: %v", forgeName, err)
		}
		for _, c := range cases {
			var o forges.Options
			c.set(&o)
			o.Forge, o.Repo, o.APIURL = forgeName, "o/r", "https://h/api/v1"
			_, err := forges.Open(o)
			if slices.Contains(c.honored, forgeName) {
				if err != nil {
					t.Errorf("Open(%s) with %s set = %v; the forge honors it, want no error", forgeName, c.name, err)
				}
				continue
			}
			if err == nil || err.Error() != c.wantErr {
				t.Errorf("Open(%s) with %s set = %v; the forge ignores it, want %q", forgeName, c.name, err, c.wantErr)
			}
		}
	}
}

// The queue exposition reads the budget through forge.RateReporter, so the
// adapter Open hands out must keep implementing it (a wrapper here would
// silently drop the series).
func TestOpenGitHubAdapterReportsRateBudget(t *testing.T) {
	f, err := forges.Open(forges.Options{Forge: "github", Repo: "o/r"})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.(forge.RateReporter); !ok {
		t.Fatal("the github adapter must report its rate budget so the queue exposition carries it")
	}
}

// TestOpenGitHubHonorsAdmitAnyLabels pins the wiring issue #382 reports: the
// label flags and -label-profile resolve into policy.Labels.AdmitAny, and the
// GitHub adapter Open builds must admit on those labels like the Forgejo,
// Gitea and GitLab adapters do, instead of falling back to the queue label.
func TestOpenGitHubHonorsAdmitAnyLabels(t *testing.T) {
	labels, err := policy.Profile(policy.ProfileHive)
	if err != nil {
		t.Fatal(err)
	}
	type label struct {
		Name string `json:"name"`
	}
	type pull struct {
		Number int `json:"number"`
		Head   struct {
			SHA  string `json:"sha"`
			Ref  string `json:"ref"`
			Repo struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
		Labels []label `json:"labels"`
	}
	mk := func(n int, names ...string) pull {
		var p pull
		p.Number = n
		p.Head.SHA, p.Head.Ref, p.Head.Repo.FullName = "s", "feat/x", "o/r"
		for _, name := range names {
			p.Labels = append(p.Labels, label{Name: name})
		}
		return p
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]pull{
			mk(1, policy.HiveActionableLabel),
			mk(2, policy.HiveClaimedLabel),
			mk(3, "queue"),
		})
	}))
	defer srv.Close()
	f, err := forges.Open(forges.Options{Repo: "o/r", APIURL: srv.URL, Labels: labels})
	if err != nil {
		t.Fatal(err)
	}
	got, err := f.ListQueued(context.Background(), "main")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("the hive profile admits the stage-labelled PRs through the GitHub adapter: %+v", got)
	}
	for _, p := range got {
		if p.Number == 3 {
			t.Fatalf("a PR carrying only the queue label is not admitted under the hive profile: %+v", got)
		}
	}
}
