package main

import (
	"bytes"
	"context"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/piplon-sh/piplon/internal/version"
	"github.com/piplon-sh/piplon/scenarios"
)

// execute runs the root command with args and returns what it wrote to stdout.
func execute(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	root := newRootCmd()
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return out.String(), err
}

// -v and --version print the version alone; piplon version the full line,
// which bug reports ask for. Commit and date are absent after go install.
func TestVersion(t *testing.T) {
	platform := runtime.GOOS + "/" + runtime.GOARCH
	for _, tt := range []struct {
		name                  string
		version, commit, date string
		short, full           string
	}{
		{"ldflags", "0.1.0", "ad4aca5", "2026-12-02T12:56:05Z",
			"piplon 0.1.0\n", "piplon 0.1.0 (ad4aca5) 2026-12-02T12:56:05Z " + platform + "\n"},
		{"go install", "0.1.0", "none", "unknown",
			"piplon 0.1.0\n", "piplon 0.1.0 (none) unknown " + platform + "\n"},
		{"no build info", "dev", "none", "unknown",
			"piplon dev\n", "piplon dev (none) unknown " + platform + "\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			v, c, d := version.Version, version.Commit, version.Date
			t.Cleanup(func() { version.Version, version.Commit, version.Date = v, c, d })
			version.Version, version.Commit, version.Date = tt.version, tt.commit, tt.date
			for args, want := range map[string]string{"-v": tt.short, "--version": tt.short, "version": tt.full} {
				out, err := execute(t, args)
				if err != nil {
					t.Fatalf("%s: %v", args, err)
				}
				if out != want {
					t.Errorf("piplon %s printed %q, want %q", args, out, want)
				}
			}
		})
	}
}

func TestUnknownCommand(t *testing.T) {
	if _, err := execute(t, "nope"); err == nil {
		t.Fatal("expected an error for an unknown command")
	}
}

func TestScenarioShowDefault(t *testing.T) {
	out, err := execute(t, "scenario", "show")
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := yaml.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("output is not valid YAML: %v", err)
	}
	if got["name"] != "standard" || got["version"] != 2 {
		t.Errorf("got name=%v version=%v, want standard / 2", got["name"], got["version"])
	}
}

func TestScenarioShowRoundTrip(t *testing.T) {
	out, err := execute(t, "scenario", "show", "standard-v2")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := scenarios.FS.ReadFile("standard-v2.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var want, got any
	if err := yaml.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	wantText, _ := yaml.Marshal(want)
	gotText, _ := yaml.Marshal(got)
	if !bytes.Equal(wantText, gotText) {
		t.Errorf("printed scenario differs from the shipped file\n--- want\n%s\n--- got\n%s", wantText, gotText)
	}
}

func TestScenarioShowUnknown(t *testing.T) {
	_, err := execute(t, "scenario", "show", "nope-v9")
	if err == nil {
		t.Fatal("expected an error for an unknown scenario")
	}
	if !strings.Contains(err.Error(), "standard-v2") {
		t.Errorf("error %q should list the available scenarios", err)
	}
}
