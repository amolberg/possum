package openrgb

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestModeRoundTrip(t *testing.T) {
	m := Mode{Name: "Wave", Flags: 0x21, SpeedMin: 1, SpeedMax: 9, BrightnessMax: 100, ColorsMin: 1, ColorsMax: 2,
		Speed: 5, Brightness: 80, Direction: 3, ColorMode: 2, Colors: []uint32{0xFF, 0xFF00}}
	r := &reader{data: appendMode(nil, m)}
	if got := r.mode(); !reflect.DeepEqual(got, m) || r.failed || len(r.data) != 0 {
		t.Errorf("got %+v, failed %v, %d bytes left", got, r.failed, len(r.data))
	}
}

func TestMalformedPackets(t *testing.T) {
	// Must neither panic nor be accepted, wherever the data ends.
	full := appendU32(nil, 0, uint32(Mouse))
	for _, s := range []string{"name", "vendor", "description", "version", "serial", "HID: /dev/hidraw1"} {
		full = appendString(full, s)
	}
	full = append(full, 1, 0) // one mode
	full = appendMode(appendU32(full, 0), Mode{Name: "Off"})
	for n := range len(full) {
		if _, err := parseController(1, full[:n]); err == nil {
			t.Errorf("accepted %d of %d bytes", n, len(full))
		}
	}
}

func TestDark(t *testing.T) {
	leds := []uint32{1, 2}
	for name, test := range map[string]struct {
		modes []Mode
		want  string
		ok    bool
	}{
		"off mode":     {[]Mode{{Name: "Direct", Flags: flagPerLEDColor}, {Name: "off"}}, "off", true},
		"direct":       {[]Mode{{Name: "Reactive", Flags: flagPerLEDColor}, {Name: "Direct", Flags: flagPerLEDColor}}, "Direct", true},
		"mode color":   {[]Mode{{Name: "Rainbow"}, {Name: "Static", Flags: flagModeColors, ColorsMin: 1}}, "Static", true},
		"brightness":   {[]Mode{{Name: "Rainbow", Flags: flagBrightness, Brightness: 5}}, "Rainbow", true},
		"never dark":   {[]Mode{{Name: "Rainbow", Flags: flagBrightness, BrightnessMin: 1}}, "", false},
		"no modes yet": {nil, "", false},
	} {
		look, ok := Controller{Modes: test.modes, Colors: leds}.Dark()
		if ok != test.ok || look.Mode.Name != test.want {
			t.Errorf("%s: got %q, %v", name, look.Mode.Name, ok)
		}
		if ok && name != "brightness" && !look.IsDark() {
			t.Errorf("%s: %+v is not dark", name, look)
		}
	}
	if leds[0] != 1 {
		t.Error("Dark changed the controller")
	}
}

func TestPrivateConfig(t *testing.T) {
	var user map[string]json.RawMessage
	json.Unmarshal([]byte(`{
		"Detectors": {"detectors": {"Some Mouse": false, "Philips Hue": true}},
		"PhilipsHueDevices": {"bridges": [{}]},
		"LEDStripDevices": {"devices": [{"name": "a", "protocol": "basic_i2c"}, {"name": "b", "protocol": "adalight"}]},
		"Other": {"keep": 1}
	}`), &user)
	data, err := privateConfig(user, []string{"MSI GPU"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Detectors       struct{ Detectors map[string]bool }
		LEDStripDevices struct{ Devices []struct{ Name string } }
		Hue             any `json:"PhilipsHueDevices"`
		Other           any
	}
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	for _, detector := range []string{"Some Mouse", "Philips Hue", "MSI GPU"} {
		if enabled, ok := got.Detectors.Detectors[detector]; enabled || !ok {
			t.Errorf("%s is not disabled", detector)
		}
	}
	if strips := got.LEDStripDevices.Devices; len(strips) != 1 || strips[0].Name != "b" {
		t.Errorf("LED strips: %+v", strips)
	}
	if got.Hue != nil || got.Other == nil {
		t.Error("wrong sections were removed")
	}
}

// TestRealServer runs OpenRGB with the pretend devices it has for debugging.
func TestRealServer(t *testing.T) {
	if os.Getenv("POSSUM_TEST_OPENRGB") == "" {
		t.Skip("run \"make test-openrgb\" to test with a real OpenRGB server")
	}
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	os.MkdirAll(filepath.Join(home, "OpenRGB", "profiles"), 0o700)
	// possum must not touch real hardware here, so only one detector is on.
	os.WriteFile(filepath.Join(home, "OpenRGB", "OpenRGB.json"), []byte(`{"DebugDevices": {"devices": [
		{"type": "keyboard"}, {"type": "mouse"}, {"type": "argb"}]}}`), 0o600)

	c, err := Start(t.Context(), filepath.Join(home, "server"), allDetectors(t))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Server().Stop()
	defer c.Close()
	controllers, err := c.Controllers()
	if err != nil {
		t.Fatal(err)
	}
	if len(controllers) != 3 {
		t.Fatalf("found %d devices", len(controllers))
	}
	for _, controller := range controllers {
		t.Run(controller.Name, func(t *testing.T) {
			reload := func() (Controller, Look) {
				t.Helper()
				now, err := c.Controller(controller.ID)
				if err != nil {
					t.Fatal(err)
				}
				look, ok := now.Current()
				if !ok {
					t.Fatal("no active mode")
				}
				return now, look
			}
			for _, zone := range controller.Unsized() {
				if err := c.ResizeZone(controller.ID, zone, controller.Zones[zone].LEDsMax); err != nil {
					t.Fatal(err)
				}
			}
			now, look := reload()
			if len(now.Unsized()) != 0 || len(look.Colors) == 0 {
				t.Fatalf("zones without LEDs: %v of %+v", now.Unsized(), now.Zones)
			}
			lit := look
			lit.Colors = slices.Repeat([]uint32{0x00FF8000}, len(look.Colors))
			if err := c.Show(controller.ID, look, lit); err != nil {
				t.Fatal(err)
			}
			now, before := reload()
			if before.IsDark() {
				t.Fatal("still dark after lighting it")
			}
			dark, ok := now.Dark()
			if !ok {
				t.Fatal("no way to turn it off")
			}
			if err := c.Show(controller.ID, before, dark); err != nil {
				t.Fatal(err)
			}
			if _, look := reload(); !look.IsDark() {
				t.Error("not dark")
			}
			if err := c.Show(controller.ID, dark, before); err != nil {
				t.Fatal(err)
			}
			if _, after := reload(); !reflect.DeepEqual(after, before) {
				t.Errorf("not restored: %+v", after.Mode)
			}
		})
	}
}

// allDetectors returns the names of all hardware detectors, taken from the
// config that OpenRGB writes when it starts.
func allDetectors(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile("testdata/detectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		t.Fatal(err)
	}
	return names
}
