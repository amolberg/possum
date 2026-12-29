package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := load(path)
	if err != nil || !cfg.Lock || cfg.Monitors != "auto" {
		t.Errorf("defaults: %+v, %v", cfg, err)
	}
	for text, ok := range map[string]bool{
		"lock = false":             true,
		"ignore = [\"arctis\"]":    true,
		"monitors = \"none\"":      true,
		"monitors = \"unplug\"":    false,
		"locked = false # typo":    false,
		"lock = \"not a boolean\"": false,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := load(path); (err == nil) != ok {
			t.Errorf("%s: %v", text, err)
		}
	}
}
