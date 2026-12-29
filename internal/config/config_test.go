package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg, err := load(path)
	if err != nil || !cfg.Lock || !cfg.Monitors || cfg.For("aura") != Dark {
		t.Errorf("defaults: %+v, %v", cfg, err)
	}
	for text, ok := range map[string]bool{
		"lock = false":                      true,
		"monitors = false":                  true,
		"[devices]\ndygma = \"leave\"":      true,
		"[devices]\n\"DP-3\" = \"standby\"": true,
		"[devices]\ndygma = \"off\"":        false,
		"locked = false # typo":             false,
		"lock = \"not a boolean\"":          false,
	} {
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := load(path); (err == nil) != ok {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	saved := Config{Lock: false, Monitors: true, OpenRGBProfile: "my \"café\" \\ look", Devices: map[string]Choice{"HDMI-A-2": Standby, "dygma": Leave, "aura": Dark}}
	if err := saved.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.OpenRGBProfile != saved.OpenRGBProfile {
		t.Errorf("profile is %q", got.OpenRGBProfile)
	}
	if got.OpenRGB || got.Lock || !got.Monitors || got.For("HDMI-A-2") != Standby || got.For("dygma") != Leave || got.For("aura") != Dark {
		t.Errorf("got %+v", got)
	}
}
