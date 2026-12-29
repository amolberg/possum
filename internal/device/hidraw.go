package device

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/unix"
)

// hidNode is a /dev/hidraw node along with the USB details needed to pick it.
type hidNode struct {
	path  string // in /dev
	usb   string // sysfs directory of the USB device
	id    string // USB ID, "vendor:product"
	iface int
}

func hidNodes() []hidNode {
	entries, _ := filepath.Glob("/sys/class/hidraw/*")
	var nodes []hidNode
	for _, entry := range entries {
		uevent, err := os.ReadFile(filepath.Join(entry, "device/uevent"))
		if err != nil {
			continue
		}
		vendor, product, ok := parseHIDID(string(uevent))
		if !ok {
			continue
		}
		iface, usb := -1, ""
		if hid, err := filepath.EvalSymlinks(filepath.Join(entry, "device")); err == nil {
			usbInterface := filepath.Dir(hid)
			if n, err := strconv.ParseInt(readTrim(usbInterface+"/bInterfaceNumber"), 16, 32); err == nil {
				iface, usb = int(n), filepath.Dir(usbInterface)
			}
		}
		nodes = append(nodes, hidNode{"/dev/" + filepath.Base(entry), usb, fmt.Sprintf("%04x:%04x", vendor, product), iface})
	}
	return nodes
}

// parseHIDID extracts the IDs from a line like HID_ID=0003:00000B05:00001AA6.
func parseHIDID(uevent string) (vendor, product uint16, ok bool) {
	for line := range strings.Lines(uevent) {
		id, found := strings.CutPrefix(strings.TrimSpace(line), "HID_ID=")
		if !found {
			continue
		}
		parts := strings.Split(id, ":")
		if len(parts) != 3 {
			return 0, 0, false
		}
		v, err1 := strconv.ParseUint(parts[1], 16, 32)
		p, err2 := strconv.ParseUint(parts[2], 16, 32)
		return uint16(v), uint16(p), err1 == nil && err2 == nil
	}
	return 0, 0, false
}

func (n hidNode) access() error { return checkAccess(n.path) }

// send opens the node and passes it to fn.
func (n hidNode) send(fn func(f *os.File) error) error {
	f, err := os.OpenFile(n.path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	return fn(f)
}

// sendFeature sends a HID feature report; report[0] is the report ID.
func sendFeature(f *os.File, report []byte) error {
	const hidiocsfeature = 0xC0004806 // _IOC(READ|WRITE, 'H', 0x06, len)
	return ioctl(f, hidiocsfeature|uintptr(len(report))<<16, unsafe.Pointer(&report[0]))
}

func ioctl(f *os.File, request uintptr, arg unsafe.Pointer) error {
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, f.Fd(), request, uintptr(arg)); errno != 0 {
		return fmt.Errorf("%s: %w", f.Name(), errno)
	}
	return nil
}

func checkAccess(path string) error {
	if unix.Access(path, unix.R_OK|unix.W_OK) != nil {
		return fmt.Errorf("no permission for %s (are possum's udev rules installed?)", path)
	}
	return nil
}

func readTrim(path string) string {
	b, _ := os.ReadFile(path)
	return strings.TrimSpace(string(b))
}

// resolve follows symlinks, so that paths to the same device compare equal.
func resolve(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// usbID returns the "vendor:product" ID of the USB device at a sysfs directory.
func usbID(path string) string { return readTrim(path+"/idVendor") + ":" + readTrim(path+"/idProduct") }
