// Package openrgb talks to OpenRGB (https://openrgb.org) over its SDK
// protocol, which gives possum access to the hundreds of devices it supports.
package openrgb

import (
	"encoding/binary"
	"errors"
	"slices"
	"strings"
)

// protocolVersion is the only version possum speaks. It came with OpenRGB 1.0
// and is the first one that confirms commands and says when detection is done.
// Newer servers fall back to it.
const protocolVersion = 6

// Packet IDs.
const (
	pktControllerCount = 0
	pktControllerData  = 1
	pktAck             = 10
	pktProtocolVersion = 40
	pktClientName      = 50
	pktClientFlags     = 52
	pktDetectionDone   = 103
	pktSaveProfile     = 151
	pktLoadProfile     = 152
	pktResizeZone      = 1000
	pktUpdateLEDs      = 1050
	pktUpdateMode      = 1101
	pktUpdateZoneMode  = 1103
)

// Mode flags and color modes.
const (
	flagBrightness    = 1 << 4
	flagPerLEDColor   = 1 << 5
	flagModeColors    = 1 << 6
	colorsPerLED      = 1
	colorsForMode     = 2
	flagRemote        = 1 << 1 // controller flags
	flagVirtual       = 1 << 2
	flagZoneResizable = 1<<0 | 1<<1 // zone flags
)

// DeviceType is what kind of device a controller is.
type DeviceType int32

const (
	Motherboard DeviceType = iota
	DRAM
	GPU
	Cooler
	LEDStrip
	Keyboard
	Mouse
	MouseMat
	Headset
	HeadsetStand
	Gamepad
	Light
	Speaker
	Virtual
	Storage
	Case
	Microphone
	Accessory
	Keypad
	Laptop
	MonitorType
)

// Mode is an effect with its parameters.
type Mode struct {
	Name          string   `json:"name"`
	Flags         uint32   `json:"flags"`
	SpeedMin      uint32   `json:"speed_min"`
	SpeedMax      uint32   `json:"speed_max"`
	BrightnessMin uint32   `json:"brightness_min"`
	BrightnessMax uint32   `json:"brightness_max"`
	ColorsMin     uint32   `json:"colors_min"`
	ColorsMax     uint32   `json:"colors_max"`
	Speed         uint32   `json:"speed"`
	Brightness    uint32   `json:"brightness"`
	Direction     uint32   `json:"direction"`
	ColorMode     uint32   `json:"color_mode"`
	Colors        []uint32 `json:"colors"`
}

// numbers lists the numeric fields in the order of the protocol.
func (m *Mode) numbers() []*uint32 {
	return []*uint32{
		&m.Flags, &m.SpeedMin, &m.SpeedMax, &m.BrightnessMin, &m.BrightnessMax, &m.ColorsMin,
		&m.ColorsMax, &m.Speed, &m.Brightness, &m.Direction, &m.ColorMode,
	}
}

// Zone is a part of a device, such as a header for LED strips.
type Zone struct {
	Name                   string
	LEDsMin, LEDsMax, LEDs uint32
	Flags                  uint32
	ActiveMode             int32 // -1 if the zone follows the device
	Modes                  []Mode
}

// Controller is a device as OpenRGB describes it.
type Controller struct {
	ID         uint32
	Type       DeviceType
	Name       string
	Vendor     string
	Serial     string
	Location   string
	ActiveMode int32
	Modes      []Mode
	Zones      []Zone
	Colors     []uint32
	Flags      uint32
}

var errMalformed = errors.New("OpenRGB sent data that possum does not understand")

// reader decodes a packet. Once the data runs out, everything reads as zero
// and failed is set.
type reader struct {
	data   []byte
	failed bool
}

func (r *reader) bytes(n int) []byte {
	if n > len(r.data) {
		r.failed, r.data = true, nil
		return make([]byte, min(n, 8))
	}
	b := r.data[:n]
	r.data = r.data[n:]
	return b
}

func (r *reader) u16() int    { return int(binary.LittleEndian.Uint16(r.bytes(2))) }
func (r *reader) u32() uint32 { return binary.LittleEndian.Uint32(r.bytes(4)) }
func (r *reader) str() string { return strings.TrimRight(string(r.bytes(r.u16())), "\x00") }

// list reads a 16-bit count and calls item that many times.
func (r *reader) list(item func()) {
	for n := r.u16(); n > 0 && !r.failed; n-- {
		item()
	}
}

func (r *reader) colors() []uint32 {
	colors := []uint32{}
	r.list(func() { colors = append(colors, r.u32()) })
	return colors
}

func (r *reader) mode() Mode {
	m := Mode{Name: r.str()}
	for _, field := range m.numbers() {
		*field = r.u32()
	}
	m.Colors = r.colors()
	return m
}

func (r *reader) zone() Zone {
	z := Zone{Name: r.str()}
	r.u32() // type
	z.LEDsMin, z.LEDsMax, z.LEDs = r.u32(), r.u32(), r.u32()
	r.bytes(r.u16()) // matrix map
	r.list(func() {  // segments
		r.str()
		r.bytes(12) // type, start, LED count
		r.bytes(r.u16())
		r.u32() // flags
	})
	z.Flags = r.u32()
	z.ActiveMode = int32(r.u32())
	r.list(func() { z.Modes = append(z.Modes, r.mode()) })
	r.str() // display name
	return z
}

