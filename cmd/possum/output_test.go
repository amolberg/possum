package main

import (
	"strings"
	"testing"

	"github.com/amolberg/possum/internal/app"
	"github.com/amolberg/possum/internal/hardware"
)

func TestPrintDevices(t *testing.T) {
	overview := app.Overview{Hardware: []app.Item{
		{ID: "dygma", Kind: hardware.Keyboard, Name: "Dygma", Status: app.Ready, Detail: "goes dark"},
		{Kind: hardware.Mouse, Name: "Long mouse name", Status: app.Unsupported, Detail: "not supported"},
	}}
	var plain, colored strings.Builder
	printDevices(&plain, overview, false)
	printDevices(&colored, overview, true)
	if strings.Contains(plain.String(), "\x1b") {
		t.Error("plain output contains color codes")
	}
	if !strings.Contains(colored.String(), "\x1b[32m●") {
		t.Error("ready device is not green")
	}
	lines := strings.Split(plain.String(), "\n")
	if strings.Index(lines[0], "goes dark") != strings.Index(lines[1], "not supported")+len("●")-len("–") {
		t.Errorf("columns are not aligned:\n%s\n%s", lines[0], lines[1])
	}
}
