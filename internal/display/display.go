// Package display turns monitors off and on.
//
// The preferred way is DDC/CI, the monitor's own control channel, because then
// moving the mouse doesn't light anything up. Monitors that can't be woken
// through DDC/CI are put in standby by the desktop instead (DPMS). That always
// works, but any input wakes them, so KeepOff has to be called now and then.
package display

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Monitor is one connected monitor.
type Monitor struct {
	Name   string `json:"name"`
	Method string `json:"method"`        // "ddc" or "dpms"
	Bus    int    `json:"bus,omitempty"` // I2C bus, for ddc
}

// Values of the DDC/CI power mode feature (VCP code D6). There is also 5, which
// acts like the power button. Never use it: many monitors stop listening then,
// and can only be switched on by hand.
const (
	powerOn  = "1"
	powerOff = "4"
)

// Detect finds the monitors and how to control them, following the configured
// method.
func Detect(ctx context.Context, method string) ([]Monitor, error) {
	if method == "none" {
		return nil, nil
	}
	var viaDDC []Monitor
	if method == "auto" {
		// Without ddcutil, everything falls back to DPMS.
		out, _ := run(ctx, "ddcutil", "detect", "--brief")
		viaDDC = parseDetect(out)
		var wg sync.WaitGroup
		for i := range viaDDC {
			wg.Go(func() {
				caps, _ := run(ctx, "ddcutil", "--bus", strconv.Itoa(viaDDC[i].Bus), "capabilities")
				if !wakesFromOff(caps) {
					viaDDC[i].Method = "dpms"
				}
			})
		}
		wg.Wait()
	}
	var monitors []Monitor
	for _, name := range connected() {
		m := Monitor{Name: name, Method: "dpms"}
		for _, d := range viaDDC {
			if d.Name == name && d.Method == "ddc" {
				m = d
			}
		}
		monitors = append(monitors, m)
	}
	return monitors, nil
}

// Off turns the monitors off.
func Off(ctx context.Context, monitors []Monitor) error {
	err := eachDDC(monitors, func(bus string) error { return setPower(ctx, bus, powerOff) })
	if usesDPMS(monitors) {
		err = errors.Join(err, dpms(ctx, "off"))
	}
	return err
}

// KeepOff puts monitors back in standby if some input woke them.
func KeepOff(ctx context.Context, monitors []Monitor) error {
	for _, m := range monitors {
		if m.Method != "dpms" {
			continue
		}
		states, _ := filepath.Glob("/sys/class/drm/card*-" + m.Name + "/dpms")
		for _, state := range states {
			if data, _ := os.ReadFile(state); strings.TrimSpace(string(data)) == "On" {
				return dpms(ctx, "off")
			}
		}
	}
	return nil
}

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
	return slices.ContainsFunc(monitors, func(m Monitor) bool { return m.Method == "dpms" })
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
		if m.Method != "ddc" {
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
			monitors = append(monitors, Monitor{Method: "ddc"})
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

// connected lists the connectors with a monitor attached, e.g. "DP-3".
func connected() []string {
	statuses, _ := filepath.Glob("/sys/class/drm/card*-*/status")
	var names []string
	for _, status := range statuses {
		if data, _ := os.ReadFile(status); strings.TrimSpace(string(data)) == "connected" {
			names = append(names, connectorName(filepath.Base(filepath.Dir(status))))
		}
	}
	return names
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
