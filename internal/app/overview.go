package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/amolberg/possum/internal/config"
	"github.com/amolberg/possum/internal/device"
	"github.com/amolberg/possum/internal/display"
	"github.com/amolberg/possum/internal/hardware"
)

// Status tells what playing dead does to a piece of hardware.
type Status string

const (
	Ready       Status = "ready"       // goes dark
	Left        Status = "left"        // stays on because the user wants it to
	Blocked     Status = "blocked"     // stays on because something is in the way
	Unsupported Status = "unsupported" // possum has no driver for it
)

const stuckReason = "stays on, because it only supports standby, and that works for all monitors or none"

// Limitations lists what no setting can change.
var Limitations = []string{
	"The case's power LED, network port LEDs and most USB power LEDs always stay on.",
	"Lit memory modules are not detected.",
}

// Item is one piece of hardware as shown to the user.
type Item struct {
	ID      string          `json:"id,omitempty"` // name for "possum set"; empty if unsupported
	Kind    hardware.Kind   `json:"kind"`
	Name    string          `json:"name"`
	Status  Status          `json:"status"`
	Detail  string          `json:"detail"`
	Choice  config.Choice   `json:"choice,omitempty"`
	Choices []config.Choice `json:"choices,omitempty"`
}

// Overview is everything the user can see and change.
type Overview struct {
	Asleep      bool     `json:"asleep"`
	Lock        bool     `json:"lock"`
	Monitors    bool     `json:"monitors"`
	Lights      bool     `json:"lights"` // motherboard and graphics card lighting while awake
	Hardware    []Item   `json:"hardware"`
	Limitations []string `json:"limitations"`
}

// Overview collects the state of all hardware and settings.
func (a *App) Overview(ctx context.Context) (Overview, error) {
	st, err := a.Store.Load()
	if err != nil {
		return Overview{}, err
	}
	lights, _ := a.Store.Lights()
	o := Overview{
		Asleep: st.Asleep(), Lock: a.Config.Lock, Monitors: a.Config.Monitors, Lights: lights,
		Limitations: Limitations,
	}
	drivers := device.Find()
	for _, d := range drivers {
		o.Hardware = append(o.Hardware, a.deviceItem(d, lights))
	}
	for _, h := range hardware.Find() {
		// Hardware with a driver is already listed.
		if !slices.ContainsFunc(drivers, func(d device.Device) bool {
			info := d.Info()
			return h.Kind == hardware.Motherboard && info.Kind == h.Kind || h.Path != "" && h.Path == info.Path
		}) {
			o.Hardware = append(o.Hardware, Item{
				Kind: h.Kind, Name: h.Name, Status: Unsupported, Detail: "not supported yet; if it has lights, they stay on",
			})
		}
	}
	o.Hardware = append(o.Hardware, a.monitorItems(display.Detect(ctx), display.CanStandby())...)
	slices.SortStableFunc(o.Hardware, func(x, y Item) int {
		return slices.Index(hardware.Kinds, x.Kind) - slices.Index(hardware.Kinds, y.Kind)
	})
	return o, nil
}

func (a *App) deviceItem(d device.Device, lights bool) Item {
	info := d.Info()
	item := Item{
		ID: info.ID, Kind: info.Kind, Name: info.Name, Status: Ready, Detail: info.Light + " goes dark",
		Choice: a.Config.For(info.ID), Choices: []config.Choice{config.Dark, config.Leave},
	}
	_, decorative := d.(device.Decorative)
	if err := d.Access(); err != nil {
		item.Status, item.Detail = Blocked, err.Error()
	} else if item.Choice == config.Leave {
		item.Status, item.Detail = Left, info.Light+" is left alone"
	} else if decorative && !lights {
		item.Detail = info.Light + " is always off"
	}
	return item
}

func (a *App) monitorItems(monitors []display.Monitor, canStandby bool) []Item {
	off, stuck := a.planMonitors(monitors)
	var items []Item
	for _, m := range monitors {
		item := Item{
			ID: m.Name, Kind: hardware.Monitor, Name: m.Model + " (" + m.Name + ")",
			Choice: a.Config.For(m.Name), Choices: []config.Choice{config.Dark, config.Leave},
		}
		if m.Method == display.PowerOff {
			item.Choices = []config.Choice{config.Dark, config.Standby, config.Leave}
		} else if item.Choice == config.Standby {
			item.Choice = config.Dark // the same thing for this monitor
		}
		is := func(o display.Monitor) bool { return o.Name == m.Name }
		if slices.ContainsFunc(stuck, is) {
			item.Status, item.Detail = Blocked, stuckReason
		} else if i := slices.IndexFunc(off, is); i < 0 {
			item.Status, item.Detail = Left, "stays on"
		} else if off[i].Method == display.PowerOff {
			item.Status, item.Detail = Ready, "powers off"
		} else if canStandby {
			item.Status, item.Detail = Ready, "goes to standby"
		} else {
			item.Status, item.Detail = Blocked, "standby needs KDE Plasma"
		}
		items = append(items, item)
	}
	return items
}

// Set changes one setting and saves the config.
func (a *App) Set(name, value string) error {
	// Read the config again while holding the lock, or two changes at the same
	// time would undo each other.
	unlock, err := a.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if a.Config, err = config.Load(); err != nil {
		return err
	}
	onOff := func(on, off string) (bool, error) {
		if value != on && value != off {
			return false, fmt.Errorf("%s must be %s or %s", name, on, off)
		}
		return value == on, nil
	}
	switch name {
	case "lock":
		a.Config.Lock, err = onOff("on", "off")
	case "monitors":
		a.Config.Monitors, err = onOff("dark", "leave")
	default:
		connectors := display.Connectors()
		known := connectors
		for _, d := range device.Find() {
			known = append(known, d.Info().ID)
		}
		for id := range a.Config.Devices { // may be unplugged right now
			known = append(known, id)
		}
		i := slices.IndexFunc(known, func(id string) bool { return strings.EqualFold(id, name) })
		if i < 0 {
			return fmt.Errorf("there is no setting or device called %q; see \"possum devices\"", name)
		}
		choice := config.Choice(value)
		if choice == config.Standby && !slices.Contains(connectors, known[i]) {
			return errors.New("only monitors can go to standby")
		}
		if choice != config.Dark && choice != config.Standby && choice != config.Leave {
			return fmt.Errorf("%s must be dark or leave, or standby for monitors", known[i])
		}
		a.Config.Devices[known[i]] = choice
	}
	if err != nil {
		return err
	}
	return a.Config.Save()
}
