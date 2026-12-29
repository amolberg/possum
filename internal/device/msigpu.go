package device

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"github.com/amolberg/possum/internal/hardware"
)

// MSIGPU drives the ITE lighting chip on MSI graphics cards from the RTX 40
// series on. The protocol was documented by the OpenRGB project
// (MSIGPUv2Controller). Unlike OpenRGB's command line, possum can also store
// the setting in the card.
type MSIGPU struct {
	name string
	card string // sysfs directory of the PCI device
	bus  string // /dev/i2c-N
}

const (
	msiAddress = 0x68

	msiRegMode       = 0x22
	msiRegUnknown    = 0x2E // OpenRGB clears this before every mode change
	msiRegBrightness = 0x36
	msiRegSpeed      = 0x38
	msiRegSave       = 0x3F
	msiRegControl    = 0x46

	msiModeOff     = 0x01
	msiModeRainbow = 0x08
	msiModeIdle    = 0x1C
)

// msiCards lists cards by "device:subsystem device". Writing to an unknown I2C
// chip can do harm, so only add cards that are confirmed to work.
var msiCards = map[string]string{
	"0x2c02:0x5315": "MSI GeForce RTX 5080 Gaming Trio OC",
}

func findMSIGPU([]string) []Device {
	cards, _ := filepath.Glob("/sys/bus/pci/devices/*")
	for _, card := range cards {
		if readTrim(card+"/vendor") != "0x10de" || readTrim(card+"/subsystem_vendor") != "0x1462" {
			continue
		}
		name, ok := msiCards[readTrim(card+"/device")+":"+readTrim(card+"/subsystem_device")]
		if !ok {
			continue
		}
		adapters, _ := filepath.Glob(card + "/i2c-*")
		for _, adapter := range adapters {
			// The lighting chip is always on the card's internal bus.
			if strings.HasPrefix(readTrim(adapter+"/name"), "NVIDIA i2c adapter 1 ") {
				return []Device{&MSIGPU{name, resolve(card), "/dev/" + filepath.Base(adapter)}}
			}
		}
	}
	return nil
}

func (g *MSIGPU) Info() Info {
	return Info{
		ID: "msi-gpu", Kind: hardware.GraphicsCard, Name: g.name, Light: "lighting",
		Path: g.card, Node: g.bus, OpenRGB: []string{g.name},
	}
}

func (g *MSIGPU) Access() error { return checkAccess(g.bus) }

func (g *MSIGPU) Snapshot(context.Context) (json.RawMessage, error) { return nil, nil }

func (g *MSIGPU) Dark(ctx context.Context) error { return g.SetLighting(ctx, false, false) }

func (g *MSIGPU) Restore(ctx context.Context, _ json.RawMessage) error {
	return g.SetLighting(ctx, true, false)
}

func (g *MSIGPU) SetLighting(_ context.Context, on, persist bool) error {
	f, err := os.OpenFile(g.bus, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	const i2cSlave = 0x0703
	if err := unix.IoctlSetInt(int(f.Fd()), i2cSlave, msiAddress); err != nil {
		return err
	}
	for _, w := range msiWrites(on, persist) {
		if err := smbusWriteByte(f, w[0], w[1]); err != nil {
			return fmt.Errorf("register 0x%02X: %w", w[0], err)
		}
		time.Sleep(20 * time.Millisecond) // the chip drops faster writes
	}
	return nil
}

// msiWrites returns the {register, value} sequence for the requested state.
func msiWrites(on, persist bool) [][2]byte {
	writes := [][2]byte{{msiRegUnknown, 0}, {msiRegMode, msiModeIdle}}
	if on {
		writes = append([][2]byte{{msiRegControl, 0}}, writes...)
		writes = append(writes, [2]byte{msiRegBrightness, 100}, [2]byte{msiRegSpeed, 1}, [2]byte{msiRegMode, msiModeRainbow})
	} else {
		writes = append(writes, [2]byte{msiRegMode, msiModeOff})
	}
	if persist {
		writes = append(writes, [2]byte{msiRegSave, 0})
	}
	return writes
}

func smbusWriteByte(f *os.File, register, value byte) error {
	const (
		i2cSmbus      = 0x0720
		smbusWrite    = 0
		smbusByteData = 2
	)
	data := [34]byte{value} // union i2c_smbus_data
	args := struct {
		readWrite, command uint8
		size               uint32
		data               *[34]byte
	}{smbusWrite, register, smbusByteData, &data}
	return ioctl(f, i2cSmbus, unsafe.Pointer(&args))
}
