package docs_test

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// releaseVersion matches the commands and lines that name a release: the
// image tag, the download URLs and archive names, and the README's status.
var releaseVersion = regexp.MustCompile(`ghcr\.io/piplon-sh/piplon:(\d+\.\d+\.\d+)\b` +
	`|releases/download/v(\d+\.\d+\.\d+)/` +
	`|piplon_(\d+\.\d+\.\d+)_[a-z]+_[a-z0-9]+\.tar\.gz` +
	`|\*\*Status: [a-z-]+, v(\d+\.\d+\.\d+)\.\*\*`)

// Every command that names a release names the same one, so bumping it for
// a new tag cannot stop halfway: change one, and this test lists the rest.
func TestDocsNameOneRelease(t *testing.T) {
	seen := map[string][]string{} // version -> where
	for _, file := range []string{"../README.md", "RUNNING.md"} {
		data, err := os.ReadFile(file) //nolint:gosec // fixed files
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range releaseVersion.FindAllStringSubmatch(string(data), -1) {
			for _, v := range m[1:] {
				if v != "" {
					seen[v] = append(seen[v], file+": "+m[0])
				}
			}
		}
	}
	if len(seen) == 0 {
		t.Fatal("no release named in README.md or RUNNING.md: the pattern no longer matches the commands")
	}
	if len(seen) > 1 {
		versions := make([]string, 0, len(seen))
		for v := range seen {
			versions = append(versions, v)
		}
		slices.Sort(versions)
		for _, v := range versions {
			t.Errorf("%s named by %d: %q", v, len(seen[v]), seen[v])
		}
	}
}
