//go:build !windows

package agent

import (
	"testing"
	"time"
)

func TestIdleTimeOfAMac(t *testing.T) {
	out := "+-o IOHIDSystem  <class IOHIDSystem, id 0x100000456>\n    {\n      \"HIDIdleTime\" = 312000000000\n      \"HIDPointerAcceleration\" = 45056\n    }\n"
	if d := parseMacIdle(out); d != 312*time.Second {
		t.Errorf("idle %v", d)
	}
	for _, bad := range []string{"", "\"HIDIdleTime\" = \n", "\"HIDIdleTime\" = -4\n"} {
		if d := parseMacIdle(bad); d != 0 {
			t.Errorf("%q counts as idle for %v", bad, d)
		}
	}
}
