package input

import (
	"testing"
	"time"
)

func TestInsisting(t *testing.T) {
	for name, test := range map[string]struct {
		at   []int // milliseconds
		want bool
	}{
		"nothing":            {nil, false},
		"a bump":             {[]int{5000, 5010, 5020, 5300}, false},
		"two bumps":          {[]int{5000, 5100, 8000, 8100}, false},
		"moving on and on":   {[]int{5000, 5400, 5800, 6200, 6600}, true},
		"tapping a key":      {[]int{5000, 6000, 7000}, true},
		"still letting go":   {[]int{0, 500, 1000, 1500, 1900}, false},
		"too short after it": {[]int{0, 1000, 1900, 2100, 3000}, false},
	} {
		epoch := time.Unix(1000, 0)
		a := activity{ignoreUntil: epoch.Add(2 * time.Second)}
		for _, ms := range test.at {
			a.add(epoch.Add(time.Duration(ms) * time.Millisecond))
		}
		if got := a.insisting(); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}

func TestHasBit(t *testing.T) {
	// A mouse: only bits 0x110 and up, in the fifth 64-bit word.
	const mouse = "1f0000 0 0 0 0"
	if !hasBit(mouse, btnLeft) || hasBit(mouse, keyEnter) || hasBit(mouse, btnTouch) || hasBit("", 0) {
		t.Error("misread capabilities")
	}
}
