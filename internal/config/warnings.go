package config

import "fmt"

// marksCache lists the formats whose adapter always marks the prompt for
// caching.
var marksCache = map[string]bool{"anthropic": true, "bedrock": true}

// Warnings lists what is valid but likely not what was meant, one line per
// problem, for piplon run to log at start. Today: an openai target compared
// with a target that marks its prompt for caching, without cache_markers of
// its own. Through a gateway to the same model it would then miss the cache
// whatever the gateway does, and the miss would be blamed on the gateway.
func (c *Config) Warnings() []string {
	byName := make(map[string]Target, len(c.Targets))
	for _, t := range c.Targets {
		byName[t.Name] = t
	}
	var out []string
	for _, t := range c.Targets {
		peer, ok := byName[t.CompareWith]
		if !ok || t.Format != "openai" || t.CacheMarkers || !marksCache[peer.Format] {
			continue
		}
		out = append(out, fmt.Sprintf("target %s: compared with %s, which marks the prompt for caching, but sends no cache markers: "+
			"set cache_markers: true, or its cache misses will not be the gateway's", t.Name, peer.Name))
	}
	return out
}
