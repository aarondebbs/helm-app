package agent

import (
	"context"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func guardAgent(t *testing.T, version string) (*Agent, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Linux and macOS only")
	}
	dir := t.TempDir()
	a, err := New(Config{Server: "https://x", DataDir: dir, Version: version}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(t.TempDir(), "helm-agent")
	writeScript(t, exe, "1.0.0")
	return a, exe
}

func writeScript(t *testing.T, path, version string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho "+version+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func holds(t *testing.T, path, version string) {
	t.Helper()
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "echo "+version+"\n") {
		t.Errorf("%s holds %q, want version %s", filepath.Base(path), b, version)
	}
}

func TestAgentUpdateThatFailsItsSelfCheckIsRefused(t *testing.T) {
	a, exe := guardAgent(t, "1.0.0")
	next := filepath.Join(t.TempDir(), "new")
	os.WriteFile(next, []byte("\x7fELFnot a program"), 0o755)
	if err := a.installAgent(context.Background(), exe, next, "2.0.0"); err == nil {
		t.Fatal("installed a program that does not start")
	}
	writeScript(t, next, "1.5.0")
	if err := a.installAgent(context.Background(), exe, next, "2.0.0"); err == nil {
		t.Fatal("installed a program that is another version")
	}
	holds(t, exe, "1.0.0")
	if l, _ := filepath.Glob(exe + ".*"); len(l) != 0 || readUpdateMark(a.cfg.DataDir) != nil {
		t.Errorf("left something behind: %v", l)
	}
}

func TestAgentUpdateIsUndoneWhenItKeepsStopping(t *testing.T) {
	a, exe := guardAgent(t, "1.0.0")
	next := filepath.Join(t.TempDir(), "new")
	writeScript(t, next, "2.0.0")
	if err := a.installAgent(context.Background(), exe, next, "2.0.0"); err != nil {
		t.Fatal(err)
	}
	holds(t, exe, "2.0.0")
	holds(t, exe+".prev", "1.0.0")
	for i := 1; i < guardStarts; i++ {
		if GuardUpdate(a.cfg.DataDir, "2.0.0", a.log) {
			t.Fatalf("undone at start %d", i)
		}
	}
	if !GuardUpdate(a.cfg.DataDir, "2.0.0", a.log) {
		t.Fatal("not undone")
	}
	holds(t, exe, "1.0.0")
	// the old version starts normally and does not install the same one again right away, unless asked to
	if GuardUpdate(a.cfg.DataDir, "1.0.0", a.log) {
		t.Fatal("the old version must simply run")
	}
	if a.mayInstall("2.0.0", false) == nil {
		t.Error("the bad version would be installed again in a loop")
	}
	if a.mayInstall("2.0.0", true) != nil || a.mayInstall("2.0.1", false) != nil {
		t.Error("a newer version, or a request by hand, must go through")
	}
	m := readUpdateMark(a.cfg.DataDir)
	m.At = time.Now().Add(-retryUndone - time.Minute)
	_ = m.save(a.cfg.DataDir)
	if err := a.mayInstall("2.0.0", false); err != nil {
		t.Errorf("a day later: %v", err)
	}
	if err := a.installAgent(context.Background(), exe, next, "2.0.0"); err != nil {
		t.Fatal(err)
	}
	if m := readUpdateMark(a.cfg.DataDir); m.Failed != 1 || m.Undone || m.Starts != 0 {
		t.Errorf("mark of the second try: %+v", m)
	}
}

func TestAgentUpdateIsUndoneWhenItCannotConnect(t *testing.T) {
	a, exe := guardAgent(t, "2.0.0")
	writeScript(t, exe+".prev", "1.0.0")
	writeScript(t, exe, "2.0.0")
	_ = (&updateMark{From: "1.0.0", To: "2.0.0", Exe: exe}).save(a.cfg.DataDir)
	exited := false
	a.watchUpdate(context.Background(), 10*time.Millisecond, func() { exited = true })
	if !exited {
		t.Fatal("did not go back")
	}
	holds(t, exe, "1.0.0")
}

func TestAgentUpdateIsKeptOnceItWorked(t *testing.T) {
	a, exe := guardAgent(t, "2.0.0")
	writeScript(t, exe+".prev", "1.0.0")
	writeScript(t, exe, "2.0.0")
	_ = (&updateMark{From: "1.0.0", To: "2.0.0", Exe: exe}).save(a.cfg.DataDir)
	a.confirmUpdate()
	a.confirmUpdate() // reconnecting must not matter
	a.watchUpdate(context.Background(), time.Millisecond, func() { t.Error("went back although it works") })
	holds(t, exe, "2.0.0")
	if _, err := os.Stat(exe + ".prev"); err == nil || readUpdateMark(a.cfg.DataDir) != nil {
		t.Error("nothing was tidied up")
	}
}
