// Package input notices whether someone is using the keyboard or mouse, and can
// hide that from the desktop.
//
// While the desktop has monitors in standby, it lights them up on any input and
// swallows the key that did it. Taking exclusive hold of the input devices
// prevents that. The kernel lets go of them when this process ends, however
// that happens, so nobody can get locked out.
//
// Only the time of input is looked at, never which key it was.
package input

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Codes from linux/input-event-codes.h.
const (
	evKey, evRel, evAbs = 1, 2, 3

	keyEnter = 28
	btnMisc  = 0x100 // the first code that is a button and not a key
	btnLeft  = 0x110
	btnTouch = 0x14a
	keyMax   = 0x2ff
)

// Requests from linux/input.h.
const (
	eviocgrab = 0x40044590
	eviocgkey = 0x80004518 | (keyMax/8+1)<<16
)

// Inputs are the keyboards, mice and touchpads this user may read. Depending on
// the system that can be none; everything then acts as if nobody is there.
type Inputs struct {
	mu      sync.Mutex
	devices map[string]*device
	hold    bool
	use     activity
	lastKey time.Time
}

type device struct {
	file *os.File
	held bool
}

// Open finds the input devices.
func Open() *Inputs {
	in := &Inputs{devices: map[string]*device{}}
	in.Refresh()
	return in
}

// Refresh picks up devices that were plugged in, and those that couldn't be
// held before. It should be called now and then.
func (in *Inputs) Refresh() {
	in.mu.Lock()
	defer in.mu.Unlock()
	nodes, _ := filepath.Glob("/sys/class/input/event*")
	for _, node := range nodes {
		path := "/dev/input/" + filepath.Base(node)
		if in.devices[path] != nil || !isForUsers(node+"/device/capabilities/") {
			continue
		}
		// Non-blocking, so that Close interrupts reading.
		f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NONBLOCK, 0)
		if err != nil {
			continue
		}
		d := &device{file: f}
		in.devices[path] = d
		go in.read(path, d)
	}
	if in.hold {
		in.holdAll()
	}
}

// Hold hides all input from the desktop until Release.
func (in *Inputs) Hold() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.hold = true
	in.holdAll()
}

func (in *Inputs) holdAll() {
	for _, d := range in.devices {
		// The desktop would never learn that a key was let go, and think it is
		// still pressed. So wait for that; Refresh tries again.
		if d.held || d.pressed() {
			continue
		}
		if d.grab(1) == nil {
			d.held = true
			if d.pressed() { // just now, so the desktop may have seen it
				d.grab(0)
				d.held = false
			}
		}
	}
}

// Release gives input back to the desktop as soon as typing pauses. Otherwise
// the last keys used to wake the PC would end up in the password field.
func (in *Inputs) Release(ctx context.Context) {
	const pause, limit = 500 * time.Millisecond, 5 * time.Second
	for start := time.Now(); time.Since(start) < limit; {
		in.mu.Lock()
		wait := pause - time.Since(in.lastKey)
		in.mu.Unlock()
		if wait <= 0 {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	in.hold = false
	for _, d := range in.devices {
		if d.held {
			d.grab(0)
			d.held = false
		}
	}
}

// Ignore forgets about earlier input, and doesn't count any for a while.
func (in *Inputs) Ignore(d time.Duration) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.use = activity{ignoreUntil: time.Now().Add(d)}
}

// Insisting reports whether someone kept on using the PC for a moment, rather
// than bumping into the desk.
func (in *Inputs) Insisting() bool {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.use.insisting()
}

// Last returns when there was input most recently.
func (in *Inputs) Last() time.Time {
	in.mu.Lock()
	defer in.mu.Unlock()
	return in.use.last
}

// Close gives input back at once and stops listening.
func (in *Inputs) Close() {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.hold = false
	for _, d := range in.devices {
		if d.held {
			// Reading may keep the file open a little longer.
			d.grab(0)
		}
		d.file.Close()
	}
}

func (in *Inputs) read(path string, d *device) {
	event := unix.Timeval{}
	header := int(unsafe.Sizeof(event)) // followed by type, code and value
	buf := make([]byte, 64*(header+8))
	for {
		n, err := d.file.Read(buf)
		if err != nil { // unplugged or closed
			in.mu.Lock()
			d.file.Close()
			delete(in.devices, path)
			in.mu.Unlock()
			return
		}
		used, key := false, false
		for b := buf[:n]; len(b) >= header+8; b = b[header+8:] {
			kind := binary.NativeEndian.Uint16(b[header:])
			code := binary.NativeEndian.Uint16(b[header+2:])
			value := int32(binary.NativeEndian.Uint32(b[header+4:]))
			switch kind {
			case evRel, evAbs:
				used = true
			case evKey:
				// 1 is a press. A key that something lies on only repeats.
				if value == 1 {
					used = true
					key = key || code < btnMisc
				}
			}
		}
		if used {
			in.mu.Lock()
			in.use.add(time.Now())
			if key {
				in.lastKey = time.Now()
			}
			in.mu.Unlock()
		}
	}
}

func (d *device) grab(on int) error {
	return d.control(func(fd uintptr) error { return unix.IoctlSetInt(int(fd), eviocgrab, on) })
}

// pressed reports whether any key or button is down.
func (d *device) pressed() bool {
	var keys [keyMax/8 + 1]byte
	err := d.control(func(fd uintptr) error {
		if _, _, errno := unix.Syscall(unix.SYS_IOCTL, fd, eviocgkey, uintptr(unsafe.Pointer(&keys))); errno != 0 {
			return errno
		}
		return nil
	})
	return err == nil && keys != [keyMax/8 + 1]byte{}
}

func (d *device) control(fn func(fd uintptr) error) error {
	conn, err := d.file.SyscallConn()
	if err != nil {
		return err
	}
	var result error
	return errors.Join(conn.Control(func(fd uintptr) { result = fn(fd) }), result)
}

// isForUsers reports whether a device with these capabilities is a keyboard,
// mouse, touchpad or touchscreen, as opposed to e.g. a power button.
func isForUsers(capabilities string) bool {
	keys, _ := os.ReadFile(capabilities + "key")
	bits := string(keys)
	return hasBit(bits, keyEnter) || hasBit(bits, btnLeft) || hasBit(bits, btnTouch)
}

// hasBit reads a bitmap from sysfs: hexadecimal words, the highest one first.
func hasBit(bitmap string, bit int) bool {
	words := strings.Fields(bitmap)
	i := len(words) - 1 - bit/strconv.IntSize
	if i < 0 {
		return false
	}
	word, _ := strconv.ParseUint(words[i], 16, 64)
	return word>>(bit%strconv.IntSize)&1 == 1
}

// activity keeps track of a stretch of continued use.
type activity struct {
	start, last time.Time
	ignoreUntil time.Time
}

func (a *activity) add(now time.Time) {
	if now.Before(a.ignoreUntil) {
		return
	}
	if now.Sub(a.last) > 1500*time.Millisecond {
		a.start = now
	}
	a.last = now
}

func (a *activity) insisting() bool { return a.last.Sub(a.start) >= 1500*time.Millisecond }
