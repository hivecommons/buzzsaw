package forges

import (
	"testing"
)

// ResolveToken is the queue side of the shared ghtoken contract: on GitHub
// without -token-env it reads GITHUB_TOKEN, then GH_TOKEN (the README
// quickstart's variable), then gh auth token; an explicit -token-env and the
// other forges read exactly one variable.
func TestResolveToken(t *testing.T) {
	cases := []struct {
		name, forge, env string
		vars             map[string]string
		wantTok, wantSrc string
		wantErr          bool
	}{
		{name: "github prefers the workflow token", forge: GitHub,
			vars:    map[string]string{"GITHUB_TOKEN": "wf", "GH_TOKEN": "gh"},
			wantTok: "wf", wantSrc: "GITHUB_TOKEN"},
		{name: "github falls back to GH_TOKEN", forge: "",
			vars:    map[string]string{"GH_TOKEN": "gh"},
			wantTok: "gh", wantSrc: "GH_TOKEN"},
		{name: "github with nothing set reports an error", forge: GitHub, wantErr: true},
		{name: "explicit token-env is read as is", forge: GitHub, env: "BOT_TOKEN",
			vars:    map[string]string{"BOT_TOKEN": "bot", "GITHUB_TOKEN": "wf"},
			wantTok: "bot", wantSrc: "BOT_TOKEN"},
		{name: "explicit token-env does not fall back", forge: GitHub, env: "BOT_TOKEN",
			vars: map[string]string{"GH_TOKEN": "gh"}, wantErr: true},
		{name: "forgejo reads its own variable only", forge: Forgejo,
			vars:    map[string]string{"FORGEJO_TOKEN": "fj", "GH_TOKEN": "gh"},
			wantTok: "fj", wantSrc: "FORGEJO_TOKEN"},
		{name: "gitlab without its variable reports an error", forge: GitLab,
			vars: map[string]string{"GITHUB_TOKEN": "wf"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// An empty PATH keeps the gh auth token fallback from finding a
			// real gh and its stored credentials.
			t.Setenv("PATH", t.TempDir())
			for _, k := range []string{"GITHUB_TOKEN", "GH_TOKEN", "BOT_TOKEN", "FORGEJO_TOKEN", "GITLAB_TOKEN"} {
				t.Setenv(k, tc.vars[k])
			}
			tok, src, err := ResolveToken(tc.forge, tc.env)
			if tc.wantErr {
				if err == nil || tok != "" {
					t.Fatalf("ResolveToken = %q, %v; want no token and an error", tok, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if tok != tc.wantTok || src != tc.wantSrc {
				t.Fatalf("ResolveToken = %q from %q, want %q from %q", tok, src, tc.wantTok, tc.wantSrc)
			}
		})
	}
}
