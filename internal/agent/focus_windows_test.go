package agent

import (
	"context"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func init() {
	if len(os.Args) == 3 && os.Args[1] == "front" { // started by TestFocusReal in the signed-in session
		os.Exit(bringToFront(os.Args[2]))
	}
}

// bringToFront activates the window with this title and returns 0 when Windows confirms it.
func bringToFront(title string) int {
	runtime.LockOSThread()
	name, _ := syscall.UTF16PtrFromString(title)
	for i := 0; i < 40; i++ {
		time.Sleep(250 * time.Millisecond)
		w, _, _ := procFindWindow.Call(0, uintptr(unsafe.Pointer(name)))
		if w == 0 {
			continue
		}
		sendKey(0x38, 0x8) // a key press gives this program the right to choose the active window
		sendKey(0x38, 0x8|0x2)
		pSetForegroundWnd.Call(w)
		time.Sleep(250 * time.Millisecond)
		if fg, _, _ := procForegroundWindow.Call(); fg == w {
			return 0
		}
	}
	return 9
}

// On a real PC, as SYSTEM: the whole way through the helper in the signed-in session, with programs after each other and
// then the lock screen.
func TestFocusReal(t *testing.T) {
	if os.Getenv("HELM_REAL_FOCUS") == "" {
		t.Skip("set HELM_REAL_FOCUS=1 on a PC with somebody signed in")
	}
	var w focusWatch
	first, err := w.get(context.Background())
	t.Logf("before: %+v %v", first, err)
	if err != nil {
		t.Fatal(err)
	}
	sid, _ := consoleSessionID()
	exe, _ := os.Executable()
	expect := func(what string, want Focus) {
		t.Helper()
		var f Focus
		var err error
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end) && f != want; time.Sleep(300 * time.Millisecond) {
			f, err = w.get(context.Background())
		}
		t.Logf("%s: %+v %v", what, f, err)
		if f != want {
			t.Errorf("%s: Helm says %+v, want %+v", what, f, want)
		}
	}
	for _, p := range []struct{ exe, name string }{{"charmap.exe", "Character Map"}, {"regedit.exe", "Registry Editor"}, {"charmap.exe", "Character Map"}} {
		h, err := launchInSession(sid, p.exe, `winsta0\default`)
		if err != nil {
			t.Fatal(err)
		}
		// Windows does not let a program that was started from the background take the focus, so it is given to it as a click would
		front, err := launchInSession(sid, `"`+exe+`" front "`+p.name+`"`, `winsta0\default`)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = syscall.WaitForSingleObject(front, 15000)
		var code uint32
		_ = syscall.GetExitCodeProcess(front, &code)
		_ = syscall.CloseHandle(front)
		if code != 0 {
			t.Fatalf("%s could not be brought to the front (%d)", p.name, code)
		}
		expect(p.exe, Focus{App: p.name})
		_ = syscall.TerminateProcess(h, 0)
		_ = syscall.CloseHandle(h)
	}
	if _, err := launchInSession(sid, `rundll32.exe user32.dll,LockWorkStation`, `winsta0\default`); err != nil {
		t.Fatal(err)
	}
	expect("locked", Focus{Secure: true})
}
