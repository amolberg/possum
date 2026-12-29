package state

import (
	"encoding/json"
	"testing"
)

func TestStore(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if st, err := s.Load(); st != nil || err != nil {
		t.Fatalf("new store: %v, %v", st, err)
	}
	saved := &State{BootID: "b", Devices: map[string]json.RawMessage{"dygma": json.RawMessage(`{"led.brightness":255}`), "aura": nil}}
	if err := s.Save(saved); err != nil {
		t.Fatal(err)
	}
	st, err := s.Load()
	if err != nil || st.BootID != "b" || len(st.Devices) != 2 {
		t.Fatalf("got %+v, %v", st, err)
	}
	var levels map[string]int
	if json.Unmarshal(st.Devices["dygma"], &levels); levels["led.brightness"] != 255 {
		t.Errorf("snapshot changed: %s", st.Devices["dygma"])
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Load(); st != nil {
		t.Error("state survived Clear")
	}
	if err := s.Clear(); err != nil {
		t.Errorf("clearing twice: %v", err)
	}
}

func TestAsleep(t *testing.T) {
	for name, test := range map[string]struct {
		st   *State
		want bool
	}{
		"nothing saved":      {nil, false},
		"playing dead":       {&State{Watcher: 1, BootID: BootID()}, true},
		"rebooted meanwhile": {&State{Watcher: 1, BootID: "other"}, false},
		"partly restored":    {&State{BootID: BootID()}, false},
	} {
		if got := test.st.Asleep(); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestLights(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, _ := Open()
	if on, chosen := s.Lights(); !on || chosen {
		t.Error("lights must be on, and not chosen, by default")
	}
	s.SetLights(false)
	if on, chosen := s.Lights(); on || !chosen {
		t.Error("choice was not remembered")
	}
}
