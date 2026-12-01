package docs_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/piplon-sh/piplon/internal/config"
)

// yamlBlock is a yaml block of a page.
var yamlBlock = regexp.MustCompile("(?s)```yaml\n(.*?)```")

// anyVar sets every ${VAR} to a value that passes validation.
func anyVar(string) (string, bool) { return "https://example.invalid/value", true }

// manifest is what the test reads of a Kubernetes object.
type manifest struct {
	APIVersion string `yaml:"apiVersion"`
	Kind       string `yaml:"kind"`
	Metadata   struct {
		Name string `yaml:"name"`
	} `yaml:"metadata"`
	Data map[string]string `yaml:"data"`
	Spec struct {
		Replicas *int `yaml:"replicas"`
		Strategy struct {
			Type string `yaml:"type"`
		} `yaml:"strategy"`
	} `yaml:"spec"`
}

// Every yaml block of RUNNING.md is valid YAML. A block that starts with
// "# piplon.yaml" is a config piplon accepts; a Kubernetes manifest names
// its apiVersion, kind and name, its ConfigMap holds a config piplon
// accepts, and its Deployment runs one replica, recreated, since one SQLite
// file has one writer.
func TestRunningExamples(t *testing.T) {
	data, err := os.ReadFile("RUNNING.md")
	if err != nil {
		t.Fatal(err)
	}
	configs, kinds := 0, map[string]int{}
	for _, b := range yamlBlock.FindAllStringSubmatch(string(data), -1) {
		body := b[1]
		if strings.HasPrefix(body, "# piplon.yaml") {
			if _, err := config.Parse([]byte(body), anyVar); err != nil {
				t.Errorf("a piplon.yaml example does not parse: %v\n%s", err, body)
			}
			configs++
			continue
		}
		dec := yaml.NewDecoder(bytes.NewReader([]byte(body)))
		for {
			var m manifest
			err := dec.Decode(&m)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				t.Fatalf("invalid YAML: %v\n%s", err, body)
			}
			if m.APIVersion == "" || m.Kind == "" || m.Metadata.Name == "" {
				t.Errorf("a manifest without apiVersion, kind or name: %+v", m)
				continue
			}
			kinds[m.Kind]++
			if cfg, ok := m.Data["piplon.yaml"]; ok {
				if _, err := config.Parse([]byte(cfg), anyVar); err != nil {
					t.Errorf("ConfigMap %s: piplon.yaml does not parse: %v", m.Metadata.Name, err)
				}
				configs++
			}
			if m.Kind == "Deployment" && (m.Spec.Replicas == nil || *m.Spec.Replicas != 1 || m.Spec.Strategy.Type != "Recreate") {
				t.Errorf("Deployment %s: want 1 replica and the Recreate strategy: one SQLite file has one writer", m.Metadata.Name)
			}
		}
	}
	if configs == 0 {
		t.Error("RUNNING.md shows no piplon config")
	}
	for _, kind := range []string{"ConfigMap", "Secret", "PersistentVolumeClaim", "Deployment", "Service", "ServiceMonitor", "ServiceAccount"} {
		if kinds[kind] == 0 {
			t.Errorf("RUNNING.md shows no %s", kind)
		}
	}
}
