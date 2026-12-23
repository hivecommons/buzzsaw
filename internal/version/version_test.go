package version

import (
	"os"
	"strings"
	"testing"
)

func TestVersionDefaultNotEmpty(t *testing.T) {
	if Version == "" {
		t.Fatal("Version must default to a non-empty string")
	}
}

// TestImageWorkflowStampsVersion keeps the ci workflow's publish-image build step
// overriding Version with -X. Without it every published image reports the
// 0.1.0-dev default, so buzzsaw_build_info cannot tell which release is
// running (the binary is the one CI copies into the image).
func TestImageWorkflowStampsVersion(t *testing.T) {
	workflow, err := os.ReadFile("../../.github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(workflow)
	checks := []struct{ want, msg string }{
		{"-X github.com/hivecommons/buzzsaw/internal/version.Version=$VERSION", "ci.yml publish-image build step does not stamp internal/version.Version with $VERSION; published images would report the default build version (#282)"},
		{`VERSION="sha-${GITHUB_SHA::7}"`, "ci.yml publish-image no longer computes VERSION as sha-<short>, so main builds would not match the image tag (#282)"},
		{`VERSION="$REF_NAME"`, "ci.yml publish-image no longer sets VERSION to the tag name on tag builds, so release images would not match the image tag (#282)"},
	}
	for _, c := range checks {
		if !strings.Contains(text, c.want) {
			t.Error(c.msg)
		}
	}
}
