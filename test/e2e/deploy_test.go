package e2e

import (
	"os"
	"strings"
	"testing"

	"github.com/hivecommons/buzzsaw/internal/server"
)

// manifestPath points at the serve manifest shipped with the repository.
const manifestPath = "../../deploy/buzzsaw-serve.yaml"

// manifestArgs extracts the buzzsaw container's args list from the serve
// manifest, so a test asserts on what the manifest actually runs.
func manifestArgs(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read %s: %v", manifestPath, err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "args: [") {
			continue
		}
		inner := strings.TrimSuffix(strings.TrimPrefix(trimmed, "args: ["), "]")
		var args []string
		for _, field := range strings.Split(inner, ",") {
			args = append(args, strings.Trim(strings.TrimSpace(field), `"`))
		}
		return args
	}
	t.Fatalf("%s: no inline args list found", manifestPath)
	return nil
}

// TestServeManifestConfiguresRepo guards the readiness probe contract: serve
// with no --repo configures zero repos, pins no panel and answers /readyz
// with 200 unconditionally, so the manifest's readinessProbe can never fail
// and a pod whose token is revoked or misconfigured from the start still
// reports ready (#281). The manifest must pass --repo with a value that
// survives the same validation serve applies at startup, so a placeholder
// left in the file fails here instead of crash-looping the pod.
func TestServeManifestConfiguresRepo(t *testing.T) {
	args := manifestArgs(t)
	repo := ""
	for i, a := range args {
		if a == "--repo" {
			if i+1 >= len(args) {
				t.Fatalf("manifest args end at --repo with no value: %v", args)
			}
			repo = args[i+1]
			break
		}
	}
	if repo == "" {
		t.Fatalf("%s runs serve without --repo; /readyz cannot fail", manifestPath)
	}
	configured, err := server.ParseRepos(repo)
	if err != nil {
		t.Fatalf("manifest --repo %q fails serve's own validation: %v", repo, err)
	}
	if len(configured) == 0 {
		t.Fatalf("manifest --repo %q configures no repos", repo)
	}
}
