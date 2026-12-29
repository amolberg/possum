// Package app implements what possum does: play dead and wake up.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/amolberg/possum/internal/config"
	"github.com/amolberg/possum/internal/device"
	"github.com/amolberg/possum/internal/display"
	"github.com/amolberg/possum/internal/input"
	"github.com/amolberg/possum/internal/session"
	"github.com/amolberg/possum/internal/state"
)

// WatchCommand is the hidden subcommand that Sleep runs in the background.
const WatchCommand = "_watch"

var (
	ErrAsleep = errors.New("already playing dead")
	ErrAwake  = errors.New("already awake")
)

// App ties the config, the saved state and the hardware together.
type App struct {
	Config config.Config
	Store  *state.Store
}

// New loads the config and opens the state directory.
func New() (*App, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	store, err := state.Open()
	if err != nil {
		return nil, err
	}
	return &App{cfg, store}, nil
}

// planMonitors decides which monitors to turn off, and how.
func (a *App) planMonitors(monitors []display.Monitor) (off, stuck []display.Monitor) {
	return display.Plan(monitors, func(name string) config.Choice {
		if !a.Config.Monitors {
			return config.Leave
		}
		return a.Config.For(name)
	})
}

// Sleep makes the PC look dead. If wakeAfter isn't zero, it wakes up by itself
// after that time. Problems with single devices don't stop the others; they are
// returned as warnings.
func (a *App) Sleep(ctx context.Context, wakeAfter time.Duration) (warnings []string, err error) {
	unlock, err := a.Store.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	previous, err := a.Store.Load()
	if err != nil {
		return nil, err
	}
	if previous.Asleep() {
		return nil, ErrAsleep
	}

	st := &state.State{Since: time.Now(), BootID: state.BootID(), Devices: map[string]json.RawMessage{}}
	if previous != nil {
		// Something was left dark last time, so its older snapshot is the one
		// with the user's settings.
		maps.Copy(st.Devices, previous.Devices)
	}
	warn := func(err error) { st.Warnings = append(st.Warnings, err.Error()) }

	// Learn everything needed to undo this, and store it, before changing
	// anything.
	var monitors []display.Monitor
	var monitorsFound sync.WaitGroup
	if a.Config.Monitors {
		monitorsFound.Go(func() { monitors = display.Detect(ctx) })
	}
	devices := device.Find()
	if a.usesOpenRGB() {
		rgb, rgbErr := a.connectRGB(ctx, devices, nil, a.wantsAny)
		if rgbErr != nil {
			warn(rgbErr)
		}
		// Ended again, unless some device needs it until the PC wakes up.
		defer func() {
			if st.OpenRGB == nil || err != nil {
				rgb.close()
			}
		}()
		devices = append(devices, rgb.devices...)
		if a.wantsAny(rgb.list()) {
			st.OpenRGB = rgb.server()
		}
	}
	var usable []device.Device
	for _, d := range devices {
		if a.Config.For(d.Info().ID) == config.Leave {
			continue
		}
		err := d.Access()
		if err == nil {
			var snapshot json.RawMessage
			if snapshot, err = d.Snapshot(ctx); err == nil {
				if _, ok := st.Devices[d.Info().ID]; !ok {
					st.Devices[d.Info().ID] = snapshot
				}
				usable = append(usable, d)
				continue
			}
		}
		warn(fmt.Errorf("%s: %w", d.Info().Name, err))
	}
	monitorsFound.Wait()
	if a.Config.Monitors {
		var stuck []display.Monitor
		st.Monitors, stuck = a.planMonitors(monitors)
		for _, m := range stuck {
			warn(fmt.Errorf("monitor %s: %s", m.Name, stuckReason))
		}
	}
	if err := a.Store.Save(st); err != nil {
		return nil, err
	}

	// Lock first: if that fails, the PC must neither go dark with the desktop
	// open to anyone, nor without its way to wake up.
	if a.Config.Lock {
		err := lockDesktop(ctx)
		if errors.Is(err, session.ErrNoDesktop) {
			warn(errors.New("nobody is logged in at the screen, so only \"possum wake\" can wake the PC"))
		} else if err != nil {
			return nil, errors.Join(fmt.Errorf("could not lock the session: %w", err), a.revert(previous))
		}
	}
	if st.Watcher, err = startWatcher(wakeAfter); err != nil {
		return nil, errors.Join(err, a.revert(previous))
	}
	if err := a.Store.Save(st); err != nil {
		stopWatcher(st.Watcher)
		return nil, err
	}

	errs := forEach(usable, func(d device.Device) error { return d.Dark(ctx) })
	errs = append(errs, display.Off(ctx, st.Monitors))
	for _, err := range errs {
		if err != nil {
			warn(err)
		}
	}
	return st.Warnings, a.Store.Save(st)
}

