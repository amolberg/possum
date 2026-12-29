package display

import (
	"slices"
	"testing"

	"github.com/amolberg/possum/internal/config"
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
	want := []Monitor{{Name: "HDMI-A-2", Method: PowerOff, Bus: 5}, {Name: "DP-4", Method: PowerOff, Bus: 7}}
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

func TestPlan(t *testing.T) {
	monitors := []Monitor{{Name: "A", Method: PowerOff}, {Name: "B", Method: Standby}, {Name: "C", Method: PowerOff}}
	for name, test := range map[string]struct {
		choices    map[string]config.Choice
		off, stuck string
	}{
		"defaults":                    {nil, "A:ddc B:dpms C:ddc ", ""},
		"standby on request":          {map[string]config.Choice{"A": config.Standby}, "A:dpms B:dpms C:ddc ", ""},
		"one left on blocks standby":  {map[string]config.Choice{"C": config.Leave}, "A:ddc ", "B:dpms "},
		"standby falls back to power": {map[string]config.Choice{"A": config.Standby, "B": config.Leave}, "A:ddc C:ddc ", ""},
	} {
		off, stuck := Plan(monitors, func(name string) config.Choice {
			if c, ok := test.choices[name]; ok {
				return c
			}
			return config.Dark
		})
		if got := describe(off); got != test.off {
			t.Errorf("%s: off is %q", name, got)
		}
		if got := describe(stuck); got != test.stuck {
			t.Errorf("%s: stuck is %q", name, got)
		}
	}
}

func describe(monitors []Monitor) string {
	s := ""
	for _, m := range monitors {
		s += m.Name + ":" + string(m.Method) + " "
	}
	return s
}

func TestModelFromEDID(t *testing.T) {
	edid := func(brand uint16, model string) []byte {
		e := make([]byte, 128)
		e[8], e[9] = byte(brand>>8), byte(brand)
		copy(e[72:], "\x00\x00\x00\xfc\x00"+model+"\n    ")
		return e
	}
	const gsm, apt = 7<<10 | 19<<5 | 13, 1<<10 | 16<<5 | 20
	for _, test := range []struct {
		edid []byte
		want string
	}{
		{edid(gsm, "LG ULTRA"), "LG ULTRA"},
		{edid(gsm, "ULTRA"), "LG ULTRA"},
		{edid(apt, "HDMI"), "Monitor"},
		{nil, "Monitor"},
	} {
		if got := modelFromEDID(test.edid); got != test.want {
			t.Errorf("got %q, want %q", got, test.want)
		}
	}
}
