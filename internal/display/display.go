// Package display turns monitors off and on.
//
// The preferred way is DDC/CI, the monitor's own control channel, because then
// moving the mouse doesn't light anything up. Monitors that can't be woken
// through DDC/CI are put in standby by the desktop instead (DPMS). That always
// works, but any input wakes them, so LitUp has to be checked now and then.
// Package input hides most input from the desktop, but not always all of it.
package display

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amolberg/possum/internal/config"
)

// Method is a way to turn a monitor off.
type Method string

const (
	PowerOff Method = "ddc"  // through DDC/CI, like switching it off by hand
	Standby  Method = "dpms" // by the desktop
)

// Monitor is one connected monitor.
type Monitor struct {
	Name   string `json:"name"` // connector, e.g. "DP-3"
	Model  string `json:"model"`
	Method Method `json:"method"`
	Bus    int    `json:"bus,omitempty"` // I2C bus, for PowerOff
}

// Values of the DDC/CI power mode feature (VCP code D6). There is also 5, which
// acts like the power button. Never use it: many monitors stop listening then,
// and can only be switched on by hand.
const (
	powerOn  = "1"
	powerOff = "4"
)

// Detect finds the connected monitors, each with the best method it supports.
func Detect(ctx context.Context) []Monitor {
	// Without ddcutil, everything falls back to standby.
	out, _ := run(ctx, "ddcutil", "detect", "--brief")
	viaDDC := parseDetect(out)
	var wg sync.WaitGroup
	for i := range viaDDC {
		wg.Go(func() {
			caps, _ := run(ctx, "ddcutil", "--bus", strconv.Itoa(viaDDC[i].Bus), "capabilities")
			if !wakesFromOff(caps) {
				viaDDC[i].Method = Standby
			}
		})
	}
	wg.Wait()

	var monitors []Monitor
	for name, dir := range connected() {
		m := Monitor{Name: name, Method: Standby}
		for _, d := range viaDDC {
			if d.Name == name {
				m = d
			}
		}
		edid, _ := os.ReadFile(dir + "/edid")
		m.Model = modelFromEDID(edid)
		monitors = append(monitors, m)
	}
	slices.SortFunc(monitors, func(a, b Monitor) int { return strings.Compare(a.Name, b.Name) })
	return monitors
}

// Connectors lists the connectors that have a monitor attached.
func Connectors() []string { return slices.Sorted(maps.Keys(connected())) }

// CanStandby reports whether possum can put monitors in standby on this
// desktop.
func CanStandby() bool {
	_, err := exec.LookPath("kscreen-doctor")
	return err == nil
}

// Plan decides how to turn off the monitors according to the user's choices.
//
// The desktop can only put all monitors in standby at once. So if one has to
// stay on, the others can only be powered off; those that can't be powered off
// safely are returned as stuck and stay on too.
func Plan(monitors []Monitor, choice func(name string) config.Choice) (off, stuck []Monitor) {
	leaveAny := slices.ContainsFunc(monitors, func(m Monitor) bool { return choice(m.Name) == config.Leave })
	for _, m := range monitors {
		wanted := choice(m.Name)
		switch {
		case wanted == config.Leave:
		case leaveAny && m.Method == Standby:
			stuck = append(stuck, m)
		default:
			if wanted == config.Standby && !leaveAny {
				m.Method = Standby
			}
			off = append(off, m)
		}
	}
	return off, stuck
}

// Off turns the monitors off.
func Off(ctx context.Context, monitors []Monitor) error {
	err := eachDDC(monitors, func(bus string) error { return setPower(ctx, bus, powerOff) })
	if usesDPMS(monitors) {
		err = errors.Join(err, dpms(ctx, "off"))
	}
	return err
}

// LitUp reports whether some input woke monitors that were in standby.
func LitUp(monitors []Monitor) bool {
	for _, m := range monitors {
		if m.Method != Standby {
			continue
		}
		states, _ := filepath.Glob("/sys/class/drm/card*-" + m.Name + "/dpms")
		for _, state := range states {
			if data, _ := os.ReadFile(state); strings.TrimSpace(string(data)) == "On" {
				return true
			}
		}
	}
	return false
}

// StandbyAgain puts monitors that LitUp back in standby.
func StandbyAgain(ctx context.Context) error { return dpms(ctx, "off") }

// On turns the monitors back on.
func On(ctx context.Context, monitors []Monitor) error {
	var err error
	if usesDPMS(monitors) {
		err = dpms(ctx, "on")
	}
	return errors.Join(err, eachDDC(monitors, func(bus string) error {
		// Monitors can take several seconds to answer after having been off.
		ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		for {
			err := setPower(ctx, bus, powerOn)
			if err == nil {
				if out, _ := run(ctx, "ddcutil", "--bus", bus, "--terse", "getvcp", "D6"); isOn(out) {
					return nil
				}
			}
			select {
			case <-ctx.Done():
				return errors.New("did not confirm that it is on; press its power button if it is dark")
			case <-time.After(500 * time.Millisecond):
			}
		}
	}))
}

func usesDPMS(monitors []Monitor) bool {
	return slices.ContainsFunc(monitors, func(m Monitor) bool { return m.Method == Standby })
}

