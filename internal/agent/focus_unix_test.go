//go:build !windows

package agent

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"
)

func TestFocusParseFront(t *testing.T) {
	for in, want := range map[string]Focus{
		"\"LSDisplayName\"=\"Safari\"\n":    {App: "Safari"},
		"\"LSDisplayName\"=\"loginwindow\"": {Secure: true},
		"\"LSDisplayName\"=[ NULL ] ":       {},
		"":                                  {},
	} {
		if got := parseFront(in); got != want {
			t.Errorf("%q: %+v, want %+v", in, got, want)
		}
	}
}

// The helper runs only while somebody asks, and a new question starts it again.
func TestFocusWatch(t *testing.T) {
	var w focusWatch
	ask := func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if f, err := w.get(ctx); err != nil || f.App != "Microsoft Excel" {
			t.Fatalf("%+v %v", f, err)
		}
	}
	ask()
	w.mu.Lock()
	first := w.running
	w.mu.Unlock()
	ask()
	w.mu.Lock()
	if w.running != first || first == nil {
		t.Error("a second question started another helper")
	}
	w.asked = time.Now().Add(-time.Hour)
	w.mu.Unlock()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		w.mu.Lock()
		over := w.running == nil
		w.mu.Unlock()
		if over {
			break
		}
		if time.Now().After(end) {
			t.Fatal("the helper goes on although nobody asks")
		}
	}
	ask()
}

// On a real Mac: open two apps after each other and see whether both are named.
func TestFocusRealMac(t *testing.T) {
	if runtime.GOOS != "darwin" || os.Getenv("HELM_REAL_FOCUS") == "" {
		t.Skip("set HELM_REAL_FOCUS=1 on a Mac")
	}
	for _, app := range []string{"TextEdit", "Calculator", "TextEdit"} {
		if out, err := exec.Command("open", "-a", app).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		var f Focus
		var err error
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && f.App != app; time.Sleep(500 * time.Millisecond) {
			f, err = macFocus(context.Background())
		}
		t.Logf("%s: %+v %v", app, f, err)
		if f.App != app {
			t.Errorf("%s is in front, but Helm says %+v", app, f)
		}
	}
}