// revert puts the saved state back to what it was before a failed Sleep.
func (a *App) revert(previous *state.State) error {
	if previous == nil {
		return a.Store.Clear()
	}
	return a.Store.Save(previous)
}

// Wake puts everything back. What can't be restored stays in the saved state,
// so that waking can be tried again.
func (a *App) Wake(ctx context.Context) error {
	unlock, err := a.Store.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	st, err := a.Store.Load()
	if err != nil {
		return err
	}
	if st == nil {
		return ErrAwake
	}
	if st.BootID == state.BootID() && st.Watcher != os.Getpid() {
		stopWatcher(st.Watcher)
	}
	st.Watcher = 0
	st.Warnings = nil

	monitors := make(chan error, 1)
	go func() { monitors <- display.On(ctx, st.Monitors) }()
	lights, _ := a.Store.Lights()
	found := device.Find()
	var rgb rgbSession
	var rgbErr error
	isNative := func(id string) bool {
		return slices.ContainsFunc(found, func(d device.Device) bool { return d.Info().ID == id })
	}
	if a.usesOpenRGB() && slices.ContainsFunc(slices.Collect(maps.Keys(st.Devices)), func(id string) bool { return !isNative(id) }) {
		rgb, rgbErr = a.connectRGB(ctx, found, st.OpenRGB, func([]listed) bool { return true })
		found = append(found, rgb.devices...)
	}
	var asleep []device.Device
	for _, d := range found {
		if _, ok := st.Devices[d.Info().ID]; ok {
			asleep = append(asleep, d)
		}
	}
	errs := forEach(asleep, func(d device.Device) error {
		if _, ok := d.(device.Decorative); ok && !lights {
			return nil
		}
		return d.Restore(ctx, st.Devices[d.Info().ID])
	})
	for i, d := range asleep {
		if errs[i] == nil {
			delete(st.Devices, d.Info().ID)
		}
	}
	if rgb.conn != nil {
		if a.Config.OpenRGBProfile != "" {
			if err := rgb.conn.LoadProfile(a.Config.OpenRGBProfile); err != nil {
				rgbErr = fmt.Errorf("OpenRGB profile %s: %w", a.Config.OpenRGBProfile, err)
			}
		}
		if rgb.server() != nil {
			// OpenRGB confirms before the devices have received everything.
			time.Sleep(time.Second)
		}
		rgb.close()
		st.OpenRGB = nil
	}
	monitorErr := <-monitors
	if monitorErr == nil {
		st.Monitors = nil
	}
	if len(st.Devices) == 0 && monitorErr == nil {
		return errors.Join(a.Store.Clear(), rgbErr)
	}
	var missing []string
	for id := range st.Devices {
		if !slices.ContainsFunc(asleep, func(d device.Device) bool { return d.Info().ID == id }) {
			missing = append(missing, id)
		}
	}
	err = errors.Join(append(errs, monitorErr, rgbErr)...)
	if len(missing) > 0 {
		err = errors.Join(err, fmt.Errorf("not connected: %s", strings.Join(missing, ", ")))
	}
	st.Warnings = []string{err.Error()}
	return errors.Join(fmt.Errorf("%w\nrun \"possum wake\" to try again", err), a.Store.Save(st))
}

// Try turns a single device off, waits, and restores it. The session isn't
// locked and everything else stays as it is.
func (a *App) Try(ctx context.Context, id string, wait time.Duration, report func(string)) error {
	name, err := a.tryDark(ctx, id)
	if name == "" {
		return err
	}
	if err == nil {
		report(fmt.Sprintf("%s should be dark now, for %s.", name, wait))
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
	}
	// Restore it even if this was interrupted or went wrong halfway.
	if err := errors.Join(err, a.Wake(context.WithoutCancel(ctx))); err != nil {
		return err
	}
	report("Restored. It should look as it did before.")
	return nil
}

// tryDark turns a device off after saving what is needed to restore it. The
// name is empty if nothing was changed.
func (a *App) tryDark(ctx context.Context, id string) (name string, err error) {
	unlock, err := a.Store.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if st, err := a.Store.Load(); err != nil {
		return "", err
	} else if st != nil {
		return "", errors.New("something is still turned off; run \"possum wake\" first")
	}
	st := &state.State{Since: time.Now(), BootID: state.BootID()}
	devices := device.Find()
	is := func(d device.Device) bool { return strings.EqualFold(d.Info().ID, id) }
	if a.usesOpenRGB() && !slices.ContainsFunc(devices, is) {
		rgb, err := a.connectRGB(ctx, devices, nil, func([]listed) bool { return true })
		if err != nil {
			return "", err
		}
		defer func() {
			if name == "" {
				rgb.close()
			}
		}()
		devices = rgb.devices
		st.OpenRGB = rgb.server()
	}
	i := slices.IndexFunc(devices, is)
	if i < 0 {
		return "", fmt.Errorf("there is no device called %q; see \"possum devices\"", id)
	}
	d := devices[i]
	if err := d.Access(); err != nil {
		return "", err
	}
	snapshot, err := d.Snapshot(ctx)
	if err != nil {
		return "", err
	}
	st.Devices = map[string]json.RawMessage{d.Info().ID: snapshot}
	if err := a.Store.Save(st); err != nil {
		return "", err
	}
	return d.Info().Name, d.Dark(ctx)
}

