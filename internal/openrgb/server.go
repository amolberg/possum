package openrgb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	program     = "openrgb"
	defaultPort = 6742
)

// networkDetectors look for room lights. possum leaves those alone, and
// searching for them can take a minute.
var networkDetectors = map[string]string{ // detector: its section in the config
	"DMX": "DMXDevices", "E1.31": "E131Devices", "ElgatoKeyLight": "ElgatoKeyLightDevices",
	"Govee": "GoveeDevices", "KasaSmart": "KasaSmartDevices", "LIFX": "LIFXDevices",
	"Nanoleaf": "NanoleafDevices", "Philips Hue": "PhilipsHueDevices",
	"Philips Wiz": "PhilipsWizDevices", "Yeelight": "YeelightDevices",
}

// Process is an OpenRGB server that possum started. It is kept in the saved
// state, as the server has to outlive the possum process: some devices return
// to their own effects as soon as nobody talks to them any more.
type Process struct {
	PID  int `json:"pid"`
	Port int `json:"port"`

	cmd *exec.Cmd // if started by this very process
}

// Installed reports whether OpenRGB is available.
func Installed() bool {
	_, err := exec.LookPath(program)
	return err == nil
}

// ConfigDir is where OpenRGB keeps the user's settings and profiles.
func ConfigDir() string {
	dir, _ := os.UserConfigDir()
	return filepath.Join(dir, "OpenRGB")
}

// Profiles lists the profiles the user saved in OpenRGB.
func Profiles() []string {
	names := []string{}
	files, _ := filepath.Glob(filepath.Join(ConfigDir(), "profiles", "*.json"))
	for _, file := range files {
		names = append(names, strings.TrimSuffix(filepath.Base(file), ".json"))
	}
	return names
}

// ConnectRunning connects to the server the user is running, if any. That one
// is preferred, as it knows what the devices currently show.
func ConnectRunning(ctx context.Context) (*Conn, error) {
	port := defaultPort
	if cfg, err := userConfig(); err == nil {
		var server struct {
			Port int `json:"default_port"`
		}
		if json.Unmarshal(cfg["Server"], &server) == nil && server.Port > 0 {
			port = server.Port
		}
	}
	return dial(ctx, port)
}

// Reconnect connects to a server that possum started earlier.
func Reconnect(ctx context.Context, server *Process) (*Conn, error) {
	c, err := dial(ctx, server.Port)
	if err != nil {
		return nil, err
	}
	c.server = server
	return c, nil
}

// Start runs a private server with its settings in dir and waits until it has
// found all devices. It doesn't use the detectors in skip.
func Start(ctx context.Context, dir string, skip []string) (*Conn, error) {
	if err := prepareConfig(dir, skip); err != nil {
		return nil, err
	}
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(program, "--config", dir, "--noautoconnect", "--server",
		"--server-host", "127.0.0.1", "--server-port", fmt.Sprint(port))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	server := &Process{PID: cmd.Process.Pid, Port: port, cmd: cmd}
	for range 100 {
		var c *Conn
		if c, err = dial(ctx, port); err == nil {
			c.server = server
			if _, err = c.receive(pktDetectionDone, detectionTimeout); err != nil {
				c.Close()
				err = fmt.Errorf("OpenRGB did not finish looking for devices: %w", err)
				break
			}
			return c, nil
		}
		if ctx.Err() != nil || !errors.Is(err, syscall.ECONNREFUSED) {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	server.Stop()
	return nil, err
}

// Server returns the server that possum started for this connection, or nil if
// it is the user's own.
func (c *Conn) Server() *Process { return c.server }

// Close ends the connection. The server keeps running.
func (c *Conn) Close() {
	close(c.done)
	c.conn.Close()
}

// Stop ends the server.
func (p *Process) Stop() {
	// The PID may belong to another program by now.
	cmdline, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", p.PID))
	if args := strings.Split(string(cmdline), "\x00"); !slices.Contains(args, fmt.Sprint(p.Port)) ||
		filepath.Base(args[0]) != program {
		return
	}
	syscall.Kill(p.PID, syscall.SIGTERM)
	if p.cmd == nil {
		return
	}
	force := time.AfterFunc(3*time.Second, func() { p.cmd.Process.Kill() })
	p.cmd.Wait()
	force.Stop()
}

// prepareConfig creates the settings for a private server from the user's own,
// which stay untouched.
func prepareConfig(dir string, skip []string) error {
	cfg, err := userConfig()
	if err != nil {
		return err
	}
	data, err := privateConfig(cfg, skip)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	profiles := filepath.Join(ConfigDir(), "profiles")
	if _, err := os.Stat(profiles); err == nil {
		if err := os.Symlink(profiles, filepath.Join(dir, "profiles")); err != nil {
			return err
		}
	}
	return os.WriteFile(filepath.Join(dir, "OpenRGB.json"), data, 0o600)
}

func userConfig() (map[string]json.RawMessage, error) {
	path := filepath.Join(ConfigDir(), "OpenRGB.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, err
	}
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return cfg, nil
}

func privateConfig(user map[string]json.RawMessage, skip []string) ([]byte, error) {
	cfg := map[string]any{}
	for section, value := range user {
		cfg[section] = value
	}
	detection := map[string]any{}
	json.Unmarshal(user["Detectors"], &detection)
	detectors, ok := detection["detectors"].(map[string]any)
	if !ok {
		detectors = map[string]any{}
	}
	for detector, section := range networkDetectors {
		detectors[detector] = false
		delete(cfg, section)
	}
	for _, detector := range skip {
		detectors[detector] = false
	}
	detection["detectors"] = detectors
	detection["initial_detection_delay_ms"] = 0
	cfg["Detectors"] = detection

	// LED strips are entered by hand. On an I2C bus, a wrong entry would make
	// OpenRGB write to some other chip, so only accept serial ones.
	var strips struct {
		Devices []map[string]any `json:"devices"`
	}
	if json.Unmarshal(user["LEDStripDevices"], &strips) == nil && strips.Devices != nil {
		strips.Devices = slices.DeleteFunc(strips.Devices, func(strip map[string]any) bool {
			protocol, _ := strip["protocol"].(string)
			return strings.Contains(protocol, "i2c")
		})
		cfg["LEDStripDevices"] = strips
	}
	return json.Marshal(cfg)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}
