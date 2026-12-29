// Package config loads the user's settings.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/BurntSushi/toml"
)

// Config mirrors config.toml. Every setting is optional.
type Config struct {
	// Lock locks the session while playing dead. Unlocking it, by typing the
	// password on the dark PC, is what wakes everything up again.
	Lock bool `toml:"lock"`
	// Ignore lists the IDs of devices to leave alone (see "possum devices").
	Ignore []string `toml:"ignore"`
	// Monitors is how monitors are turned off: "auto", "dpms" or
	// "none".
	Monitors string `toml:"monitors"`
}

// Path returns the location of the config file.
func Path() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "possum", "config.toml"), err
}

// Load reads the config file. A missing file yields the defaults.
func Load() (Config, error) {
	path, err := Path()
	if err != nil {
		return Config{}, err
	}
	return load(path)
}

func load(path string) (Config, error) {
	cfg := Config{Lock: true, Monitors: "auto"}
	meta, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return cfg, fmt.Errorf("%s: unknown setting %q", path, unknown[0].String())
	}
	switch cfg.Monitors {
	case "auto", "dpms", "none":
		return cfg, nil
	}
	return cfg, fmt.Errorf("%s: monitors must be auto, dpms or none, not %q", path, cfg.Monitors)
}
