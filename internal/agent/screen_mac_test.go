//go:build !windows

package agent

import "testing"

func TestMacFlagsAndKeys(t *testing.T) {
	if f := macFlags(InputMsg{Ctrl: true, Meta: true}, true); f != 0x20000|0x40000|0x100000 {
		t.Fatalf("flags %x", f)
	}
	for _, c := range []string{"KeyA", "Enter", "Escape", "ArrowUp", "Space", "Backspace", "F5"} {
		if _, ok := macKeys[c]; !ok {
			t.Fatalf("no mac key for %s", c)
		}
	}
	if macKeys["KeyA"] != 0 || macKeys["Enter"] != 36 || macKeys["ArrowUp"] != 126 {
		t.Fatal("wrong virtual key codes")
	}
}

func TestScanCodesToMacKeys(t *testing.T) {
	var mt ModTracker
	// Win key down, C down: Command+C on the Mac
	if km, ok := mt.KeyMsg(InputMsg{T: "ks", Scan: 0x5B, Ext: true}); !ok || km.Code != "MetaLeft" || !km.Meta {
		t.Fatalf("meta: %+v %v", km, ok)
	}
	km, ok := mt.KeyMsg(InputMsg{T: "ks", Scan: 0x2E})
	if !ok || km.Code != "KeyC" || !km.Meta || km.T != "kd" {
		t.Fatalf("c: %+v %v", km, ok)
	}
	if _, found := macKeys[km.Code]; !found {
		t.Fatal("no Mac key for KeyC")
	}
	mt.KeyMsg(InputMsg{T: "ks", Scan: 0x5B, Ext: true, Up: true})
	if km, _ := mt.KeyMsg(InputMsg{T: "ks", Scan: 0x2E, Up: true}); km.Meta || km.T != "ku" {
		t.Fatalf("meta stuck: %+v", km)
	}
	if _, ok := mt.KeyMsg(InputMsg{T: "ks", Scan: 0xEE}); ok {
		t.Fatal("an unknown scan code was accepted")
	}
	// every key the Windows helper can press has a name, and back
	for code, k := range jsScan {
		if got, ok := CodeFromScan(int(k.Scan), k.Ext); !ok || got != code {
			t.Fatalf("%s: got %q %v", code, got, ok)
		}
	}
}
