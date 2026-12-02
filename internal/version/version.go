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

// Short is the version alone, "piplon 0.1.0": what -v and --version print.
func Short() string { return short(Version) }

// String is the full line, "piplon 0.1.0 (ad4aca5) 2026-12-02T12:56:05Z
// darwin/arm64": what piplon version prints, and bug reports ask for.
func String() string { return line(Version, Commit, Date, runtime.GOOS, runtime.GOARCH) }

func short(version string) string { return "piplon " + version }

func line(version, commit, date, goos, goarch string) string {
	return fmt.Sprintf("%s (%s) %s %s/%s", short(version), commit, date, goos, goarch)
}
