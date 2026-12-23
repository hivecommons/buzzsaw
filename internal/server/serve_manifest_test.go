package server

import (
	"bytes"
	"errors"
	"io"
	"os"
	"strconv"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestServeManifestMetricsScrapeDiscovery guards the scrape discovery for
// the /metrics endpoint serve registers on the API port. The deployed pod
// template must carry the standard prometheus.io annotations, with the
// scrape port pinned to the manifest's own http container port so the two
// cannot drift. Without them a collector has no shipped way to find the
// endpoint, and the alert rules in deploy/buzzsaw-alerts.yaml have nothing
// to evaluate.
func TestServeManifestMetricsScrapeDiscovery(t *testing.T) {
	b, err := os.ReadFile("../../deploy/buzzsaw-serve.yaml")
	if err != nil {
		t.Fatal(err)
	}
	// The manifest is multi-document (the cache PVC comes first); pick the
	// Deployment by kind rather than by position.
	type manifestDoc struct {
		Kind string `yaml:"kind"`
		Spec struct {
			Template struct {
				Metadata struct {
					Annotations map[string]string `yaml:"annotations"`
				} `yaml:"metadata"`
				Spec struct {
					Containers []struct {
						Ports []struct {
							Name          string `yaml:"name"`
							ContainerPort int    `yaml:"containerPort"`
						} `yaml:"ports"`
					} `yaml:"containers"`
				} `yaml:"spec"`
			} `yaml:"template"`
		} `yaml:"spec"`
	}
	var doc manifestDoc
	found := false
	dec := yaml.NewDecoder(bytes.NewReader(b))
	for {
		var d manifestDoc
		if err := dec.Decode(&d); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			t.Fatalf("parse deploy/buzzsaw-serve.yaml: %v", err)
		}
		if d.Kind == "Deployment" {
			doc, found = d, true
			break
		}
	}
	if !found {
		t.Fatal("deploy/buzzsaw-serve.yaml has no Deployment document")
	}
	ann := doc.Spec.Template.Metadata.Annotations
	if len(ann) == 0 {
		t.Fatal("pod template carries no annotations: /metrics has no scrape discovery")
	}
	const httpPortName = "http"
	var httpPort int
	for _, c := range doc.Spec.Template.Spec.Containers {
		for _, p := range c.Ports {
			if p.Name == httpPortName {
				httpPort = p.ContainerPort
			}
		}
	}
	if httpPort == 0 {
		t.Fatalf("no container port named %q to pin the scrape port to", httpPortName)
	}
	for _, tc := range []struct {
		key  string
		want string
	}{
		{"prometheus.io/scrape", "true"},
		{"prometheus.io/port", strconv.Itoa(httpPort)},
		{"prometheus.io/path", "/metrics"},
	} {
		if got := ann[tc.key]; got != tc.want {
			t.Errorf("pod annotation %s = %q, want %q: without it annotation-based collectors cannot find /metrics", tc.key, got, tc.want)
		}
	}
}
