package docs_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fence is a fenced block, with the line just before it: a golden marker
// or anything else.
var fence = regexp.MustCompile("(?ms)^([^\\n]*)\\n```([a-z]*)\\n(.*?)^```$")

// marker names the golden file a block shows, from the repository root.
var marker = regexp.MustCompile(`^<!-- golden: ([^ ]+) -->$`)

// typed are the blocks a reader types rather than reads: they show no
// output, so they need no golden.
var typed = map[string]bool{"sh": true, "sql": true}

// Every output OUTPUTS.md shows is a golden file, which the code's own tests
// produce and check, so an example cannot drift from what piplon writes.
func TestOutputsShowTheirGoldens(t *testing.T) {
	data, err := os.ReadFile("OUTPUTS.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := fence.FindAllStringSubmatch(string(data), -1)
	shown := 0
	for _, b := range blocks {
		before, lang, body := b[1], b[2], b[3]
		m := marker.FindStringSubmatch(strings.TrimSpace(before))
		switch {
		case m == nil && typed[lang]:
			continue
		case m == nil:
			t.Errorf("a %q block has no golden marker on the line before it:\n%.200s", lang, body)
			continue
		}
		if !filepath.IsLocal(m[1]) {
			t.Errorf("%s: a golden is named from the repository root, inside it", m[1])
			continue
		}
		golden, err := os.ReadFile(filepath.Join("..", m[1])) //nolint:gosec // a local path, checked above
		if err != nil {
			t.Errorf("%s: %v", m[1], err)
			continue
		}
		if body != string(golden) {
			t.Errorf("the block marked %s is not that golden file as it is now", m[1])
		}
		shown++
	}
	if shown == 0 {
		t.Error("OUTPUTS.md shows no golden")
	}
}