func setPower(ctx context.Context, bus, value string) error {
	// Verifying would fail: monitors don't answer while they switch.
	_, err := run(ctx, "ddcutil", "--bus", bus, "--noverify", "setvcp", "D6", value)
	return err
}

// eachDDC runs fn for all monitors controlled through DDC/CI at once.
func eachDDC(monitors []Monitor, fn func(bus string) error) error {
	errs := make([]error, len(monitors))
	var wg sync.WaitGroup
	for i, m := range monitors {
		if m.Method != PowerOff {
			continue
		}
		wg.Go(func() {
			if err := fn(strconv.Itoa(m.Bus)); err != nil {
				errs[i] = fmt.Errorf("monitor %s: %w", m.Name, err)
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func dpms(ctx context.Context, state string) error {
	_, err := run(ctx, "kscreen-doctor", "--dpms", state)
	return err
}

// parseDetect reads the output of "ddcutil detect --brief".
func parseDetect(out string) []Monitor {
	var monitors []Monitor
	valid := false
	for line := range strings.Lines(out) {
		if strings.HasPrefix(line, "Display ") {
			valid = true
			monitors = append(monitors, Monitor{Method: PowerOff})
		} else if line != "\n" && !strings.HasPrefix(line, " ") {
			valid = false // "Invalid display"
		}
		key, value, _ := strings.Cut(strings.TrimSpace(line), ":")
		value = strings.TrimSpace(value)
		if !valid {
			continue
		}
		m := &monitors[len(monitors)-1]
		switch key {
		case "I2C bus":
			m.Bus, _ = strconv.Atoi(strings.TrimPrefix(value, "/dev/i2c-"))
		case "DRM connector":
			m.Name = connectorName(value)
		}
	}
	return monitors
}

// wakesFromOff reads the output of "ddcutil capabilities" and reports whether
// it is safe to turn the monitor off through DDC/CI. It isn't if the monitor
// lists its power modes, and the one that keeps it listening is missing.
func wakesFromOff(caps string) bool {
	inFeature, listed := false, false
	for line := range strings.Lines(caps) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Feature:") {
			inFeature = strings.HasPrefix(line, "Feature: D6")
		} else if inFeature && strings.HasPrefix(line, "04:") {
			return true
		} else if inFeature && strings.HasPrefix(line, "05:") {
			listed = true
		}
	}
	return !listed
}

// isOn reads the output of "ddcutil --terse getvcp D6", e.g. "VCP D6 SNC x01".
func isOn(out string) bool {
	fields := strings.Fields(out)
	return len(fields) > 0 && fields[len(fields)-1] == "x01"
}

// connected maps the connectors that have a monitor attached, e.g. "DP-3", to
// their sysfs directories.
func connected() map[string]string {
	statuses, _ := filepath.Glob("/sys/class/drm/card*-*/status")
	dirs := map[string]string{}
	for _, status := range statuses {
		if data, _ := os.ReadFile(status); strings.TrimSpace(string(data)) == "connected" {
			dir := filepath.Dir(status)
			dirs[connectorName(filepath.Base(dir))] = dir
		}
	}
	return dirs
}

var brands = map[string]string{
	"ACR": "Acer", "AOC": "AOC", "APP": "Apple", "AUS": "ASUS", "BNQ": "BenQ", "DEL": "Dell",
	"GBT": "Gigabyte", "GSM": "LG", "HWP": "HP", "IVM": "iiyama", "LEN": "Lenovo", "MSI": "MSI",
	"PHL": "Philips", "SAM": "Samsung", "SNY": "Sony", "VSC": "ViewSonic",
}

// modelFromEDID returns the brand and model that a monitor reports.
func modelFromEDID(edid []byte) string {
	if len(edid) < 128 {
		return "Monitor"
	}
	id := uint16(edid[8])<<8 | uint16(edid[9]) // three letters of 5 bits
	brand := brands[string([]byte{'@' + byte(id>>10&31), '@' + byte(id>>5&31), '@' + byte(id&31)})]
	model := ""
	for offset := 54; offset < 126; offset += 18 {
		if d := edid[offset : offset+18]; bytes.HasPrefix(d, []byte{0, 0, 0, 0xFC}) {
			name, _, _ := strings.Cut(string(d[5:]), "\n")
			model = strings.TrimSpace(name)
		}
	}
	if model == "HDMI" { // what nameless monitors tend to report
		model = ""
	}
	switch {
	case model == "":
		return strings.TrimSpace(brand + " Monitor")
	case strings.HasPrefix(model, brand):
		return model
	}
	return brand + " " + model
}

// connectorName strips the card from a DRM connector: "card2-DP-3" -> "DP-3".
func connectorName(drm string) string {
	if _, name, ok := strings.Cut(drm, "-"); ok {
		return name
	}
	return drm
}

func run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil && !errors.Is(err, exec.ErrNotFound) {
		lastLine := strings.TrimSpace(string(out))
		lastLine = lastLine[strings.LastIndex(lastLine, "\n")+1:]
		err = fmt.Errorf("%s: %w: %s", name, err, lastLine)
	}
	return string(out), err
}
