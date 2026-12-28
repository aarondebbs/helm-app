package agent

import (
	"strings"
	"testing"
)

func TestFocusOneLine(t *testing.T) {
	for in, want := range map[string]string{"x\ny": "x y", "a\x00b\u202Ec\t d ": "abc d", "Ġgantija": "Ġgantija"} {
		if got := oneLine(in, 80); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if n := len([]rune(oneLine(strings.Repeat("é", 500), 80))); n != 80 {
		t.Errorf("a long name keeps %d characters", n)
	}
}
