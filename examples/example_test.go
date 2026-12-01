// Package examples_test checks the example config: valid for piplon, and
// shown as is in the README, so the two cannot drift apart.
package examples_test

import (
	"bytes"
	"os"
	"testing"

	"github.com/piplon-sh/piplon/internal/config"
)

func readExample(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("piplon.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestExampleIsAValidConfig(t *testing.T) {
	// Every ${VAR} gets a value that passes validation, URLs included.
	lookup := func(string) (string, bool) { return "https://example.invalid/token", true }
	cfg, err := config.Parse(readExample(t), lookup)
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Targets) == 0 {
		t.Fatal("the example has no target")
	}
	// A stranger's first run starts clean: its gateway sends cache markers.
	if w := cfg.Warnings(); len(w) != 0 {
		t.Errorf("the example warns at start: %q", w)
	}
}

func TestReadmeShowsTheExample(t *testing.T) {
	readme, err := os.ReadFile("../README.md")
	if err != nil {
		t.Fatal(err)
	}
	block := append(append([]byte("```yaml\n"), readExample(t)...), "```\n"...)
	if !bytes.Contains(readme, block) {
		t.Error("README.md does not show examples/piplon.yaml as is, in a yaml block: copy the file into the Quick start")
	}
}
