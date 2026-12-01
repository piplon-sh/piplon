package config

import (
	"strings"
	"testing"
)

// pair renders a direct target of format direct and an openai gateway
// compared with it, with extra lines for the gateway.
func pair(direct, gateway string) string {
	d := "  - name: direct\n    format: " + direct + "\n    model: m\n"
	switch direct {
	case "anthropic":
		d += "    url: https://api.anthropic.com\n    key: k\n"
	case "bedrock":
		d += "    region: eu-west-1\n"
	case "openai":
		d += "    url: https://o/v1\n"
	}
	return "targets:\n" + d + "  - name: gw\n    format: openai\n    url: https://gw/v1\n    model: m\n    compare_with: direct\n" + gateway
}

func TestCacheMarkersWarning(t *testing.T) {
	for _, tt := range []struct {
		name, yaml, want string
	}{
		{"openai gateway without markers compared with anthropic", pair("anthropic", ""),
			"target gw: compared with direct, which marks the prompt for caching, but sends no cache markers: " +
				"set cache_markers: true, or its cache misses will not be the gateway's"},
		{"compared with bedrock, which marks the prompt too", pair("bedrock", ""), "target gw: compared with direct"},
		{"with markers", pair("anthropic", "    cache_markers: true\n"), ""},
		{"compared with another openai target", pair("openai", ""), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cfg, err := Parse([]byte(tt.yaml), env(nil))
			if err != nil {
				t.Fatal(err)
			}
			got := cfg.Warnings()
			switch {
			case tt.want == "" && len(got) != 0:
				t.Errorf("got %q, want no warning", got)
			case tt.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], tt.want)):
				t.Errorf("got %q, want one warning starting %q", got, tt.want)
			}
		})
	}
}

func TestCacheMarkersParse(t *testing.T) {
	cfg, err := Parse([]byte(pair("anthropic", "    cache_markers: true\n")), env(nil))
	if err != nil || !cfg.Targets[1].CacheMarkers || cfg.Targets[0].CacheMarkers {
		t.Fatalf("got %+v, %v; want cache_markers on the gateway only", cfg, err)
	}
}
