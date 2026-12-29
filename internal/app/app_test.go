package app

import (
	"sync"
	"testing"

	"github.com/amolberg/possum/internal/config"
	"github.com/amolberg/possum/internal/display"
	"github.com/amolberg/possum/internal/hardware"
)

func newTestApp(t *testing.T) *App {
	t.Helper()
	possum, err := New()
	if err != nil {
		t.Fatal(err)
	}
	return possum
}

func isolate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
}

func TestConcurrentSet(t *testing.T) {
	isolate(t)
	// Loaded before either change, as by two processes starting together.
	first, second := newTestApp(t), newTestApp(t)
	var wg sync.WaitGroup
	wg.Go(func() { first.Set("lock", "off") })
	wg.Go(func() { second.Set("monitors", "leave") })
	wg.Wait()
	if cfg := newTestApp(t).Config; cfg.Lock || cfg.Monitors {
		t.Errorf("a change was lost: %+v", cfg)
	}
}

func TestSetRejects(t *testing.T) {
	isolate(t)
	possum := newTestApp(t)
	for _, args := range [][2]string{{"lock", "maybe"}, {"monitors", "off"}, {"no-such-device", "leave"}} {
		if possum.Set(args[0], args[1]) == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestMonitorItems(t *testing.T) {
	monitors := []display.Monitor{
		{Name: "A", Model: "LG", Method: display.PowerOff},
		{Name: "B", Model: "ASUS", Method: display.Standby},
	}
	statuses := func(cfg config.Config, canStandby bool) string {
		s := ""
		for _, item := range (&App{Config: cfg}).monitorItems(monitors, canStandby) {
			if item.Kind != hardware.Monitor || item.Detail == "" {
				t.Errorf("incomplete item %+v", item)
			}
			s += item.ID + ":" + string(item.Status) + " "
		}
		return s
	}
	for name, test := range map[string]struct {
		cfg        config.Config
		canStandby bool
		want       string
	}{
		"defaults":          {config.Config{Monitors: true}, true, "A:ready B:ready "},
		"no KDE":            {config.Config{Monitors: true}, false, "A:ready B:blocked "},
		"all left on":       {config.Config{Monitors: false}, true, "A:left B:left "},
		"one left on":       {config.Config{Monitors: true, Devices: map[string]config.Choice{"A": config.Leave}}, true, "A:left B:blocked "},
		"other one left on": {config.Config{Monitors: true, Devices: map[string]config.Choice{"B": config.Leave}}, true, "A:ready B:left "},
	} {
		if got := statuses(test.cfg, test.canStandby); got != test.want {
			t.Errorf("%s: got %q, want %q", name, got, test.want)
		}
	}
}
