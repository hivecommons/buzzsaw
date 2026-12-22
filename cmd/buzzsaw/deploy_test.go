package main

import (
	"os"
	"strings"
	"testing"
)

// TestQueueDeploymentWiring keeps deploy/buzzsaw-queue.yaml, the supervised
// home of the merge write path, from drifting: every wiring the manifest
// exists to demonstrate must stay in the file, and the README must keep
// linking it from the Deploy section.
func TestQueueDeploymentWiring(t *testing.T) {
	raw, err := os.ReadFile("../../deploy/buzzsaw-queue.yaml")
	if err != nil {
		t.Fatal(err)
	}
	manifest := string(raw)
	for _, tc := range []struct{ name, want string }{
		{"supervised by restart", "restartPolicy: Always"},
		{"write path subcommand", "queue"},
		{"forge token env", "-token-env"},
		{"app key file", "-app-key-file"},
		{"trigger secret env", "-trigger-secret-env"},
		{"metrics port flag", "-metrics-addr"},
		{"events file flag", "-events"},
		{"events rotation bytes", "-events-rotate-bytes"},
		{"events rotation keep", "-events-rotate-keep"},
		{"non root pod", "runAsNonRoot: true"},
		{"read only root filesystem", "readOnlyRootFilesystem: true"},
		{"bounded events volume", "sizeLimit:"},
	} {
		if !strings.Contains(manifest, tc.want) {
			t.Errorf("deploy/buzzsaw-queue.yaml lost its %s (%q)", tc.name, tc.want)
		}
	}
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(readme), "deploy/buzzsaw-queue.yaml") {
		t.Error("README.md Deploy section does not link deploy/buzzsaw-queue.yaml")
	}
}
