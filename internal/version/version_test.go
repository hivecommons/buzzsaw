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

// TestImageWorkflowStampsVersion keeps the image workflow's build step
// overriding Version with -X. Without it every published image reports the
// 0.1.0-dev default, so buzzsaw_build_info cannot tell which release is
// running (the binary is the one CI copies into the image).
func TestImageWorkflowStampsVersion(t *testing.T) {
	workflow, err := os.ReadFile("../../.github/workflows/image.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(workflow), "-X github.com/hivecommons/buzzsaw/internal/version.Version=") {
		t.Error("image.yml build step does not stamp internal/version.Version; published images would report the default build version")
	}
}
