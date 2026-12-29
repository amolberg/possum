package device

import (
	"context"
	"encoding/json"
	"os"

	"github.com/amolberg/possum/internal/hardware"
)

// Arctis blanks the OLED on the base station of SteelSeries Arctis Nova Pro
// headsets. The protocol was documented by github.com/JerwuQu/ggoled.
type Arctis struct{ node hidNode }

const (
	arctisReport   = 0x06
	arctisDraw     = 0x93
	arctisReturnUI = 0x95
)

var arctisProducts = map[uint16]bool{
	0x12CB: true, 0x12CD: true, 0x12E0: true, 0x12E5: true, 0x225D: true,
}

func findArctis() []Device {
	for _, n := range hidNodes() {
		if n.vendor == 0x1038 && arctisProducts[n.product] && n.iface == 4 {
			return []Device{&Arctis{n}}
		}
	}
	return nil
}

func (a *Arctis) Info() Info {
	return Info{
		ID: "arctis", Kind: hardware.Audio, Name: hardware.USBName(a.node.usb), Light: "base station screen",
		Path: a.node.usb, Node: a.node.path,
	}
}

func (a *Arctis) Access() error { return a.node.access() }

func (a *Arctis) Snapshot(context.Context) (json.RawMessage, error) { return nil, nil }

// Dark draws a black picture; on an OLED that means no light at all.
func (a *Arctis) Dark(context.Context) error {
	return a.node.send(func(f *os.File) error {
		// The 128x64 screen is drawn as two halves of 64x64.
		for _, x := range []byte{0, 64} {
			report := make([]byte, 1024)
			copy(report, []byte{arctisReport, arctisDraw, x, 0, 64, 64})
			if err := sendFeature(f, report); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *Arctis) Restore(context.Context, json.RawMessage) error {
	return a.node.send(func(f *os.File) error {
		report := make([]byte, 64)
		report[0], report[1] = arctisReport, arctisReturnUI
		_, err := f.Write(report)
		return err
	})
}
