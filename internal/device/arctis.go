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

func findArctis(usb []string) []Device {
	for _, n := range hidNodes() {
		if matchesUSB(usb, n.id) && n.iface == 4 {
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

// Snapshot is empty: the station draws its own screen again when told to.
func (a *Arctis) Snapshot(context.Context) (json.RawMessage, error) { return nil, nil }

// Dark draws a black picture; on an OLED that means no light at all.
func (a *Arctis) Dark(context.Context) error {
	return a.node.send(func(f *os.File) error {
		for _, report := range arctisBlack() {
			if err := sendFeature(f, report); err != nil {
				return err
			}
		}
		return nil
	})
}

// arctisBlack returns the reports that draw a black picture.
func arctisBlack() [][]byte {
	var reports [][]byte
	// The 128x64 screen is drawn as two halves of 64x64.
	for _, x := range []byte{0, 64} {
		report := make([]byte, 1024)
		copy(report, []byte{arctisReport, arctisDraw, x, 0, 64, 64})
		reports = append(reports, report)
	}
	return reports
}

func (a *Arctis) Restore(context.Context, json.RawMessage) error {
	return a.node.send(func(f *os.File) error {
		report := make([]byte, 64)
		report[0], report[1] = arctisReport, arctisReturnUI
		_, err := f.Write(report)
		return err
	})
}
