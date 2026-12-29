// Package session deals with the user's login session through systemd-logind,
// which works the same on every desktop environment.
package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	login1       = "org.freedesktop.login1"
	managerPath  = dbus.ObjectPath("/org/freedesktop/login1")
	managerIface = login1 + ".Manager"
	sessionIface = login1 + ".Session"
)

// ErrNoDesktop means that the user isn't logged in at a screen.
var ErrNoDesktop = errors.New("no graphical session found")

// JoinDesktop points this process at the user's desktop. Processes started
// from SSH don't have the environment variables that programs such as
// kscreen-doctor need to reach it.
func JoinDesktop() {
	setDefault := func(name, value string) {
		if os.Getenv(name) == "" {
			os.Setenv(name, value)
		}
	}
	runtime := fmt.Sprintf("/run/user/%d", os.Getuid())
	setDefault("XDG_RUNTIME_DIR", runtime)
	setDefault("DBUS_SESSION_BUS_ADDRESS", "unix:path="+runtime+"/bus")
	if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DISPLAY") != "" {
		return
	}
	out, _ := exec.Command("systemctl", "--user", "show-environment").Output()
	for line := range strings.Lines(string(out)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), "=")
		switch name {
		case "WAYLAND_DISPLAY", "DISPLAY", "XAUTHORITY":
			setDefault(name, value)
		}
	}
}

// Session is the user's graphical session.
type Session struct {
	bus *dbus.Conn
	obj dbus.BusObject
}

// Desktop returns the session the user has open at the screen.
func Desktop(ctx context.Context) (*Session, error) {
	bus, err := dbus.SystemBus()
	if err != nil {
		return nil, err
	}
	var user dbus.ObjectPath
	err = bus.Object(login1, managerPath).CallWithContext(ctx, managerIface+".GetUser", 0, uint32(os.Getuid())).Store(&user)
	if err != nil {
		return nil, ErrNoDesktop
	}
	display, err := bus.Object(login1, user).GetProperty(login1 + ".User.Display")
	if err != nil {
		return nil, err
	}
	pair, _ := display.Value().([]any) // (session ID, object path)
	if len(pair) != 2 || pair[0] == "" {
		return nil, ErrNoDesktop
	}
	path, _ := pair[1].(dbus.ObjectPath)
	return &Session{bus, bus.Object(login1, path)}, nil
}

// Locked reports whether the lock screen is up.
func (s *Session) Locked() (bool, error) {
	v, err := s.obj.GetProperty(sessionIface + ".LockedHint")
	if err != nil {
		return false, err
	}
	locked, _ := v.Value().(bool)
	return locked, nil
}

// Lock locks the session and waits until the lock screen confirms.
func (s *Session) Lock(ctx context.Context) error {
	if err := s.obj.CallWithContext(ctx, sessionIface+".Lock", 0).Err; err != nil {
		return err
	}
	for range 50 {
		if locked, err := s.Locked(); err != nil || locked {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("the screen locker did not respond")
}

// WaitUnlock blocks until the session is unlocked.
func (s *Session) WaitUnlock(ctx context.Context) error {
	signals := make(chan *dbus.Signal, 16)
	s.bus.Signal(signals)
	defer s.bus.RemoveSignal(signals)
	err := s.bus.AddMatchSignalContext(ctx,
		dbus.WithMatchObjectPath(s.obj.Path()),
		dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
		dbus.WithMatchMember("PropertiesChanged"),
	)
	if err != nil {
		return err
	}
	for {
		// Checked after subscribing, so no change can slip by unnoticed.
		if locked, err := s.Locked(); err != nil || !locked {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case _, ok := <-signals:
			if !ok {
				return errors.New("lost connection to the system bus")
			}
		}
	}
}

// Inhibit keeps the system from suspending until the returned file is closed.
func Inhibit(ctx context.Context) (*os.File, error) {
	bus, err := dbus.SystemBus()
	if err != nil {
		return nil, err
	}
	var fd dbus.UnixFD
	err = bus.Object(login1, managerPath).CallWithContext(ctx, managerIface+".Inhibit", 0,
		"sleep:idle", "possum", "The PC only pretends to be off", "block").Store(&fd)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "inhibitor"), nil
}
