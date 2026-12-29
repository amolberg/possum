package device

import (
	"context"
	"encoding/json"
	"os"

	"github.com/amolberg/possum/internal/hardware"
)

// Aura drives the ASUS Aura USB controller found on ASUS motherboards.
//
// The protocol was documented by the OpenRGB project (AsusAuraUSBController).
// possum talks to the chip directly because OpenRGB skips headers that have no
// LED count configured, which makes "openrgb --mode off" a silent no-op on
// boards whose lighting hangs entirely off addressable channels.
type Aura struct{ node hidNode }

const (
	auraReport    = 0xEC
	auraEffect    = 0x35
	auraCommit    = 0x3F
	auraReportLen = 65

	auraModeOff     = 0x00
	auraModeRainbow = 0x05

	// Upper bound of effect channels on any known board: one for the onboard
	// LEDs plus up to four headers. Boards ignore channels they don't have.
	auraChannels = 5
)

var auraProducts = map[uint16]bool{
	0x18F3: true, 0x1939: true, 0x19AF: true, 0x1AA6: true, 0x1BED: true,
}

func findAura() []Device {
	for _, n := range hidNodes() {
		if n.vendor == 0x0B05 && auraProducts[n.product] {
			return []Device{&Aura{n}}
		}
	}
	return nil
}

func (a *Aura) Info() Info {
	return Info{
		ID: "aura", Kind: hardware.Motherboard, Name: hardware.BoardName(), Light: "lighting",
		Path: a.node.usb, Node: a.node.path, OpenRGB: []string{"ASUS Aura Motherboard"},
	}
}

func (a *Aura) Access() error { return a.node.access() }

func (a *Aura) Snapshot(context.Context) (json.RawMessage, error) { return nil, nil }

func (a *Aura) Dark(ctx context.Context) error { return a.SetLighting(ctx, false, false) }

func (a *Aura) Restore(ctx context.Context, _ json.RawMessage) error {
	return a.SetLighting(ctx, true, false)
}

func (a *Aura) SetLighting(_ context.Context, on, persist bool) error {
	return a.node.send(func(f *os.File) error {
		for _, report := range auraReports(on, persist) {
			if _, err := f.Write(report); err != nil {
				return err
			}
		}
		return nil
	})
}

func auraReports(on, persist bool) [][]byte {
	mode := byte(auraModeOff)
	if on {
		mode = auraModeRainbow
	}
	report := func(data ...byte) []byte {
		r := make([]byte, auraReportLen)
		r[0] = auraReport
		copy(r[1:], data)
		return r
	}
	var reports [][]byte
	for channel := range byte(auraChannels) {
		reports = append(reports, report(auraEffect, channel, 0, 0, mode))
		if persist {
			// The same for the effect shown while the PC is shut down.
			reports = append(reports, report(auraEffect, channel, 0, 1, mode))
		}
	}
	if persist {
		reports = append(reports, report(auraCommit, 0x55))
	}
	return reports
}
