package agent

import (
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// The administrator's own clicks move the banner aside; a click by the person at the PC ends the session.
func TestBannerKnowsWhoClicks(t *testing.T) {
	ended := make(chan struct{})
	go runBanner("Helm test banner", func() { close(ended) })
	class, _ := syscall.UTF16PtrFromString("HelmBanner")
	getRect := user32.NewProc("GetWindowRect")
	place := func() (hwnd uintptr, r winRect) {
		hwnd, _, _ = procFindWindow.Call(uintptr(unsafe.Pointer(class)), 0)
		getRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		return
	}
	var hwnd uintptr
	var r winRect
	for end := time.Now().Add(10 * time.Second); hwnd == 0 && time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		hwnd, r = place()
	}
	if hwnd == 0 {
		t.Skip("no desktop to show a window on")
	}
	click := func(extra uintptr) {
		_, r = place()
		sw, _, _ := procGetSystemMetrics.Call(0)
		sh, _, _ := procGetSystemMetrics.Call(1)
		x, y := int32(int(r.L+r.R)/2*65535/int(sw)), int32(int(r.T+r.B)/2*65535/int(sh))
		for _, f := range []uint32{0x8001, 0x2, 0x4} { // move there, press, release
			in := mouseInputRec{Mi: mouseInput{Dx: x, Dy: y, Flags: f, Extra: extra}}
			if f != 0x8001 {
				in.Mi.Dx, in.Mi.Dy = 0, 0
			}
			if n, _, err := procSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in)); n != 1 {
				t.Skipf("this machine takes no input: %v", err)
			}
			time.Sleep(50 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond)
	}
	was := r
	click(ownInput)
	select {
	case <-ended:
		t.Fatal("the administrator's own click ended the session")
	default:
	}
	if _, now := place(); now.L == was.L {
		t.Fatalf("the banner did not step aside: %+v", now)
	}
	click(0)
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("a click at the PC did not end the session")
	}
}
