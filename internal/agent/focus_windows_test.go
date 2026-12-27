package agent

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"
)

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
		expect(p.exe, Focus{App: p.name})
		_ = syscall.TerminateProcess(h, 0)
		_ = syscall.CloseHandle(h)
	}
	if _, err := launchInSession(sid, `rundll32.exe user32.dll,LockWorkStation`, `winsta0\default`); err != nil {
		t.Fatal(err)
	}
	expect("locked", Focus{Secure: true})
}
