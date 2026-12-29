package device

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/amolberg/possum/internal/hardware"
)

// StreamDeck turns off the backlight of an Elgato Stream Deck.
//
// StreamController keeps the device to itself, so while it runs possum asks it
// to show an empty page with zero brightness. Otherwise possum sends the
// brightness command to the device.
type StreamDeck struct{ usb string } // sysfs path of the USB device

const (
	scName = "com.core447.StreamController"
	scPath = dbus.ObjectPath("/com/core447/StreamController")

	// deckPage is a temporary page; the screensaver is disabled on it because
	// it would light the deck up again.
	deckPage     = "possum"
	deckPageJSON = `{"settings":{"brightness":{"overwrite":true,"value":0},"screensaver":{"overwrite":true,"enable":false}},"keys":{}}`

	deckDefaultBrightness = 75
)

// deckProducts are the models that share the MK.2 brightness command.
var deckProducts = map[string]bool{
	"006c": true, "006d": true, "0080": true, "0084": true, "008f": true, "009a": true,
}

type deckSnapshot struct {
	// Pages maps the D-Bus path of each deck to the page it was showing.
	Pages map[dbus.ObjectPath]string `json:"pages,omitempty"`
}

func findStreamDeck() []Device {
	usbs, _ := filepath.Glob("/sys/bus/usb/devices/*")
	for _, usb := range usbs {
		if readTrim(usb+"/idVendor") == "0fd9" && deckProducts[readTrim(usb+"/idProduct")] {
			return []Device{&StreamDeck{resolve(usb)}}
		}
	}
	return nil
}

func (s *StreamDeck) Info() Info {
	return Info{
		ID: "streamdeck", Kind: hardware.Other, Name: hardware.USBName(s.usb), Light: "backlight",
		Path: s.usb, Node: s.hidraw(), OpenRGB: []string{"Elgato Stream Deck MK.2"},
	}
}

func (s *StreamDeck) Access() error {
	if s.hidraw() != "" {
		return checkAccess(s.hidraw())
	}
	if _, err := s.decks(context.Background()); err != nil {
		return errors.New("in use by a program other than StreamController")
	}
	return nil
}

// hidraw returns the device node, or "" while another program has claimed the
// deck through libusb.
func (s *StreamDeck) hidraw() string {
	nodes, _ := filepath.Glob(s.usb + "/*/*/hidraw/hidraw*")
	if len(nodes) == 0 {
		return ""
	}
	return "/dev/" + filepath.Base(nodes[0])
}

func (s *StreamDeck) Snapshot(ctx context.Context) (json.RawMessage, error) {
	snapshot := deckSnapshot{}
	if s.hidraw() == "" {
		decks, err := s.decks(ctx)
		if err != nil {
			return nil, err
		}
		snapshot.Pages = map[dbus.ObjectPath]string{}
		bus, err := dbus.SessionBus()
		if err != nil {
			return nil, err
		}
		for _, deck := range decks {
			page, err := bus.Object(scName, deck).GetProperty(scName + ".Controller.ActivePageName")
			if err != nil {
				return nil, err
			}
			// Empty until the first page change after StreamController started.
			name, _ := page.Value().(string)
			if name == deckPage {
				name = ""
			}
			snapshot.Pages[deck] = name
		}
	}
	return json.Marshal(snapshot)
}

func (s *StreamDeck) Dark(ctx context.Context) error {
	if node := s.hidraw(); node != "" {
		return setDeckBrightness(node, 0)
	}
	decks, err := s.decks(ctx)
	if err != nil {
		return err
	}
	bus, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	app := bus.Object(scName, scPath)
	err = app.CallWithContext(ctx, scName+".AddPage", 0, deckPage, deckPageJSON).Err
	if err != nil && !isDBusError(err, scName+".Error.PageExists") {
		return err
	}
	for _, deck := range decks {
		if err := setDeckPage(ctx, bus, deck, deckPage); err != nil {
			return err
		}
	}
	return nil
}

func (s *StreamDeck) Restore(ctx context.Context, raw json.RawMessage) error {
	var snapshot deckSnapshot
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		return err
	}
	if len(snapshot.Pages) > 0 {
		s.awaitController(ctx)
	}
	if node := s.hidraw(); node != "" {
		return setDeckBrightness(node, deckDefaultBrightness)
	}
	bus, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	for deck, page := range snapshot.Pages {
		if page != "" {
			if err := setDeckPage(ctx, bus, deck, page); err != nil {
				return err
			}
		}
	}
	// Decks still showing the page fall back to their default page.
	return bus.Object(scName, scPath).CallWithContext(ctx, scName+".RemovePage", 0, deckPage).Err
}

// awaitController gives StreamController time to start. After a reboot, possum
// may be there first, but the temporary page still has to be removed.
func (s *StreamDeck) awaitController(ctx context.Context) {
	for range 20 {
		if _, err := s.decks(ctx); err == nil {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

// decks lists the D-Bus paths of the decks StreamController manages.
func (s *StreamDeck) decks(ctx context.Context) ([]dbus.ObjectPath, error) {
	bus, err := dbus.SessionBus()
	if err != nil {
		return nil, err
	}
	const parent = scPath + "/controllers"
	var xml string
	// NoAutoStart: asking must not launch StreamController.
	err = bus.Object(scName, parent).CallWithContext(ctx, "org.freedesktop.DBus.Introspectable.Introspect", dbus.FlagNoAutoStart).Store(&xml)
	if err != nil {
		return nil, err
	}
	var decks []dbus.ObjectPath
	for _, child := range introspectChildren(xml) {
		decks = append(decks, parent+"/"+dbus.ObjectPath(child))
	}
	if len(decks) == 0 {
		return nil, errors.New("StreamController is not managing any deck")
	}
	return decks, nil
}

func setDeckPage(ctx context.Context, bus *dbus.Conn, deck dbus.ObjectPath, page string) error {
	return bus.Object(scName, deck).CallWithContext(ctx, scName+".Controller.SetActivePage", 0, page).Err
}

func setDeckBrightness(node string, percent byte) error {
	f, err := os.OpenFile(node, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	report := make([]byte, 32)
	copy(report, []byte{0x03, 0x08, percent})
	return sendFeature(f, report)
}

func isDBusError(err error, name string) bool {
	var dbusErr dbus.Error
	return errors.As(err, &dbusErr) && dbusErr.Name == name
}
