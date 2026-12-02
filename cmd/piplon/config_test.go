package main

import (
	"path/filepath"
	"testing"
)

// Without a config, run, check and serve say how to get one, and keep their
// exit codes.
func TestMissingConfigSaysHowToGetOne(t *testing.T) {
	t.Chdir(t.TempDir())
	other := filepath.Join(t.TempDir(), "probes.yaml")
	for _, tt := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"run"}, 1, "no piplon.yaml here: create one with piplon init, or pass -c with the path of yours"},
		{[]string{"check"}, 2, "no piplon.yaml here: create one with piplon init, or pass -c with the path of yours"},
		{[]string{"serve"}, 1, "no piplon.yaml here: create one with piplon init, or pass -c with the path of yours"},
		{[]string{"run", "-c", other}, 1, "no config at " + other + ": create it with piplon init -c " + other + ", or pass -c with the path of yours"},
	} {
		t.Run(tt.args[0], func(t *testing.T) {
			_, err := execute(t, tt.args...)
			if code := exitCode(err); code != tt.code || err.Error() != tt.want {
				t.Errorf("exit %d, %v\nwant exit %d, %s", code, err, tt.code, tt.want)
			}
		})
	}
}
