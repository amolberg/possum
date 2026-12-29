package device

import (
	"bytes"
	"slices"
	"testing"
)

func TestParseHIDID(t *testing.T) {
	vendor, product, ok := parseHIDID("DRIVER=hid-generic\nHID_ID=0003:00000B05:00001AA6\nHID_NAME=x\n")
	if !ok || vendor != 0x0B05 || product != 0x1AA6 {
		t.Errorf("got %04x:%04x %v", vendor, product, ok)
	}
	if _, _, ok := parseHIDID("DRIVER=hid-generic\n"); ok {
		t.Error("accepted uevent without HID_ID")
	}
}

func TestAuraReports(t *testing.T) {
	temporary := auraReports(false, false)
	if len(temporary) != auraChannels {
		t.Fatalf("got %d reports, want one per channel", len(temporary))
	}
	for channel, r := range temporary {
		if len(r) != auraReportLen || !bytes.HasPrefix(r, []byte{0xEC, 0x35, byte(channel), 0, 0, 0}) {
			t.Errorf("channel %d: % X", channel, r[:6])
		}
	}
	saved := auraReports(false, true)
	if last := saved[len(saved)-1]; !bytes.HasPrefix(last, []byte{0xEC, 0x3F, 0x55}) {
		t.Errorf("does not end in a commit: % X", last[:3])
	}
	if on := auraReports(true, false); on[0][5] != auraModeRainbow {
		t.Errorf("on uses mode %d", on[0][5])
	}
}

func TestArctisBlack(t *testing.T) {
	reports := arctisBlack()
	if len(reports) != 2 {
		t.Fatalf("got %d reports, want one per half of the screen", len(reports))
	}
	for i, r := range reports {
		header := []byte{0x06, 0x93, byte(i * 64), 0, 64, 64}
		if len(r) != 1024 || !bytes.HasPrefix(r, header) {
			t.Errorf("half %d: % X", i, r[:6])
		}
		if bytes.ContainsFunc(r[len(header):], func(b rune) bool { return b != 0 }) {
			t.Errorf("half %d is not black", i)
		}
	}
}

func TestMSIWrites(t *testing.T) {
	off := [][2]byte{{0x2E, 0}, {0x22, 0x1C}, {0x22, 0x01}}
	if got := msiWrites(false, false); !slices.Equal(got, off) {
		t.Errorf("off: got % X", got)
	}
	if got := msiWrites(false, true); !slices.Equal(got, append(off, [2]byte{0x3F, 0})) {
		t.Errorf("off, saved: got % X", got)
	}
	on := msiWrites(true, false)
	if on[len(on)-1] != [2]byte{0x22, 0x08} {
		t.Errorf("on: ends in % X", on[len(on)-1])
	}
}

func TestParseFocusReply(t *testing.T) {
	for _, test := range []struct {
		raw, want string
		done      bool
	}{
		{"255 \r\n.\r\n", "255", true},
		{"\r\n.\r\n", "", true},
		{".\r\n", "", true},
		{"255 \r\n", "", false},
		{"255 \r\n.", "", false},
		{"v1.", "", false},
		{"v1.\r\n", "", false}, // a dot that isn't on its own line
	} {
		got, done := parseFocusReply([]byte(test.raw))
		if got != test.want || done != test.done {
			t.Errorf("%q: got %q, %v", test.raw, got, done)
		}
	}
}

func TestIntrospectChildren(t *testing.T) {
	doc := `<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN" "x">
<node><interface name="a"/><node name="A1"/><node name="B2"/></node>`
	if got := introspectChildren(doc); !slices.Equal(got, []string{"A1", "B2"}) {
		t.Errorf("got %v", got)
	}
}
