//go:build !windows

package agent

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeApp(t *testing.T, app, version string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(app, "Contents"), 0o755); err != nil {
		t.Fatal(err)
	}
	p := "<plist><dict>\n<key>CFBundleIdentifier</key><string>com.helm.menu</string>\n<key>CFBundleShortVersionString</key><string>" + version + "</string><key>LSUIElement</key><true/>\n</dict></plist>"
	if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte(p), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testSwap(t *testing.T, works func(version string) bool) (appSwap, string) {
	t.Helper()
	app := filepath.Join(t.TempDir(), "Helm Menu.app")
	writeApp(t, app, "1.0.0")
	writeApp(t, app+".new", "2.0.0")
	n := 0
	s := appSwap{app: app, check: func(string) error { return nil }, restart: func() error { n++; return nil },
		steady: 30 * time.Millisecond, limit: 300 * time.Millisecond}
	s.pids = func() string {
		if works(appVersion(app)) {
			return "7"
		}
		n++ // a program that launchd starts again and again
		return string(rune('a' + n%20))
	}
	return s, app
}

func only(t *testing.T, app string) {
	t.Helper()
	if l, _ := filepath.Glob(app + ".*"); len(l) != 0 {
		t.Errorf("left behind: %v", l)
	}
}

func TestMacAppIsReplaced(t *testing.T) {
	s, app := testSwap(t, func(string) bool { return true })
	if err := s.install(app + ".new"); err != nil {
		t.Fatal(err)
	}
	if !s.repair() {
		t.Error("the new app must count as on trial")
	}
	if err := s.prove(t.Context()); err != nil {
		t.Fatal(err)
	}
	if v := appVersion(app); v != "2.0.0" || s.repair() {
		t.Errorf("version %s", v)
	}
	only(t, app)
}

func TestMacAppThatKeepsStoppingIsTakenBack(t *testing.T) {
	s, app := testSwap(t, func(v string) bool { return v == "1.0.0" })
	if err := s.install(app + ".new"); err != nil {
		t.Fatal(err)
	}
	if err := s.prove(t.Context()); err == nil {
		t.Fatal("no error")
	}
	if v := appVersion(app); v != "1.0.0" {
		t.Errorf("version %s", v)
	}
	only(t, app)
}

func TestMacAppThatFailsTheCheckIsNotInstalled(t *testing.T) {
	s, app := testSwap(t, func(string) bool { return true })
	s.check = func(string) error { return errors.New("bad") }
	if s.install(app+".new") == nil || appVersion(app) != "1.0.0" {
		t.Error("installed")
	}
}

func TestMacAppSurvivesAPowerCutDuringTheSwap(t *testing.T) {
	s, app := testSwap(t, func(string) bool { return true })
	if err := os.Rename(app, s.prev()); err != nil {
		t.Fatal(err)
	}
	if s.repair() || appVersion(app) != "1.0.0" {
		t.Errorf("version %q", appVersion(app))
	}
}

func TestMacAppThatFailedIsNotTriedAtOnceAgain(t *testing.T) {
	a, _ := guardAgent(t, "2.0.0")
	if !a.readAppMark().mayInstallApp("2.0.0") {
		t.Error("nothing failed yet")
	}
	a.noteAppFailure(errors.New("x"))
	m := a.readAppMark()
	if m.mayInstallApp("2.0.0") || !m.mayInstallApp("2.0.1") {
		t.Errorf("%+v", m)
	}
	if m.At = m.At.Add(-retryUndone); !m.mayInstallApp("2.0.0") {
		t.Error("a day later it is tried again")
	}
	if m.Failed = maxUndone; m.mayInstallApp("2.0.0") {
		t.Error("but not for ever")
	}
}
