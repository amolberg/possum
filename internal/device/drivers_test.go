package device

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// TestDriversAreComplete catches what is easily forgotten in a new driver.
func TestDriversAreComplete(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := os.ReadFile("../../packaging/udev/60-possum.rules")
	if err != nil {
		t.Fatal(err)
	}
	allowed := allowedUSB(string(rules))
	seen := map[string]bool{}
	for _, driver := range Drivers {
		if !regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`).MatchString(driver.ID) || seen[driver.ID] {
			t.Errorf("%q must be unique, and only contain lowercase letters, digits and dashes", driver.ID)
		}
		seen[driver.ID] = true
		if !strings.Contains(string(readme), "| `"+driver.ID+"` |") {
			t.Errorf("%s is missing in the table of supported hardware in README.md", driver.ID)
		}
		for _, id := range driver.USB {
			if !regexp.MustCompile(`^[0-9a-f]{4}:([0-9a-f]{4}|\*)$`).MatchString(id) {
				t.Errorf("%s: %q is not a USB ID like 046d:c547, in lowercase", driver.ID, id)
			}
			if !matchesUSB(allowed, id) {
				t.Errorf("%s: %s is missing in packaging/udev/60-possum.rules, so it would only work as root", driver.ID, id)
			}
		}
	}
}

// allowedUSB lists the USB IDs that udev rules give the user access to.
func allowedUSB(rules string) []string {
	var ids []string
	for line := range strings.Lines(rules) {
		vendor := regexp.MustCompile(`^[^#]*ATTRS\{idVendor\}=="([0-9a-f]{4})"`).FindStringSubmatch(line)
		if vendor == nil || !strings.Contains(line, `TAG+="uaccess"`) {
			continue
		}
		products := []string{"*"}
		if m := regexp.MustCompile(`ATTRS\{idProduct\}=="([^"]*)"`).FindStringSubmatch(line); m != nil {
			products = strings.Split(m[1], "|")
		}
		for _, product := range products {
			ids = append(ids, vendor[1]+":"+product)
		}
	}
	return ids
}

func TestMatchesUSB(t *testing.T) {
	list := []string{"35ef:*", "1209:2201"}
	for id, want := range map[string]bool{"35ef:0021": true, "1209:2201": true, "1209:2200": false, "046d:c547": false, ":": false} {
		if matchesUSB(list, id) != want {
			t.Errorf("%s: want %v", id, want)
		}
	}
	if got := allowedUSB(`KERNEL=="hidraw*", ATTRS{idVendor}=="0b05", ATTRS{idProduct}=="18f3|1939", TAG+="uaccess"` + "\n# ATTRS{idVendor}==\"1111\", TAG+=\"uaccess\""); !slices.Equal(got, []string{"0b05:18f3", "0b05:1939"}) {
		t.Errorf("got %v", got)
	}
}