// parseController reads the reply to pktControllerData.
func parseController(id uint32, data []byte) (Controller, error) {
	r := &reader{data: data}
	r.u32() // size
	c := Controller{ID: id, Type: DeviceType(r.u32()), Name: r.str(), Vendor: r.str()}
	r.str() // description
	r.str() // version
	c.Serial, c.Location = r.str(), r.str()
	modes := r.u16()
	c.ActiveMode = int32(r.u32())
	for ; modes > 0 && !r.failed; modes-- {
		c.Modes = append(c.Modes, r.mode())
	}
	r.list(func() { c.Zones = append(c.Zones, r.zone()) })
	r.list(func() { r.str() }) // LEDs
	c.Colors = r.colors()
	r.list(func() { r.str() }) // LED display names
	c.Flags = r.u32()
	if name := r.str(); name != "" { // given by the user
		c.Name = name
	}
	if r.failed || c.ActiveMode >= int32(len(c.Modes)) {
		return c, errMalformed
	}
	return c, nil
}

func appendU32(b []byte, values ...uint32) []byte {
	for _, v := range values {
		b = binary.LittleEndian.AppendUint32(b, v)
	}
	return b
}

func appendString(b []byte, s string) []byte {
	b = binary.LittleEndian.AppendUint16(b, uint16(len(s)+1))
	return append(append(b, s...), 0)
}

func appendColors(b []byte, colors []uint32) []byte {
	return appendU32(binary.LittleEndian.AppendUint16(b, uint16(len(colors))), colors...)
}

func appendMode(b []byte, m Mode) []byte {
	b = appendString(b, m.Name)
	for _, field := range m.numbers() {
		b = appendU32(b, *field)
	}
	return appendColors(b, m.Colors)
}

// sized puts the total size in front, as most packets require.
func sized(b []byte) []byte {
	return append(appendU32(nil, uint32(len(b)+4)), b...)
}

// Local reports whether the device is a real one in this PC, as opposed to
// room lights on the network, which possum leaves alone.
func (c Controller) Local() bool {
	return c.Flags&(flagRemote|flagVirtual) == 0 && !strings.HasPrefix(c.Location, "IP:")
}

// Unsized returns the zones that OpenRGB doesn't send anything to, because
// nobody told it how many LEDs are attached.
func (c Controller) Unsized() []int {
	var zones []int
	for i, z := range c.Zones {
		if z.LEDs == 0 && z.LEDsMax > 0 {
			zones = append(zones, i)
		}
	}
	return zones
}

// Look is what a device shows: an effect and, if that is what the effect
// uses, the color of every LED.
type Look struct {
	Index  int32    `json:"index"`
	Mode   Mode     `json:"mode"`
	Colors []uint32 `json:"colors,omitempty"`
	// Zones holds the effects of zones that don't follow the device.
	Zones map[int]Look `json:"zones,omitempty"`
}

// Current returns what the device shows according to OpenRGB. Most devices
// can't be asked, so OpenRGB only knows if it set the effect itself.
func (c Controller) Current() (Look, bool) {
	if c.ActiveMode < 0 {
		return Look{}, false
	}
	look := Look{Index: c.ActiveMode, Mode: c.Modes[c.ActiveMode], Zones: map[int]Look{}}
	if look.Mode.ColorMode == colorsPerLED {
		look.Colors = c.Colors
	}
	for i, z := range c.Zones {
		if z.ActiveMode >= 0 && int(z.ActiveMode) < len(z.Modes) {
			look.Zones[i] = Look{Index: z.ActiveMode, Mode: z.Modes[z.ActiveMode]}
		}
	}
	return look, true
}

// IsDark reports whether no LED is lit.
func (l Look) IsDark() bool {
	if len(l.Zones) > 0 {
		return false
	}
	black := func(colors []uint32) bool {
		return !slices.ContainsFunc(colors, func(color uint32) bool { return color != 0 })
	}
	return strings.EqualFold(l.Mode.Name, "off") ||
		l.Mode.ColorMode == colorsPerLED && black(l.Colors) ||
		l.Mode.ColorMode == colorsForMode && black(l.Mode.Colors)
}

// Dark returns the best way to turn all LEDs of the device off, or false if
// there is none.
func (c Controller) Dark() (Look, bool) {
	// find returns the first mode with the flag, trying the plain ones first:
	// others may animate or react to key presses.
	find := func(flag uint32) (int32, bool) {
		for _, name := range []string{"direct", "custom", "static", ""} {
			for i, m := range c.Modes {
				if m.Flags&flag != 0 && (name == "" || strings.EqualFold(m.Name, name)) {
					return int32(i), true
				}
			}
		}
		return 0, false
	}
	for i, m := range c.Modes {
		if strings.EqualFold(m.Name, "off") {
			return Look{Index: int32(i), Mode: m}, true
		}
	}
	if i, ok := find(flagPerLEDColor); ok {
		look := Look{Index: i, Mode: c.Modes[i], Colors: make([]uint32, len(c.Colors))}
		look.Mode.ColorMode = colorsPerLED
		return look, true
	}
	if i, ok := find(flagModeColors); ok {
		look := Look{Index: i, Mode: c.Modes[i]}
		look.Mode.ColorMode = colorsForMode
		look.Mode.Colors = make([]uint32, max(len(look.Mode.Colors), int(look.Mode.ColorsMin), 1))
		return look, true
	}
	if i, ok := find(flagBrightness); ok && c.Modes[i].BrightnessMin == 0 {
		look := Look{Index: i, Mode: c.Modes[i]}
		look.Mode.Brightness = 0
		return look, true
	}
	return Look{}, false
}
