// Package device contains the drivers for everything that emits light.
//
// To support new hardware, implement Device and add its finder to finders.
package device

import (
	"context"
	"encoding/json"

	"github.com/amolberg/possum/internal/hardware"
)

// Info describes a device to the user.
type Info struct {
	ID    string        // stable across reboots; used in the config and state file
	Kind  hardware.Kind // what sort of hardware it is
	Name  string        // brand and model
	Light string        // which light goes dark, e.g. "key lighting"
	Path  string        // sysfs directory of the USB or PCI device, if known
	Node  string        // device node in /dev that the driver uses, if any
	Note  string        // something the user should know, if anything
	// MayStayDark is set if it is unknown what the device showed before, so
	// that waking up can't bring it back.
	MayStayDark bool
	// OpenRGB lists the OpenRGB detectors that would find this device too. They
	// are turned off so that only one program talks to it.
	OpenRGB []string
}

// Device is a piece of hardware possum can make dark and bring back.
type Device interface {
	Info() Info
	// Access reports why the device cannot be controlled, or nil if it can.
	Access() error
	// Snapshot captures whatever Restore needs. It must not change anything:
	// it is written to disk before Dark is called, so that a crash can never
	// lose the user's settings.
	Snapshot(ctx context.Context) (json.RawMessage, error)
	// Dark turns every light off.
	Dark(ctx context.Context) error
	// Restore undoes Dark.
	Restore(ctx context.Context, snapshot json.RawMessage) error
}

// Decorative is implemented by lighting that has no function besides looking
// nice (motherboard, graphics card). The user decides in the config whether it
// is ever on, so it has no snapshot to restore.
type Decorative interface {
	Device
	// SetLighting switches the lighting. With persist set, the device also
	// stores the choice in its own memory, so it survives a power cycle.
	SetLighting(ctx context.Context, on, persist bool) error
}

var finders = []func() []Device{
	findAura,
	findMSIGPU,
	findDygma,
	findStreamDeck,
	findArctis,
}

// Find returns all supported devices that are connected.
func Find() []Device {
	var devices []Device
	for _, find := range finders {
		devices = append(devices, find()...)
	}
	return devices
}
