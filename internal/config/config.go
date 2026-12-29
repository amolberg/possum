// Package config loads and saves the user's settings.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// Choice is what happens to a device or monitor while playing dead.
type Choice string

const (
	Dark    Choice = "dark"    // turn it off
	Standby Choice = "standby" // monitors only: standby instead of power off
	Leave   Choice = "leave"   // leave it as it is
)

// Config mirrors config.toml. Every setting is optional.
type Config struct {
	// Lock locks the session while playing dead. Unlocking it, by typing the
	// password on the dark PC, is what wakes everything up again.
	Lock bool `toml:"lock"`
	// Monitors is false to leave all monitors on, whatever Devices says.
	Monitors bool `toml:"monitors"`
	// OpenRGB also controls devices through OpenRGB, if it is installed.
	OpenRGB bool `toml:"openrgb"`
	// OpenRGBProfile is loaded when waking up. Without it, devices go back to
	// what OpenRGB believes they showed before.
	OpenRGBProfile string `toml:"openrgb_profile"`
	// Devices holds choices that differ from Dark, by device ID or monitor
	// connector (see "possum devices").
	Devices map[string]Choice `toml:"devices"`
}

// For returns the choice for a device ID or monitor connector.
func (c Config) For(id string) Choice {
	if choice, ok := c.Devices[id]; ok {
		return choice
	}
	return Dark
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
	cfg := Config{Lock: true, Monitors: true, OpenRGB: true}
	meta, err := toml.DecodeFile(path, &cfg)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return cfg, fmt.Errorf("%s: %w", path, err)
	}
	if unknown := meta.Undecoded(); len(unknown) > 0 {
		return cfg, fmt.Errorf("%s: unknown setting %q", path, unknown[0].String())
	}
	for id, choice := range cfg.Devices {
		if choice != Dark && choice != Standby && choice != Leave {
			return cfg, fmt.Errorf("%s: %s must be dark, standby or leave, not %q", path, id, choice)
		}
	}
	if cfg.Devices == nil {
		cfg.Devices = map[string]Choice{}
	}
	return cfg, nil
}

// Save writes the config file.
func (c Config) Save() error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Replace the file at once, so that nobody reads half of it. If it is a
	// symlink, e.g. into a dotfiles repository, replace what it points to.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}
	if err := os.WriteFile(path+".tmp", c.encode(), 0o644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}

func (c Config) encode() []byte {
	var b strings.Builder
	fmt.Fprintf(&b, `# Settings for possum. "possum set" and the settings window rewrite this file.

# Lock the session; typing the password then wakes the PC.
lock = %v
# Turn monitors off.
monitors = %v
# Also turn off devices that only OpenRGB can control.
openrgb = %v
# OpenRGB profile to load when waking up, or empty.
openrgb_profile = %s

# Exceptions, by the names that "possum devices" shows: "leave" keeps something
# as it is, "standby" is a gentler way to turn a monitor off.
[devices]
`, c.Lock, c.Monitors, c.OpenRGB, quote(c.OpenRGBProfile))
	for _, id := range slices.Sorted(maps.Keys(c.Devices)) {
		if c.Devices[id] != Dark {
			fmt.Fprintf(&b, "%s = %s\n", quote(id), quote(string(c.Devices[id])))
		}
	}
	return []byte(b.String())
}

// quote makes a TOML string, which has the same escapes as JSON.
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
