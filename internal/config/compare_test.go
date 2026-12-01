package config

import (
	"errors"
	"strings"
	"testing"
)

// ollamaTarget renders a keyless target, with extra lines.
func ollamaTarget(name, lines string) string {
	return "  - name: " + name + "\n    format: ollama\n    model: m\n" + lines
}

func TestCompareWithRules(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string // empty when valid
	}{
		{
			name: "gateway with its direct target",
			yaml: "targets:\n" + ollamaTarget("gw", "    compare_with: direct\n") + ollamaTarget("direct", ""),
		},
		{
			name: "two gateways with one direct target",
			yaml: "targets:\n" + ollamaTarget("direct", "") + ollamaTarget("gw1", "    compare_with: direct\n") +
				ollamaTarget("gw2", "    compare_with: direct\n"),
		},
		{
			name: "inherited interval equals the direct target's",
			yaml: "interval: 2m\ntargets:\n" + ollamaTarget("direct", "    interval: 2m\n") +
				ollamaTarget("gw", "    compare_with: direct\n"),
		},
		{
			name: "chain",
			yaml: "targets:\n" + ollamaTarget("direct", "") + ollamaTarget("mid", "    compare_with: direct\n") +
				ollamaTarget("gw", "    compare_with: mid\n"),
			want: `target gw: compare_with: "mid" is itself compared with "direct": compare with a target that has no compare_with`,
		},
		{
			name: "loop",
			yaml: "targets:\n" + ollamaTarget("a", "    compare_with: b\n") + ollamaTarget("b", "    compare_with: a\n"),
			want: `target a: compare_with: "b" is itself compared with "a"`,
		},
		{
			name: "other interval",
			yaml: "targets:\n" + ollamaTarget("direct", "") + ollamaTarget("gw", "    compare_with: direct\n    interval: 15m\n"),
			want: `target gw: compare_with: interval 15m0s differs from 5m0s on "direct": both are probed in the same cycle`,
		},
		{
			name: "concurrency below the cycle",
			yaml: "concurrency: 2\ntargets:\n" + ollamaTarget("direct", "") + ollamaTarget("gw1", "    compare_with: direct\n") +
				ollamaTarget("gw2", "    compare_with: direct\n"),
			want: `concurrency: 2 is below the 3 targets probed in the same cycle as "direct"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.yaml), env(nil))
			switch {
			case tt.want == "" && err != nil:
				t.Fatalf("got %v, want valid", err)
			case tt.want != "" && (!errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), tt.want)):
				t.Fatalf("got %v, want %q", err, tt.want)
			}
		})
	}
}

// A target dropped by ParseTargets still counts for the rules, with its
// interval inherited as if it were kept.
func TestCompareWithRulesSeeDroppedTargets(t *testing.T) {
	yaml := "interval: 2m\ntargets:\n" + ollamaTarget("direct", "    interval: 15m\n") + ollamaTarget("gw", "    compare_with: direct\n")
	if _, err := ParseTargets([]byte(yaml), env(nil), []string{"gw"}); err == nil || !strings.Contains(err.Error(), `differs from 15m0s on "direct"`) {
		t.Errorf("got %v, want the interval rule against the dropped target", err)
	}
	yaml = "interval: 2m\ntargets:\n" + ollamaTarget("direct", "") + ollamaTarget("gw", "    compare_with: direct\n")
	if _, err := ParseTargets([]byte(yaml), env(nil), []string{"gw"}); err != nil {
		t.Errorf("got %v, want valid: the dropped target inherits 2m too", err)
	}
}
