// Package hardware finds out which devices the PC has, whether or not possum
// can control them.
package hardware

import (
	"bufio"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Kind is a category of hardware.
type Kind string

// The kinds, in the order in which they are shown.
const (
	Motherboard  Kind = "Motherboard"
	GraphicsCard Kind = "Graphics card"
	Keyboard     Kind = "Keyboard"
	Mouse        Kind = "Mouse"
	Audio        Kind = "Audio"
	Camera       Kind = "Camera"
	Memory       Kind = "Memory"
	Cooling      Kind = "Cooling"
	LEDStrip     Kind = "LED strip"
	Other        Kind = "Other"
	Monitor      Kind = "Monitor"
)

// Kinds lists all kinds in display order.
var Kinds = []Kind{
	Motherboard, GraphicsCard, Memory, Cooling, LEDStrip, Keyboard, Mouse, Audio, Camera, Other, Monitor,
}

// Device is one piece of hardware.
type Device struct {
	Kind Kind
	Name string
	Path string // sysfs directory of the USB or PCI device, if it is one
	ID   string // e.g. "usb 046d:c547", or "pci 10de:2c02 1462:5315" with the subsystem
}

// Find lists everything except monitors that may have a light on it.
func Find() []Device {
	devices := []Device{{Kind: Motherboard, Name: BoardName()}}
	devices = append(devices, graphicsCards()...)
	devices = append(devices, usbDevices()...)
	return append(devices, bluetoothDevices()...)
}

// BoardName returns the brand and model of the motherboard.
func BoardName() string {
	return joinName(read("/sys/class/dmi/id/board_vendor"), read("/sys/class/dmi/id/board_name"))
}

// USBName returns the brand and model of the USB device at a sysfs directory.
func USBName(path string) string {
	name := joinName(read(path+"/manufacturer"), read(path+"/product"))
	if name == "" {
		return "USB device " + read(path+"/idVendor") + ":" + read(path+"/idProduct")
	}
	return name
}

// joinName puts the brand before the model, without repeating it or its legal
// form: "ASUSTeK COMPUTER INC." and "ROG STRIX" become "ASUS ROG STRIX".
func joinName(brand, model string) string {
	brand, _, _ = strings.Cut(brand, ",")
	words := strings.Fields(brand)
	for len(words) > 1 && slices.Contains([]string{
		"inc", "inc.", "ltd", "ltd.", "co", "co.", "corp", "corp.", "corporation", "gmbh", "aps", "ag", "ab", "llc", "limited",
		"computer", "technologies", "technology", "international", "systems", "electronics",
	}, strings.ToLower(words[len(words)-1])) {
		words = words[:len(words)-1]
	}
	brand = strings.Join(words, " ")
	if strings.EqualFold(brand, "ASUSTeK") {
		brand = "ASUS"
	}
	if brand == "Generic" || strings.HasPrefix(strings.ToLower(model), strings.ToLower(brand)) {
		return model
	}
	return strings.TrimSpace(brand + " " + model)
}

func graphicsCards() []Device {
	var devices []Device
	paths, _ := filepath.Glob("/sys/bus/pci/devices/*")
	for _, link := range paths {
		path, err := filepath.EvalSymlinks(link)
		if err != nil || !strings.HasPrefix(read(path+"/class"), "0x03") {
			continue
		}
		vendor := read(path + "/vendor")
		if vendor == "0x10de" {
			name := pciName(vendor, read(path+"/device"))
			info, _ := os.ReadFile("/proc/driver/nvidia/gpus/" + filepath.Base(path) + "/information")
			for line := range strings.Lines(string(info)) {
				if model, ok := strings.CutPrefix(line, "Model:"); ok {
					name = strings.TrimSpace(model)
				}
			}
			devices = append(devices, Device{GraphicsCard, name, path, pciID(path)})
		} else if fans, _ := filepath.Glob(path + "/hwmon/*/fan1_input"); len(fans) > 0 {
			// Without a fan it is part of the processor and has no lights.
			devices = append(devices, Device{GraphicsCard, pciName(vendor, read(path+"/device")), path, pciID(path)})
		}
	}
	return devices
}

func pciID(path string) string {
	id := func(name string) string { return strings.TrimPrefix(read(path+"/"+name), "0x") }
	return "pci " + id("vendor") + ":" + id("device") + " " + id("subsystem_vendor") + ":" + id("subsystem_device")
}

// pciName looks up a device in the PCI ID database.
func pciName(vendor, device string) string {
	fallback := "PCI device " + strings.TrimPrefix(vendor, "0x") + ":" + strings.TrimPrefix(device, "0x")
	f, err := os.Open("/usr/share/hwdata/pci.ids")
	if err != nil {
		return fallback
	}
	defer f.Close()
	inVendor := false
	for lines := bufio.NewScanner(f); lines.Scan(); {
		line := lines.Text()
		if strings.HasPrefix(line, "#") || line == "" {
			continue
		}
		if line[0] != '\t' {
			inVendor = strings.HasPrefix(line, strings.TrimPrefix(vendor, "0x")+"  ")
		} else if name, ok := strings.CutPrefix(line, "\t"+strings.TrimPrefix(device, "0x")+"  "); ok && inVendor {
			return name
		}
	}
	return fallback
}

func usbDevices() []Device {
	var devices []Device
	links, _ := filepath.Glob("/sys/bus/usb/devices/*")
	for _, link := range links {
		path, err := filepath.EvalSymlinks(link)
		if err != nil || read(path+"/idVendor") == "" {
			continue
		}
		var interfaces []usbInterface
		dirs, _ := filepath.Glob(path + "/*:*")
		slices.Sort(dirs)
		for _, dir := range dirs {
			interfaces = append(interfaces, usbInterface{read(dir + "/bInterfaceClass"), read(dir + "/bInterfaceProtocol")})
		}
		kind, ok := classifyUSB(interfaces, read(path+"/removable") == "fixed")
		if !ok {
			continue
		}
		// A wireless receiver stands for the devices connected to it.
		behind, _ := filepath.Glob(path + "/*:*/*:*:*.*/*:*:*.*/input/input*")
		if found := inputDevices(behind, path, "usb"); len(found) > 0 {
			devices = append(devices, found...)
			continue
		}
		devices = append(devices, Device{kind, USBName(path), path, "usb " + read(path+"/idVendor") + ":" + read(path+"/idProduct")})
	}
	return devices
}

func bluetoothDevices() []Device {
	inputs, _ := filepath.Glob("/sys/class/input/input*")
	inputs = slices.DeleteFunc(inputs, func(input string) bool {
		// Headphones show up as an input for their buttons, named "(AVRCP)".
		return read(input+"/id/bustype") != "0005" || strings.Contains(read(input+"/name"), "AVRCP")
	})
	return inputDevices(inputs, "", "bluetooth")
}

// inputDevices turns input nodes into devices, one per name.
func inputDevices(inputs []string, path, bus string) []Device {
	var devices []Device
	for _, input := range inputs {
		name := read(input + "/name")
		kind := Keyboard
		if movesPointer(read(input + "/capabilities/rel")) {
			kind = Mouse
		}
		for _, suffix := range []string{" Keyboard", " Mouse", " Consumer Control", " System Control"} {
			name = strings.TrimSuffix(name, suffix)
		}
		if !slices.ContainsFunc(devices, func(d Device) bool { return d.Name == name }) {
			devices = append(devices, Device{kind, name, path, bus + " " + read(input+"/id/vendor") + ":" + read(input+"/id/product")})
		}
	}
	return devices
}

// movesPointer reads the relative axes of an input device, a hexadecimal bit
// mask whose lowest two bits are X and Y.
func movesPointer(rel string) bool {
	bits, err := strconv.ParseUint(rel, 16, 64)
	return err == nil && bits&3 == 3
}

type usbInterface struct{ class, protocol string }

// classifyUSB tells what a USB device is from its interfaces. It returns false
// for devices that aren't of interest, such as hubs and storage. builtIn means
// that the device is a fixed part of the PC.
func classifyUSB(interfaces []usbInterface, builtIn bool) (Kind, bool) {
	has := func(class string) bool {
		return slices.ContainsFunc(interfaces, func(i usbInterface) bool { return i.class == class })
	}
	hid := has("03")
	if hid && !has("01") && !has("0e") {
		// Keyboards often contain a mouse and the other way round. The first
		// one listed is what the device mainly is.
		for _, i := range interfaces {
			if i.class == "03" && i.protocol == "01" {
				return Keyboard, true
			}
			if i.class == "03" && i.protocol == "02" {
				return Mouse, true
			}
		}
	}
	switch {
	case builtIn:
		return "", false
	case has("0e"):
		return Camera, true
	case has("01"):
		return Audio, true
	case hid:
		return Other, true
	}
	return "", false
}

func read(path string) string {
	data, _ := os.ReadFile(path)
	return strings.TrimSpace(string(data))
}
