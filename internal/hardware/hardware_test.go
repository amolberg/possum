package hardware

import "testing"

func TestJoinName(t *testing.T) {
	for _, test := range []struct{ brand, model, want string }{
		{"ASUSTeK COMPUTER INC.", "ROG STRIX X870E-E", "ASUS ROG STRIX X870E-E"},
		{"AVerMedia Technologies, Inc.", "Live Gamer MINI", "AVerMedia Live Gamer MINI"},
		{"SteelSeries ApS", "SteelSeries QCK Prism Cloth", "SteelSeries QCK Prism Cloth"},
		{"Logitech", "Logitech G502", "Logitech G502"},
		{"Generic", "USB Audio", "USB Audio"},
		{"", "C922 Pro Stream Webcam", "C922 Pro Stream Webcam"},
		{"Elgato", "Stream Deck MK.2", "Elgato Stream Deck MK.2"},
	} {
		if got := joinName(test.brand, test.model); got != test.want {
			t.Errorf("%q, %q: got %q", test.brand, test.model, got)
		}
	}
}

func TestClassifyUSB(t *testing.T) {
	keyboard, mouse, plain := usbInterface{"03", "01"}, usbInterface{"03", "02"}, usbInterface{"03", "00"}
	audio, video := usbInterface{"01", "00"}, usbInterface{"0e", "00"}
	for name, test := range map[string]struct {
		interfaces []usbInterface
		builtIn    bool
		want       Kind
	}{
		"mouse with macro keys":  {[]usbInterface{mouse, keyboard, plain}, false, Mouse},
		"keyboard with a mouse":  {[]usbInterface{keyboard, mouse}, false, Keyboard},
		"laptop keyboard":        {[]usbInterface{keyboard}, true, Keyboard},
		"headset":                {[]usbInterface{audio, plain}, false, Audio},
		"webcam with microphone": {[]usbInterface{video, audio}, false, Camera},
		"fan controller":         {[]usbInterface{plain}, false, Other},
		"onboard sound":          {[]usbInterface{audio, plain}, true, ""},
		"USB stick":              {[]usbInterface{{"08", "50"}}, false, ""},
		"hub":                    {[]usbInterface{{"09", "00"}}, false, ""},
	} {
		if got, ok := classifyUSB(test.interfaces, test.builtIn); got != test.want || ok != (test.want != "") {
			t.Errorf("%s: got %q, %v", name, got, ok)
		}
	}
}

func TestMovesPointer(t *testing.T) {
	// A mouse, a keyboard with a volume wheel, and a keyboard.
	if !movesPointer("1943") || movesPointer("1040") || movesPointer("0") || movesPointer("") {
		t.Error("misread relative axes")
	}
}
