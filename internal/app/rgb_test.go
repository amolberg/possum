package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/amolberg/possum/internal/config"
	"github.com/amolberg/possum/internal/device"
	"github.com/amolberg/possum/internal/openrgb"
)

func TestMain(m *testing.M) {
	// Sleep starts its own program as the watcher, which is this test here.
	if len(os.Args) > 1 && os.Args[1] == WatchCommand {
		time.Sleep(20 * time.Second)
		return
	}
	os.Exit(m.Run())
}

const orange = 0x000080FF

// newRGBTest sets up OpenRGB with pretend devices only, and possum so that it
// leaves the hardware of this PC alone.
func newRGBTest(t *testing.T) *App {
	t.Helper()
	if os.Getenv("POSSUM_TEST_OPENRGB") == "" {
		t.Skip("run \"make test-openrgb\" to test with a real OpenRGB server")
	}
	isolate(t)
	writeOpenRGBConfig(t, 1) // nothing listens on port 1
	possum := newTestApp(t)
	possum.Config = config.Config{OpenRGB: true, Devices: map[string]config.Choice{}}
	for _, d := range device.Find() {
		possum.Config.Devices[d.Info().ID] = config.Leave
	}
	return possum
}

func writeOpenRGBConfig(t *testing.T, port int) {
	t.Helper()
	var names []string
	data, err := os.ReadFile("../openrgb/testdata/detectors.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &names); err != nil {
		t.Fatal(err)
	}
	detectors := map[string]bool{}
	for _, name := range names {
		detectors[name] = false
	}
	data, _ = json.Marshal(map[string]any{
		"Detectors":    map[string]any{"detectors": detectors},
		"DebugDevices": map[string]any{"devices": []any{map[string]string{"type": "keyboard"}, map[string]string{"type": "argb"}}},
		"Server":       map[string]int{"default_port": port},
	})
	os.MkdirAll(filepath.Join(openrgb.ConfigDir(), "profiles"), 0o700)
	if err := os.WriteFile(filepath.Join(openrgb.ConfigDir(), "OpenRGB.json"), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// looks returns what each device shows according to the server.
func looks(t *testing.T, conn *openrgb.Conn) map[string]openrgb.Look {
	t.Helper()
	controllers, err := conn.Controllers()
	if err != nil {
		t.Fatal(err)
	}
	shown := map[string]openrgb.Look{}
	for _, c := range controllers {
		shown[c.Name], _ = c.Current()
	}
	return shown
}

func TestSleepAndWakeWithUsersServer(t *testing.T) {
	possum := newRGBTest(t)
	user, err := openrgb.Start(t.Context(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Server().Stop()
	defer user.Close()
	writeOpenRGBConfig(t, user.Server().Port)

	controllers, err := user.Controllers()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range controllers {
		look, _ := c.Current()
		look.Colors = slices.Repeat([]uint32{orange}, len(look.Colors))
		if err := user.Show(c.ID, openrgb.Look{}, look); err != nil {
			t.Fatal(err)
		}
	}
	possum.Config.Devices["debug-argb-controller"] = config.Leave

	if warnings, err := possum.Sleep(t.Context(), 0); err != nil || len(warnings) > 0 {
		t.Fatal(warnings, err)
	}
	if look := looks(t, user)["Debug Keyboard"]; !look.IsDark() {
		t.Error("keyboard is still lit")
	}
	if err := possum.Wake(t.Context()); err != nil {
		t.Fatal(err)
	}
	if look := looks(t, user)["Debug Keyboard"]; len(look.Colors) == 0 || look.Colors[0] != orange {
		t.Error("keyboard did not get its color back")
	}
	if st, _ := possum.Store.Load(); st != nil {
		t.Errorf("state is left over: %+v", st)
	}
}

func TestSleepAndWakeWithOwnServer(t *testing.T) {
	possum := newRGBTest(t)
	if warnings, err := possum.Sleep(t.Context(), 0); err != nil || len(warnings) > 0 {
		t.Fatal(warnings, err)
	}
	st, err := possum.Store.Load()
	if err != nil || st == nil || st.OpenRGB == nil {
		t.Fatalf("server was not kept: %+v, %v", st, err)
	}
	running := func() bool {
		cmdline, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", st.OpenRGB.PID))
		return strings.Contains(string(cmdline), "openrgb")
	}
	if !running() {
		t.Error("server ended while devices still need it")
	}
	if len(st.Devices) != 2 {
		t.Errorf("devices: %v", st.Devices)
	}
	if err := possum.Wake(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 50 { // it takes a moment to shut down
		if !running() {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if running() {
		t.Error("server is left running")
	}
}

func TestTry(t *testing.T) {
	possum := newRGBTest(t)
	messages := 0
	if err := possum.Try(t.Context(), "debug-keyboard", 0, func(string) { messages++ }); err != nil {
		t.Fatal(err)
	}
	if messages != 2 {
		t.Errorf("%d messages", messages)
	}
	if st, _ := possum.Store.Load(); st != nil {
		t.Errorf("state is left over: %+v", st)
	}
	if err := possum.Try(t.Context(), "no-such-device", 0, func(string) {}); err == nil {
		t.Error("accepted an unknown device")
	}
}

func TestOwnServerOnlyRunsWhenNeeded(t *testing.T) {
	possum := newRGBTest(t)
	overview, err := possum.Overview(t.Context())
	if err != nil || overview.OpenRGB.Error != "" {
		t.Fatal(err, overview.OpenRGB.Error)
	}
	ids := []string{}
	for _, item := range overview.Hardware {
		if strings.HasPrefix(item.ID, "debug-") {
			ids = append(ids, item.ID)
			possum.Config.Devices[item.ID] = config.Leave
		}
	}
	if len(ids) != 2 {
		t.Fatalf("overview lists %v", ids)
	}
	if _, err := possum.Sleep(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	defer possum.Wake(t.Context())
	if st, _ := possum.Store.Load(); st.OpenRGB != nil {
		t.Error("server was started although all devices are left alone")
	}
}

func TestProfileIsLoadedOnWake(t *testing.T) {
	possum := newRGBTest(t)
	user, err := openrgb.Start(t.Context(), t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer user.Server().Stop()
	defer user.Close()
	writeOpenRGBConfig(t, user.Server().Port)
	paint := func(color uint32) {
		controllers, err := user.Controllers()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range controllers {
			look, _ := c.Current()
			look.Colors = slices.Repeat([]uint32{color}, len(look.Colors))
			if err := user.Show(c.ID, openrgb.Look{}, look); err != nil {
				t.Fatal(err)
			}
		}
	}
	paint(orange)
	if err := user.SaveProfile("evening"); err != nil {
		t.Fatal(err)
	}
	if profiles := openrgb.Profiles(); !slices.Equal(profiles, []string{"evening"}) {
		t.Fatalf("profiles: %v", profiles)
	}
	paint(0)
	possum.Config.OpenRGBProfile = "evening"
	if _, err := possum.Sleep(t.Context(), 0); err != nil {
		t.Fatal(err)
	}
	if err := possum.Wake(t.Context()); err != nil {
		t.Fatal(err)
	}
	if look := looks(t, user)["Debug Keyboard"]; len(look.Colors) == 0 || look.Colors[0] != orange {
		t.Error("profile was not applied")
	}
}
