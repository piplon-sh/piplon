// Package version holds build information injected at link time by goreleaser
// or the Makefile. Without it, as with `go install` or `go build`, what the
// Go toolchain recorded in the binary fills the gaps: the module version
// for `go install ...@v0.1.0`, the commit and its time for a build in a git
// checkout. Otherwise the defaults stay.
package version

import (
	"fmt"
	"runtime"
	"runtime/debug"
	"strings"
)

// Set via -ldflags "-X github.com/piplon-sh/piplon/internal/version.Version=...".
var (
	Version = "dev"
	Commit  = "none"
	Date    = "unknown"
)

func init() { fromBuildInfo(debug.ReadBuildInfo) }

// fromBuildInfo replaces each value still at its default with what read
// returns; values set by ldflags are kept. The version is written without
// its leading v, as goreleaser writes it.
func fromBuildInfo(read func() (*debug.BuildInfo, bool)) {
	info, ok := read()
	if !ok {
		return
	}
	if v := info.Main.Version; Version == "dev" && v != "" && v != "(devel)" {
		Version = strings.TrimPrefix(v, "v")
	}
	for _, s := range info.Settings {
		switch {
		case s.Key == "vcs.revision" && Commit == "none" && len(s.Value) >= 7:
			Commit = s.Value[:7]
		case s.Key == "vcs.time" && Date == "unknown":
			Date = s.Value
		}
	}
}

// String returns a single-line, human-readable version string.
func String() string {
	return fmt.Sprintf("piplon %s (%s) %s %s/%s", Version, Commit, Date, runtime.GOOS, runtime.GOARCH)
}
