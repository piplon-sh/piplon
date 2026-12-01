package scenario

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const goldenPath = "testdata/standard-v2.golden.json"

var update = flag.Bool("update", false, "rewrite golden files in testdata/")

func TestLoadStandardV2(t *testing.T) {
	s, err := Load("standard-v2")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID() != "standard-v2" {
		t.Errorf("ID: got %q", s.ID())
	}
	if s.Limits.MaxOutputTokens != 20 || !s.Limits.Stream || s.Limits.Timeout != 30*time.Second {
		t.Errorf("limits: got %+v", s.Limits)
	}
	if len(s.Tools) != 2 || len(s.Turns) != 3 {
		t.Errorf("got %d tools and %d turns, want 2 and 3", len(s.Tools), len(s.Turns))
	}
	if s.Cache.ExpectHitFromTurn != 2 {
		t.Errorf("cache.expect_hit_from_turn: got %d, want 2", s.Cache.ExpectHitFromTurn)
	}
}

// TestGoldenStandardV2 pins the exact bytes every provider receives. If it
// fails, the scenario content changed: that is a new scenario version, not an
// update of this golden file.
func TestGoldenStandardV2(t *testing.T) {
	s, err := Load("standard-v2")
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.Render()
	if err != nil {
		t.Fatal(err)
	}
	if *update {
		if err := os.WriteFile(goldenPath, got, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(goldenPath)
	if err != nil {
		t.Fatalf("%v (run go test -update once to create it)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("rendering of standard-v2 changed; content changes need a new scenario version")
	}
}

func TestRenderIsDeterministic(t *testing.T) {
	a, err := Load("standard-v2")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Load("standard-v2")
	if err != nil {
		t.Fatal(err)
	}
	ra, _ := a.Render()
	rb, _ := b.Render()
	if !bytes.Equal(ra, rb) {
		t.Fatal("two loads rendered different bytes")
	}
}

func TestPaddingSize(t *testing.T) {
	s, err := Load("standard-v2")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(s.PaddingText(), "\n"); got != s.Padding.Rows {
		t.Errorf("got %d rows, want padding.rows = %d", got, s.Padding.Rows)
	}
	if !strings.HasPrefix(s.SystemPrompt(), strings.TrimRight(s.System, "\n")+"\n\n") {
		t.Error("system prompt must start with the scenario system text and a blank line")
	}
	if !strings.HasSuffix(s.SystemPrompt(), s.PaddingText()) {
		t.Error("system prompt must end with the padding")
	}
}

var row = regexp.MustCompile(`^[a-z]+(-[a-z]+)*-\d{3} \| [a-z]+-[a-z]+-\d \| (healthy|degraded|maintenance) \| p50 \d+ ms \| p99 \d+ ms \| \d+ replicas$`)

func TestPaddingIsAnInventory(t *testing.T) {
	lines := strings.Split(padding("seed-a", 100), "\n")
	if lines[0] != inventoryHeader {
		t.Fatalf("first line %q, want the inventory header", lines[0])
	}
	if len(lines) != 101 {
		t.Fatalf("got %d lines for 100 rows, want the header and 100 rows", len(lines))
	}
	seen := map[string]bool{}
	for i, l := range lines[1:] {
		if !row.MatchString(l) {
			t.Errorf("line %d is not an inventory row: %q", i+2, l)
		}
		name := strings.SplitN(l, " ", 2)[0]
		if seen[name] {
			t.Errorf("duplicate service name %q", name)
		}
		seen[name] = true
	}
}

func TestPaddingIsDeterministic(t *testing.T) {
	a := padding("seed-a", 50)
	if a != padding("seed-a", 50) {
		t.Error("same seed must give the same padding")
	}
	if a == padding("seed-b", 50) {
		t.Error("different seeds must give different padding")
	}
	if !strings.HasPrefix(padding("seed-a", 100), a) {
		t.Error("more rows must extend fewer rows with the same seed")
	}
	if padding("seed-a", 0) != "" {
		t.Error("zero rows must give an empty padding")
	}
}

func TestInventoryLists(t *testing.T) {
	for _, l := range []struct {
		name  string
		items []string
		size  int
	}{{"services", services[:], 32}, {"regions", regions[:], 16}, {"statuses", statuses[:], 8}} {
		if len(l.items) != l.size {
			t.Errorf("%s: %d entries, want %d (a power of two, so one byte picks without bias)", l.name, len(l.items), l.size)
		}
		if l.name == "statuses" {
			continue // repeats weight the healthy status on purpose
		}
		seen := map[string]bool{}
		for _, it := range l.items {
			if seen[it] {
				t.Errorf("%s: duplicate %q", l.name, it)
			}
			seen[it] = true
		}
	}
}

func TestNames(t *testing.T) {
	names := Names()
	if len(names) == 0 || names[0] != "standard-v2" {
		t.Errorf("got %v, want standard-v2 listed", names)
	}
}

func TestLoadUnknown(t *testing.T) {
	_, err := Load("standard-v9")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v, want ErrNotFound", err)
	}
	if !strings.Contains(err.Error(), "standard-v2") {
		t.Errorf("error %q should list the available scenarios", err)
	}
}

const valid = `
name: t
version: 1
limits: {max_output_tokens: 20, timeout: 30s, stream: true, input_tokens: 200}
system: be terse
tools:
  - name: get_time
    description: time
    parameters: {type: object, properties: {}}
padding: {rows: 5, seed: s}
turns:
  - role: user
    content: hi
`

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name, yaml, wantMsg string
	}{
		{"unknown field", valid + "colour: red\n", "field colour not found"},
		{"missing name", strings.Replace(valid, "name: t\n", "", 1), "name: is required"},
		{"version zero", strings.Replace(valid, "version: 1", "version: 0", 1), "version: must be at least 1"},
		{"no system", strings.Replace(valid, "system: be terse\n", "", 1), "system: is required"},
		{"no turns", strings.Split(valid, "turns:")[0], "turns: at least one turn is required"},
		{"assistant turn", strings.Replace(valid, "role: user", "role: assistant", 1), `turns[0].role: "assistant" must be user`},
		{"empty turn", strings.Replace(valid, "content: hi", "content: \"\"", 1), "turns[0].content: is required"},
		{"no output tokens", strings.Replace(valid, "max_output_tokens: 20", "max_output_tokens: 0", 1), "limits.max_output_tokens: must be at least 1"},
		{"no timeout", strings.Replace(valid, "timeout: 30s", "timeout: 0s", 1), "limits.timeout: must be greater than 0"},
		{"no seed", strings.Replace(valid, "seed: s", `seed: ""`, 1), "padding.seed: is required"},
		{"no rows", strings.Replace(valid, "rows: 5", "rows: 0", 1), "padding.rows: 0 is outside 1..999"},
		{"too many rows", strings.Replace(valid, "rows: 5", "rows: 1000", 1), "padding.rows: 1000 is outside 1..999"},
		{"no input tokens", strings.Replace(valid, "input_tokens: 200", "input_tokens: 0", 1), "limits.input_tokens: must be at least 1"},
		{"duplicate tool", strings.Replace(valid, "padding:", "  - name: get_time\n    description: again\n    parameters: {type: object}\npadding:", 1), `tools[1].name: duplicate "get_time"`},
		{"cache turn out of range", valid + "cache: {expect_hit_from_turn: 4}\n", "cache.expect_hit_from_turn: 4 is outside 0..1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.wantMsg) {
				t.Errorf("error %q\ndoes not contain %q", err, tt.wantMsg)
			}
		})
	}
}

// Sampling parameters are not part of a scenario: current models accept
// only their defaults, and a probe must look like an ordinary request.
func TestTemperatureIsNotAScenarioField(t *testing.T) {
	yaml := strings.Replace(valid, "input_tokens: 200}", "input_tokens: 200, temperature: 0}", 1)
	if _, err := Parse([]byte(yaml)); err == nil || !strings.Contains(err.Error(), "field temperature not found") {
		t.Errorf("got %v, want temperature rejected as an unknown field", err)
	}
}

func TestOnlyStandardV2Ships(t *testing.T) {
	if names := Names(); len(names) != 1 || names[0] != "standard-v2" {
		t.Errorf("got %v, want only standard-v2: standard-v1 sent temperature, which current models reject", names)
	}
}

func TestParseValid(t *testing.T) {
	s, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if s.ID() != "t-v1" {
		t.Errorf("ID: got %q", s.ID())
	}
}
