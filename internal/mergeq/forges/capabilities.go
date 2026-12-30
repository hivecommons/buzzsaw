package forges

import (
	"fmt"
	"strings"
)

// Capabilities records which Buzzsaw subsystems a forge serves. The
// registry below is the single source of the forge flag surface: the
// unstick and loop commands derive their --forge help text and flag
// validation from it, and the tekton backend's PR source validation reads
// it too, so the names a flag advertises and the names the code behind it
// accepts cannot drift apart (they did: unstick advertised every queue
// forge and rejected all but GitHub at runtime).
type Capabilities struct {
	// Queue: the merge queue (buzzsaw queue run, shadow and report; Open).
	Queue bool
	// Unstick: PR triage (buzzsaw unstick). Loop implies Unstick: the loop
	// runs unstick rounds on the same adapter.
	Unstick bool
	// Loop: the supervised triage loop (buzzsaw loop).
	Loop bool
	// PRSource: PR state for the tekton CI backend (measure, diagnose and
	// serve with --adapter tekton, selected with --pr-source).
	PRSource bool
}

// caps maps every forge in Names() to the subsystems it serves.
var caps = map[string]Capabilities{
	GitHub:  {Queue: true, Unstick: true, Loop: true, PRSource: true},
	Forgejo: {Queue: true, PRSource: true},
	Gitea:   {Queue: true, PRSource: true},
	GitLab:  {Queue: true},
}

// Lookup returns the capabilities of forge name; the default forge (an
// empty name) is GitHub, as in Open. ok is false for a name outside the
// registry.
func Lookup(name string) (c Capabilities, ok bool) {
	if name == "" {
		name = GitHub
	}
	c, ok = caps[strings.ToLower(name)]
	return c, ok
}

// NamesFor lists, in Names() order, the forges that serve every capability
// need names. A command derives its --forge help text from it, so the flag
// lists what the command honors and nothing else.
func NamesFor(need Capabilities) []string {
	var names []string
	for _, n := range Names() {
		if caps[n].serves(need) {
			names = append(names, n)
		}
	}
	return names
}

// serves reports whether c covers every capability need names.
func (c Capabilities) serves(need Capabilities) bool {
	return (!need.Queue || c.Queue) && (!need.Unstick || c.Unstick) &&
		(!need.Loop || c.Loop) && (!need.PRSource || c.PRSource)
}

// Check validates a --forge value for the subsystem named what (for
// example "unstick"), which needs the capabilities need names. A forge the
// registry knows but the subsystem does not serve fails naming the forges
// that do serve it, plus the merge queue when the forge runs there, since
// that is the command the mistyped flag belongs to; a name outside the
// registry fails listing every registry name. nil means the forge serves
// the subsystem.
func Check(name, what string, need Capabilities) error {
	c, ok := Lookup(name)
	if !ok {
		return fmt.Errorf("unknown --forge %q (want one of %s)", name, strings.Join(Names(), ", "))
	}
	if c.serves(need) {
		return nil
	}
	err := fmt.Errorf("--forge %s is not supported by %s yet (supported: %s)", name, what, strings.Join(NamesFor(need), ", "))
	if c.Queue {
		err = fmt.Errorf("%s; the merge queue supports it", err)
	}
	return err
}
