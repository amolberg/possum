package main

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"unicode/utf8"

	"golang.org/x/sys/unix"

	"github.com/amolberg/possum/internal/app"
	"github.com/amolberg/possum/internal/config"
	"github.com/amolberg/possum/internal/openrgb"
)

const (
	bold   = "1"
	red    = "31"
	green  = "32"
	yellow = "33"
	gray   = "90"
)

// looks gives each status its symbol and color. The symbols differ too, so
// that nothing depends on color alone.
var looks = map[app.Status]struct{ symbol, color string }{
	app.Ready:       {"●", green},
	app.Left:        {"○", yellow},
	app.Blocked:     {"✗", red},
	app.Unsupported: {"–", gray},
}

func wantColor(f *os.File) bool {
	_, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS)
	return err == nil && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
}

func printDevices(w io.Writer, o app.Overview, color bool) {
	paint := func(style, text string) string {
		if !color {
			return text
		}
		return "\x1b[" + style + "m" + text + "\x1b[0m"
	}
	kindWidth, nameWidth, idWidth := 0, 0, 0
	for _, item := range o.Hardware {
		kindWidth = max(kindWidth, utf8.RuneCountInString(string(item.Kind)))
		nameWidth = max(nameWidth, utf8.RuneCountInString(item.Name))
		idWidth = max(idWidth, utf8.RuneCountInString(item.ID))
	}
	for _, item := range o.Hardware {
		look := looks[item.Status]
		// Padded before coloring, as the color codes would count as width.
		fmt.Fprintf(w, "%s %s  %s  %s  %s\n",
			paint(look.color, look.symbol),
			paint(gray, fmt.Sprintf("%-*s", kindWidth, item.Kind)),
			fmt.Sprintf("%-*s", nameWidth, item.Name),
			paint(bold, fmt.Sprintf("%-*s", idWidth, item.ID)),
			paint(look.color, item.Detail))
	}
	fmt.Fprintf(w, "\n%s goes dark   %s left on by you   %s stays on, see reason   %s not supported\n\n",
		paint(green, "●"), paint(yellow, "○"), paint(red, "✗"), paint(gray, "–"))
	if o.OpenRGB.Error != "" {
		fmt.Fprintln(w, paint(red, o.OpenRGB.Error))
	}
	for _, limitation := range o.Limitations {
		fmt.Fprintln(w, paint(gray, limitation))
	}
	fmt.Fprintf(w, "Change what happens with %s, for example: possum set %s leave\n",
		paint(bold, "possum set"), exampleID(o.Hardware))
}

func exampleID(items []app.Item) string {
	for _, item := range slices.Backward(items) {
		if item.ID != "" {
			return item.ID
		}
	}
	return "DP-1"
}

func printSettings(w io.Writer, possum *app.App) {
	word := func(value bool, yes, no string) string {
		if value {
			return yes
		}
		return no
	}
	cfg := possum.Config
	fmt.Fprintf(w, "%-15s  %-5s  %s\n", "lock", word(cfg.Lock, "on", "off"),
		"on: lock the session, typing the password wakes the PC   off: only \"possum wake\" does")
	fmt.Fprintf(w, "%-15s  %-5s  %s\n", "monitors", word(cfg.Monitors, "dark", "leave"), "dark: turn monitors off   leave: keep all of them on")
	if openrgb.Installed() {
		fmt.Fprintf(w, "%-15s  %-5s  %s\n", "openrgb", word(cfg.OpenRGB, "on", "off"), "on: also turn off devices that only OpenRGB can control")
		profile := cfg.OpenRGBProfile
		if profile == "" {
			profile = "none"
		}
		fmt.Fprintf(w, "%-15s  %-5s  %s\n", "openrgb-profile", profile, "the OpenRGB profile to load when waking up")
	}
	for _, id := range slices.Sorted(maps.Keys(cfg.Devices)) {
		if choice := cfg.Devices[id]; choice != config.Dark {
			fmt.Fprintf(w, "%-15s  %-5s\n", id, choice)
		}
	}
	fmt.Fprintln(w, "\nEverything else goes dark. \"possum devices\" lists the names you can set.")
}
