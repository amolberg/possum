package display

import (
	"slices"
	"testing"
)

func TestParseDetect(t *testing.T) {
	out := `Display 1
   I2C bus:          /dev/i2c-5
   DRM connector:    card2-HDMI-A-2
   Monitor:          GSM:LG ULTRAGEAR:1

Invalid display
   I2C bus:          /dev/i2c-6
   DRM connector:    card2-DP-3

Display 2
   I2C bus:          /dev/i2c-7
   DRM connector:    card2-DP-4
`
	want := []Monitor{{"HDMI-A-2", "ddc", 5}, {"DP-4", "ddc", 7}}
	if got := parseDetect(out); !slices.Equal(got, want) {
		t.Errorf("got %+v", got)
	}
	if got := parseDetect("No displays found.\n"); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

func TestWakesFromOff(t *testing.T) {
	const on = "         01: DPM: On,  DPMS: Off\n"
	for name, test := range map[string]struct {
		caps string
		want bool
	}{
		"soft off": {"   Feature: D6 (Power mode)\n      Values:\n" + on + "         04: DPM: Off, DPMS: Off\n", true},
		"only hard off": {"   Feature: D6 (Power mode)\n      Values:\n" + on +
			"         05: Write only value to turn off display\n   Feature: DC (Display Mode)\n         04: x\n", false},
		"not listed": {"   Feature: DC (Display Mode)\n         05: x\n", true},
	} {
		if got := wakesFromOff(test.caps); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestIsOn(t *testing.T) {
	if !isOn("VCP D6 SNC x01\n") || isOn("VCP D6 SNC x02\n") || isOn("VCP D6 ERR\n") || isOn("") {
		t.Error("misread power mode")
	}
}

func TestConnectorName(t *testing.T) {
	if got := connectorName("card2-HDMI-A-2"); got != "HDMI-A-2" {
		t.Errorf("got %q", got)
	}
}
