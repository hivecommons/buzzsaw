package forges_test

import (
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/mergeq/forges"
)

// TestNamesFor pins the flag surface each subsystem derives from the
// capability registry: the merge queue keeps every forge, unstick and loop
// keep GitHub only, and the PR source keeps the forges whose PR state the
// tekton backend can read.
func TestNamesFor(t *testing.T) {
	for _, tt := range []struct {
		need forges.Capabilities
		want string
	}{
		{forges.Capabilities{Queue: true}, "github,forgejo,gitea,gitlab"},
		{forges.Capabilities{Unstick: true}, "github"},
		{forges.Capabilities{Loop: true}, "github"},
		{forges.Capabilities{PRSource: true}, "github,forgejo,gitea"},
	} {
		if got := strings.Join(forges.NamesFor(tt.need), ","); got != tt.want {
			t.Errorf("NamesFor(%+v) = %q, want %q", tt.need, got, tt.want)
		}
	}
}

// TestLookup covers the registry read itself: the empty name is the
// GitHub default, names match without case, and a name outside the
// registry reports false rather than zero-value capabilities.
func TestLookup(t *testing.T) {
	for _, tt := range []struct {
		name string
		ok   bool
		want forges.Capabilities
	}{
		{"", true, forges.Capabilities{Queue: true, Unstick: true, Loop: true, PRSource: true}},
		{"GitHub", true, forges.Capabilities{Queue: true, Unstick: true, Loop: true, PRSource: true}},
		{"gitlab", true, forges.Capabilities{Queue: true}},
		{"sourcehut", false, forges.Capabilities{}},
	} {
		c, ok := forges.Lookup(tt.name)
		if ok != tt.ok || c != tt.want {
			t.Errorf("Lookup(%q) = %+v, %v; want %+v, %v", tt.name, c, ok, tt.want, tt.ok)
		}
	}
}

// TestCheck pins the rejection a command prints for a forge it cannot
// serve: the error names the forges that do serve the subsystem and points
// at the merge queue when the forge runs there, and an unknown name lists
// the whole registry. A forge that serves the subsystem passes.
func TestCheck(t *testing.T) {
	for _, tt := range []struct {
		name    string
		what    string
		need    forges.Capabilities
		wantErr string
	}{
		{"gitlab", "unstick", forges.Capabilities{Unstick: true},
			"--forge gitlab is not supported by unstick yet (supported: github); the merge queue supports it"},
		{"forgejo", "loop", forges.Capabilities{Loop: true},
			"--forge forgejo is not supported by loop yet (supported: github); the merge queue supports it"},
		{"sourcehut", "unstick", forges.Capabilities{Unstick: true},
			`unknown --forge "sourcehut" (want one of github, forgejo, gitea, gitlab)`},
		{"github", "unstick", forges.Capabilities{Unstick: true}, ""},
		{"", "loop", forges.Capabilities{Loop: true}, ""},
	} {
		err := forges.Check(tt.name, tt.what, tt.need)
		if tt.wantErr == "" {
			if err != nil {
				t.Errorf("Check(%q, %q) = %v, want nil", tt.name, tt.what, err)
			}
			continue
		}
		if err == nil || err.Error() != tt.wantErr {
			t.Errorf("Check(%q, %q) = %v, want %q", tt.name, tt.what, err, tt.wantErr)
		}
	}
}

// TestRegistryCoversEveryName keeps Names() and the capability registry in
// step: a forge added to Names() without a registry entry would build and
// run in the merge queue while every subsystem validation rejects it as
// unknown, the exact drift this registry exists to prevent.
func TestRegistryCoversEveryName(t *testing.T) {
	for _, n := range forges.Names() {
		if _, ok := forges.Lookup(n); !ok {
			t.Errorf("forge %q is in Names() but has no capability registry entry", n)
		}
	}
}