// Watch runs in the background while playing dead. It keeps the system from
// suspending, keeps the monitors off unless someone wants to unlock the PC, and
// wakes the PC when that happened or the time is up.
func (a *App) Watch(ctx context.Context, wakeAfter time.Duration) error {
	if inhibitor, err := session.Inhibit(ctx); err == nil {
		defer inhibitor.Close()
	}
	waitCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	wake := make(chan struct{}, 2)
	var in *input.Inputs // only if there is a lock screen to show
	if a.Config.Lock {
		if desktop, err := session.Desktop(ctx); err == nil {
			if a.Config.Monitors {
				in = input.Open()
				defer in.Close()
				in.Hold()
			}
			go func() {
				// Also wake if watching fails, or the user would have no way
				// left to do it.
				desktop.WaitUnlock(waitCtx)
				wake <- struct{}{}
			}()
		}
	}
	if wakeAfter > 0 {
		time.AfterFunc(wakeAfter, func() { wake <- struct{}{} })
	}
	screen := screen{app: a, in: in}
	// Often enough to beat most monitors, which need a second to light up.
	recheck := time.NewTicker(300 * time.Millisecond)
	defer recheck.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-wake:
			if in != nil {
				in.Close()
			}
			return a.Wake(ctx)
		case <-recheck.C:
			screen.check(ctx)
		}
	}
}

// SetLights switches decorative lighting on or off for good.
func (a *App) SetLights(ctx context.Context, on bool) error {
	var errs []error
	found := false
	for _, d := range device.Find() {
		light, ok := d.(device.Decorative)
		if !ok {
			continue
		}
		found = true
		if err := errors.Join(light.Access(), light.SetLighting(ctx, on, true)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", d.Info().Name, err))
		}
	}
	if !found {
		return errors.New("no supported motherboard or graphics card lighting found")
	}
	return errors.Join(append(errs, a.Store.SetLights(on))...)
}

// Login runs when the user logs in. It recovers from a reboot that happened
// while playing dead, and reapplies the lighting choice for hardware that
// forgets it.
func (a *App) Login(ctx context.Context) error {
	var errs []error
	if st, err := a.Store.Load(); err != nil {
		errs = append(errs, err)
	} else if st != nil && !st.Asleep() {
		errs = append(errs, a.Wake(ctx))
	}
	if on, chosen := a.Store.Lights(); chosen && !on {
		for _, d := range device.Find() {
			if light, ok := d.(device.Decorative); ok && a.Config.For(d.Info().ID) != config.Leave {
				errs = append(errs, light.SetLighting(ctx, false, false))
			}
		}
	}
	return errors.Join(errs...)
}

func lockDesktop(ctx context.Context) error {
	desktop, err := session.Desktop(ctx)
	if err != nil {
		return err
	}
	return desktop.Lock(ctx)
}

func startWatcher(wakeAfter time.Duration) (pid int, err error) {
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	cmd := exec.Command(self, WatchCommand, wakeAfter.String())
	// Its own session, so that it outlives the terminal or SSH connection.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Dir = "/"
	if err := cmd.Start(); err != nil {
		return 0, err
	}
	pid = cmd.Process.Pid // Release clears it
	return pid, cmd.Process.Release()
}

// stopWatcher ends the watcher, making sure the PID is still what it was.
func stopWatcher(pid int) {
	cmdline, _ := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if args := strings.Split(string(cmdline), "\x00"); pid > 0 && len(args) > 1 && args[1] == WatchCommand {
		syscall.Kill(pid, syscall.SIGTERM)
	}
}

// forEach runs fn on all devices at once and returns the errors in order.
func forEach(devices []device.Device, fn func(device.Device) error) []error {
	errs := make([]error, len(devices))
	var wg sync.WaitGroup
	for i, d := range devices {
		wg.Go(func() {
			if err := fn(d); err != nil {
				errs[i] = fmt.Errorf("%s: %w", d.Info().Name, err)
			}
		})
	}
	wg.Wait()
	return errs
}
