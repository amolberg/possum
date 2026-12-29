package device

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/amolberg/possum/internal/hardware"
	"github.com/amolberg/possum/internal/openrgb"
)

// FindOpenRGB returns the devices that OpenRGB can control and that possum has
// no driver of its own for.
func FindOpenRGB(conn *openrgb.Conn, native []Device) ([]Device, error) {
	controllers, err := conn.Controllers()
	if err != nil {
		return nil, err
	}
	// Sorted, so that devices with the same name keep their IDs.
	slices.SortStableFunc(controllers, func(a, b openrgb.Controller) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Location, b.Location))
	})
	taken := map[string]bool{"lock": true, "monitors": true, "openrgb": true, "openrgb-profile": true}
	for _, d := range native {
		taken[d.Info().ID] = true
	}
	var devices []Device
	for _, c := range controllers {
		if !c.Local() || slices.ContainsFunc(native, func(d Device) bool { return atNode(c.Location, d.Info().Node) }) {
			continue
		}
		base := slug(c.Name)
		id := base
		for n := 2; taken[id]; n++ {
			id = fmt.Sprintf("%s-%d", base, n)
		}
		taken[id] = true
		devices = append(devices, &rgbDevice{conn, c, id})
	}
	return devices, nil
}

// SkipDetectors lists the OpenRGB detectors for devices with a driver of their
// own.
func SkipDetectors(native []Device) []string {
	var names []string
	for _, d := range native {
		names = append(names, d.Info().OpenRGB...)
	}
	return names
}

// rgbDevice is a device controlled through OpenRGB.
type rgbDevice struct {
	conn       *openrgb.Conn
	controller openrgb.Controller
	id         string
}

var rgbKinds = map[openrgb.DeviceType]hardware.Kind{
	openrgb.Motherboard: hardware.Motherboard, openrgb.GPU: hardware.GraphicsCard,
	openrgb.DRAM: hardware.Memory, openrgb.Cooler: hardware.Cooling,
	openrgb.LEDStrip: hardware.LEDStrip, openrgb.Case: hardware.LEDStrip, openrgb.Light: hardware.LEDStrip,
	openrgb.Keyboard: hardware.Keyboard, openrgb.Keypad: hardware.Keyboard, openrgb.Laptop: hardware.Keyboard,
	openrgb.Mouse: hardware.Mouse, openrgb.MouseMat: hardware.Mouse,
	openrgb.Headset: hardware.Audio, openrgb.HeadsetStand: hardware.Audio,
	openrgb.Speaker: hardware.Audio, openrgb.Microphone: hardware.Audio,
}

func (d *rgbDevice) Info() Info {
	kind, ok := rgbKinds[d.controller.Type]
	if !ok {
		kind = hardware.Other
	}
	info := Info{ID: d.id, Kind: kind, Name: d.controller.Name, Light: "lighting", Path: d.sysfs()}
	if look, ok := d.controller.Current(); !ok || look.IsDark() {
		// It may be glowing all the same: OpenRGB can't ask most devices.
		info.MayStayDark = true
	}
	if d.conn.Server() == nil && len(d.controller.Unsized()) > 0 {
		info.Note = "set the size of its zones in OpenRGB, or LEDs attached to it stay on"
	}
	return info
}

func (d *rgbDevice) Access() error {
	if _, ok := d.controller.Dark(); !ok {
		return errors.New("OpenRGB can't turn off its lighting")
	}
	return nil
}

func (d *rgbDevice) Snapshot(context.Context) (json.RawMessage, error) {
	look, ok := d.controller.Current()
	if !ok {
		return nil, nil
	}
	return json.Marshal(look)
}

func (d *rgbDevice) Dark(context.Context) error {
	if err := d.sizeZones(); err != nil {
		return err
	}
	dark, ok := d.controller.Dark()
	if !ok {
		return errors.New("OpenRGB can't turn off its lighting")
	}
	current, _ := d.controller.Current()
	return d.conn.Show(d.controller.ID, current, dark)
}

func (d *rgbDevice) Restore(_ context.Context, snapshot json.RawMessage) error {
	if len(snapshot) == 0 || string(snapshot) == "null" {
		return nil
	}
	var look openrgb.Look
	if err := json.Unmarshal(snapshot, &look); err != nil {
		return err
	}
	if err := d.sizeZones(); err != nil {
		return err
	}
	return d.conn.Show(d.controller.ID, openrgb.Look{}, look)
}

// sizeZones assumes the maximum number of LEDs where OpenRGB knows none, as it
// would skip those zones otherwise. This is only done on possum's own server,
// never in the user's settings.
func (d *rgbDevice) sizeZones() error {
	unsized := d.controller.Unsized()
	if d.conn.Server() == nil || len(unsized) == 0 {
		return nil
	}
	for _, zone := range unsized {
		if err := d.conn.ResizeZone(d.controller.ID, zone, d.controller.Zones[zone].LEDsMax); err != nil {
			return err
		}
	}
	controller, err := d.conn.Controller(d.controller.ID)
	if err == nil {
		d.controller = controller
	}
	return err
}

// sysfs finds the USB or PCI device behind the location that OpenRGB reports.
func (d *rgbDevice) sysfs() string {
	if d.controller.Type == openrgb.Motherboard {
		return ""
	}
	for _, n := range hidNodes() {
		if atNode(d.controller.Location, n.path) {
			return n.usb
		}
	}
	if bus := regexp.MustCompile(`/dev/(i2c-\d+)`).FindStringSubmatch(d.controller.Location); bus != nil {
		// The bus is a child of the graphics card.
		return filepath.Dir(resolve("/sys/bus/i2c/devices/" + bus[1]))
	}
	return ""
}

// atNode reports whether an OpenRGB location names a device node. It must not
// take /dev/hidraw1 for /dev/hidraw10.
func atNode(location, node string) bool {
	if node == "" {
		return false
	}
	_, rest, ok := strings.Cut(location, node)
	return ok && (rest == "" || rest[0] < '0' || rest[0] > '9')
}

// slug turns a name into an ID: "Corsair K70 RGB (Wired)" -> "corsair-k70-rgb-wired".
func slug(name string) string {
	s := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(name), "-"), "-")
	if s == "" {
		return "device"
	}
	return s
}
