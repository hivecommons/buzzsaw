package ghtoken

import (
	"errors"
	"strings"
	"testing"
)

func TestResolve(t *testing.T) {
	errGH := errors.New("gh: not logged in")
	cases := []struct {
		name       string
		env        map[string]string
		order      []string
		ghOut      string
		ghErr      error
		wantTok    string
		wantSource string
		wantErr    string
	}{
		{name: "first variable wins", env: map[string]string{GitHubTokenEnv: "wf", GHTokenEnv: "gh"},
			order: []string{GitHubTokenEnv, GHTokenEnv}, wantTok: "wf", wantSource: GitHubTokenEnv},
		{name: "caller order decides", env: map[string]string{GitHubTokenEnv: "wf", GHTokenEnv: "gh"},
			order: []string{GHTokenEnv}, wantTok: "gh", wantSource: GHTokenEnv},
		{name: "blank variable is skipped", env: map[string]string{GitHubTokenEnv: "  ", GHTokenEnv: " gh\n"},
			order: []string{GitHubTokenEnv, GHTokenEnv}, wantTok: "gh", wantSource: GHTokenEnv},
		{name: "falls back to gh auth token", order: []string{GitHubTokenEnv, GHTokenEnv},
			ghOut: "stored\n", wantTok: "stored", wantSource: GHAuthSource},
		{name: "unlisted variable is ignored", env: map[string]string{GitHubTokenEnv: "wf"},
			order: []string{GHTokenEnv}, ghOut: "stored", wantTok: "stored", wantSource: GHAuthSource},
		{name: "gh fails", order: []string{GHTokenEnv}, ghErr: errGH,
			wantErr: "no GitHub token: set GH_TOKEN or run `gh auth login`"},
		{name: "gh prints nothing", order: []string{GitHubTokenEnv, GHTokenEnv}, ghOut: "\n",
			wantErr: "no GitHub token: `gh auth token` returned nothing; set GITHUB_TOKEN or GH_TOKEN or run `gh auth login`"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{GitHubTokenEnv, GHTokenEnv} {
				t.Setenv(k, tc.env[k])
			}
			orig := ghAuthToken
			t.Cleanup(func() { ghAuthToken = orig })
			ghAuthToken = func() (string, error) { return tc.ghOut, tc.ghErr }

			tok, src, err := Resolve(tc.order...)
			if tc.wantErr != "" {
				if !errors.Is(err, ErrNoToken) || err.Error() != tc.wantErr {
					t.Fatalf("err = %v, want ErrNoToken %q", err, tc.wantErr)
				}
				if tok != "" || src != "" {
					t.Fatalf("got token %q from %q alongside an error", tok, src)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tok != tc.wantTok || src != tc.wantSource {
				t.Fatalf("Resolve = %q from %q, want %q from %q", tok, src, tc.wantTok, tc.wantSource)
			}
		})
	}
}

// The gh child must not see GITHUB_TOKEN: gh prefers it over its stored
// credentials, which would make the fallback return the variable the caller
// chose to skip.
func TestGHAuthTokenStripsGitHubToken(t *testing.T) {
	dir := t.TempDir()
	writeFakeGH(t, dir, "#!/bin/sh\nprintf '%s' \"${GITHUB_TOKEN:-stripped}\"\n")
	t.Setenv("PATH", dir)
	t.Setenv(GitHubTokenEnv, "workflow")
	out, err := ghAuthToken()
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "stripped" {
		t.Fatalf("gh saw GITHUB_TOKEN=%q, want it removed", out)
	}
}
