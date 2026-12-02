package main

import (
	"errors"
	"fmt"
	"io/fs"

	"github.com/piplon-sh/piplon/internal/config"
)

// defaultConfig is the config path when -c is not given.
const defaultConfig = "piplon.yaml"

// loadConfig is config.LoadTargets, saying how to get a config when there
// is none at path.
func loadConfig(path string, names []string) (*config.Config, error) {
	cfg, err := config.LoadTargets(path, names)
	if !errors.Is(err, fs.ErrNotExist) {
		return cfg, err
	}
	if path == defaultConfig {
		return nil, noConfigError(fmt.Sprintf("no %s here: create one with piplon init, or pass -c with the path of yours", path))
	}
	return nil, noConfigError(fmt.Sprintf("no config at %s: create it with piplon init -c %s, or pass -c with the path of yours", path, path))
}

// noConfigError reads as what to do, and still is fs.ErrNotExist.
type noConfigError string

func (e noConfigError) Error() string { return string(e) }
func (noConfigError) Unwrap() error   { return fs.ErrNotExist }
