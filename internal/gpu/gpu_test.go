package gpu

import "testing"

func TestThrottle(t *testing.T) {
	cases := []struct {
		bits    uint64
		want    string
		limited bool
	}{
		{0, "none", false},
		{0x1, "idle", false},
		{0x4, "power cap", true},
		{0x44, "thermal", true}, // thermal outranks power cap
		{0x8, "hw slowdown", true},
	}
	for _, c := range cases {
		if got, limited := throttle(c.bits); got != c.want || limited != c.limited {
			t.Errorf("throttle(%#x) = %q,%v", c.bits, got, limited)
		}
	}
}
