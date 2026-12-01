package version

import (
	"runtime/debug"
	"testing"
)

func TestFromBuildInfo(t *testing.T) {
	vcs := []debug.BuildSetting{
		{Key: "vcs.revision", Value: "f90448f3c1d2e4b5a6978877665544332211aabb"},
		{Key: "vcs.time", Value: "2026-12-02T09:00:00Z"},
	}
	for _, tc := range []struct {
		name                  string
		linked                [3]string // Version, Commit, Date before
		info                  *debug.BuildInfo
		version, commit, date string
	}{
		{"go install of a tag", [3]string{"dev", "none", "unknown"},
			&debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}}, "0.1.0", "none", "unknown"},
		{"go build in a checkout", [3]string{"dev", "none", "unknown"},
			&debug.BuildInfo{Main: debug.Module{Version: "v0.0.0-20261202090000-f90448f3c1d2+dirty"}, Settings: vcs},
			"0.0.0-20261202090000-f90448f3c1d2+dirty", "f90448f", "2026-12-02T09:00:00Z"},
		{"no module version", [3]string{"dev", "none", "unknown"},
			&debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, "dev", "none", "unknown"},
		{"ldflags win", [3]string{"0.1.0", "abc1234", "2026-12-01T00:00:00Z"},
			&debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}, Settings: vcs}, "0.1.0", "abc1234", "2026-12-01T00:00:00Z"},
		{"no build info", [3]string{"dev", "none", "unknown"}, nil, "dev", "none", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v, c, d := Version, Commit, Date
			t.Cleanup(func() { Version, Commit, Date = v, c, d })
			Version, Commit, Date = tc.linked[0], tc.linked[1], tc.linked[2]
			fromBuildInfo(func() (*debug.BuildInfo, bool) { return tc.info, tc.info != nil })
			if Version != tc.version || Commit != tc.commit || Date != tc.date {
				t.Errorf("got %s %s %s, want %s %s %s", Version, Commit, Date, tc.version, tc.commit, tc.date)
			}
		})
	}
}
