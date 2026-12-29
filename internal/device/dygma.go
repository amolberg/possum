package device

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/amolberg/possum/internal/hardware"
)

// Dygma drives Dygma keyboards over Focus, the text protocol that Bazecor uses
// (github.com/dygmalab/bazecor, FOCUS_API.md). Brightness lives in the
// keyboard's EEPROM, so it stays dark even if it is unplugged meanwhile.
type Dygma struct {
	usb string // sysfs directory of the USB device
	tty string
}

// dygmaBrightness lists every brightness setting. Keyboards without a given
// one (e.g. the wired-only Raise) answer with an empty line and it is skipped.
var dygmaBrightness = []string{
	"led.brightness", "led.brightnessUG",
	"led.brightness.wireless", "led.brightnessUG.wireless",
}

func findDygma() []Device {
	ttys, _ := filepath.Glob("/sys/class/tty/ttyACM*")
	for _, tty := range ttys {
		iface, err := filepath.EvalSymlinks(tty + "/device")
		if err != nil {
			continue
		}
		usb := filepath.Dir(iface)
		vendor, product := readTrim(usb+"/idVendor"), readTrim(usb+"/idProduct")
		if vendor == "35ef" || vendor == "1209" && product == "2201" {
			return []Device{&Dygma{usb, "/dev/" + filepath.Base(tty)}}
		}
	}
	return nil
}

func (d *Dygma) Info() Info {
	return Info{
		ID: "dygma", Kind: hardware.Keyboard, Name: hardware.USBName(d.usb), Light: "key lighting",
		Path: d.usb, Node: d.tty, OpenRGB: []string{"Dygma Raise"},
	}
}

func (d *Dygma) Access() error { return checkAccess(d.tty) }

func (d *Dygma) Snapshot(ctx context.Context) (json.RawMessage, error) {
	levels := map[string]int{}
	err := d.session(func(p *focus) error {
		for _, setting := range dygmaBrightness {
			reply, err := p.command(ctx, setting)
			if err != nil {
				return err
			}
			if level, err := strconv.Atoi(reply); err == nil {
				levels[setting] = level
			}
		}
		if len(levels) == 0 {
			return errors.New("keyboard reported no brightness settings")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return json.Marshal(levels)
}

func (d *Dygma) Dark(ctx context.Context) error {
	levels := map[string]int{}
	for _, setting := range dygmaBrightness {
		levels[setting] = 0
	}
	return d.setLevels(ctx, levels)
}

func (d *Dygma) Restore(ctx context.Context, snapshot json.RawMessage) error {
	var levels map[string]int
	if err := json.Unmarshal(snapshot, &levels); err != nil {
		return err
	}
	return d.setLevels(ctx, levels)
}

func (d *Dygma) setLevels(ctx context.Context, levels map[string]int) error {
	return d.session(func(p *focus) error {
		for setting, level := range levels {
			if _, err := p.command(ctx, fmt.Sprintf("%s %d", setting, level)); err != nil {
				return err
			}
			reply, err := p.command(ctx, setting)
			if err != nil {
				return err
			}
			if got, err := strconv.Atoi(reply); err == nil && got != level {
				return fmt.Errorf("%s is %d after setting it to %d", setting, got, level)
			}
		}
		return nil
	})
}

func (d *Dygma) session(fn func(*focus) error) error {
	f, err := os.OpenFile(d.tty, os.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if errors.Is(err, unix.EBUSY) {
		return fmt.Errorf("%s is in use; close Bazecor and try again", d.tty)
	}
	if err != nil {
		return err
	}
	defer f.Close()
	raw := unix.Termios{
		Cflag:  unix.CS8 | unix.CREAD | unix.CLOCAL | unix.B115200,
		Ispeed: unix.B115200, Ospeed: unix.B115200,
	}
	raw.Cc[unix.VMIN] = 1
	if err := unix.IoctlSetTermios(int(f.Fd()), unix.TCSETS, &raw); err != nil {
		return err
	}
	// Fd() switched the file to blocking mode; undo that so deadlines work.
	if err := unix.SetNonblock(int(f.Fd()), true); err != nil {
		return err
	}
	return fn(&focus{f})
}

// focus is an open connection that speaks the Focus protocol.
type focus struct{ f *os.File }

// command sends one line and returns the reply without its "\r\n.\r\n" end.
func (p *focus) command(ctx context.Context, line string) (string, error) {
	fd := int(p.f.Fd())
	if err := unix.SetNonblock(fd, true); err != nil {
		return "", err
	}
	if _, err := unix.Write(fd, []byte(line+"\n")); err != nil {
		return "", err
	}
	deadline := time.Now().Add(2 * time.Second)
	var reply []byte
	buf := make([]byte, 512)
	for time.Now().Before(deadline) && ctx.Err() == nil {
		fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
		if n, err := unix.Poll(fds, 100); err != nil && err != unix.EINTR {
			return "", err
		} else if n < 1 {
			continue
		}
		n, err := unix.Read(fd, buf)
		if err != nil && err != unix.EAGAIN {
			return "", err
		}
		reply = append(reply, buf[:max(n, 0)]...)
		if text, done := parseFocusReply(reply); done {
			return text, nil
		}
	}
	return "", fmt.Errorf("no answer to %q", line)
}

// parseFocusReply returns the reply text once its terminating "." line is in.
func parseFocusReply(raw []byte) (string, bool) {
	text, done := bytes.CutSuffix(bytes.TrimRight(raw, "\r\n"), []byte("."))
	if !done || len(text) > 0 && text[len(text)-1] != '\n' || !bytes.HasSuffix(raw, []byte("\n")) {
		return "", false
	}
	return strings.TrimSpace(string(text)), true
}
