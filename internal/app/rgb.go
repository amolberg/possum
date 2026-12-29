package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/amolberg/possum/internal/config"
	"github.com/amolberg/possum/internal/device"
	"github.com/amolberg/possum/internal/openrgb"
	"github.com/amolberg/possum/internal/state"
)

const rgbCache = "openrgb-devices.json"

// rgbSession is a connection to OpenRGB along with the devices found there.
// The zero value stands for not using OpenRGB.
type rgbSession struct {
	conn    *openrgb.Conn
	devices []device.Device
}

// listed is what the overview needs to know about a device. Unlike a
// device.Device it can be stored.
type listed struct {
	Info    device.Info `json:"info"`
	Problem string      `json:"problem,omitempty"`
}

// server returns the OpenRGB server that possum itself is running, if any.
func (s *rgbSession) server() *openrgb.Process {
	if s.conn == nil {
		return nil
	}
	return s.conn.Server()
}

// close disconnects, and ends the server if possum started it.
func (s *rgbSession) close() {
	if s.conn == nil {
		return
	}
	server := s.server()
	s.conn.Close()
	if server != nil {
		server.Stop()
	}
	*s = rgbSession{}
}

func (a *App) usesOpenRGB() bool { return a.Config.OpenRGB && openrgb.Installed() }

// connectRGB connects to OpenRGB: to the server from earlier if there is one,
// to the user's own if it is running, or else to a new one. Starting one means
// probing the hardware for a few seconds, so that is skipped if the remembered
// devices are still current and needed says that none of them matters.
func (a *App) connectRGB(ctx context.Context, native []device.Device, earlier *openrgb.Process, needed func([]listed) bool) (rgbSession, error) {
	var conn *openrgb.Conn
	err := errors.New("no server yet")
	if earlier != nil {
		conn, err = openrgb.Reconnect(ctx, earlier)
	}
	if err != nil {
		conn, err = openrgb.ConnectRunning(ctx)
	}
	if errors.Is(err, openrgb.ErrTooOld) {
		return rgbSession{}, err
	}
	skip := device.SkipDetectors(native)
	if err != nil {
		if known, ok := a.rememberedRGB(skip); ok && !needed(known) {
			return rgbSession{}, nil
		}
		if conn, err = openrgb.Start(ctx, a.Store.Path("openrgb"), skip); err != nil {
			return rgbSession{}, err
		}
	}
	s := rgbSession{conn: conn}
	if s.devices, err = device.FindOpenRGB(conn, native); err != nil {
		s.close()
		return rgbSession{}, err
	}
	a.rememberRGB(skip, s.list())
	return s, nil
}

func (s *rgbSession) list() []listed {
	known := []listed{}
	for _, d := range s.devices {
		l := listed{Info: d.Info()}
		if err := d.Access(); err != nil {
			l.Problem = err.Error()
		}
		known = append(known, l)
	}
	return known
}

// listRGB returns the devices behind OpenRGB for the overview.
func (a *App) listRGB(ctx context.Context, st *state.State, native []device.Device) ([]listed, error) {
	if !a.usesOpenRGB() {
		return nil, nil
	}
	if st.Asleep() {
		// Don't disturb the server that is in use.
		known, _ := a.rememberedRGB(nil)
		return known, nil
	}
	s, err := a.connectRGB(ctx, native, nil, func([]listed) bool { return false })
	if err != nil {
		return nil, err
	}
	if s.conn == nil {
		known, _ := a.rememberedRGB(device.SkipDetectors(native))
		return known, nil
	}
	defer s.close()
	return s.list(), nil
}

// wantsAny reports whether any of the devices should go dark.
func (a *App) wantsAny(known []listed) bool {
	return slices.ContainsFunc(known, func(l listed) bool {
		return l.Problem == "" && a.Config.For(l.Info.ID) != config.Leave
	})
}

type rememberedDevices struct {
	Key     string   `json:"key"`
	Devices []listed `json:"devices"`
}

func (a *App) rememberRGB(skip []string, known []listed) {
	data, err := json.Marshal(rememberedDevices{hardwareKey(skip), known})
	if err == nil {
		os.WriteFile(a.Store.Path(rgbCache), data, 0o600)
	}
}

// rememberedRGB returns the devices found last time, and whether that is still
// current.
func (a *App) rememberedRGB(skip []string) ([]listed, bool) {
	var r rememberedDevices
	data, err := os.ReadFile(a.Store.Path(rgbCache))
	if err != nil || json.Unmarshal(data, &r) != nil {
		return nil, false
	}
	return r.Devices, r.Key == hardwareKey(skip)
}

// hardwareKey changes whenever OpenRGB might find something else than before.
func hardwareKey(skip []string) string {
	h := sha256.New()
	fmt.Fprintln(h, state.BootID(), skip)
	links, _ := filepath.Glob("/sys/bus/usb/devices/*")
	for _, link := range links {
		vendor, _ := os.ReadFile(link + "/idVendor")
		product, _ := os.ReadFile(link + "/idProduct")
		number, _ := os.ReadFile(link + "/devnum") // changes when plugged in again
		fmt.Fprintf(h, "%s %s %s %s\n", link, vendor, product, number)
	}
	program, _ := exec.LookPath("openrgb")
	for _, path := range []string{program, filepath.Join(openrgb.ConfigDir(), "OpenRGB.json")} {
		if info, err := os.Stat(path); err == nil {
			fmt.Fprintln(h, path, info.Size(), info.ModTime().Format(time.RFC3339Nano))
		}
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}
