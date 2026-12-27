//go:build windows

package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

// TestControlSleeper is the program TestControlProgramForReal starts.
func TestControlSleeper(t *testing.T) {
	if os.Getenv("HELM_SLEEPER") == "1" {
		time.Sleep(time.Minute)
	}
}

func TestControlDriveForReal(t *testing.T) {
	ctx := realControl(t)
	if d, err := newUSBSystem().list(ctx); err != nil {
		t.Fatal(err)
	} else {
		t.Logf("USB drives of this machine: %+v", d)
	}
	vhd := filepath.Join(t.TempDir(), "stick.vhd")
	script := filepath.Join(t.TempDir(), "s.txt")
	run := func(s string) {
		_ = os.WriteFile(script, []byte(s), 0o600)
		if out, err := exec.Command("diskpart", "/s", script).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v", out, err)
		}
	}
	run(fmt.Sprintf("create vdisk file=\"%s\" maximum=200 type=fixed\r\nselect vdisk file=\"%s\"\r\nattach vdisk\r\ncreate partition primary\r\nformat fs=ntfs quick label=stick\r\nassign letter=S\r\n", vhd, vhd))
	defer func() {
		_ = os.WriteFile(script, []byte(fmt.Sprintf("select vdisk file=\"%s\"\r\ndetach vdisk\r\n", vhd)), 0o600)
		_ = exec.Command("diskpart", "/s", script).Run()
	}()
	if err := os.WriteFile(`S:\there.txt`, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	var sys winUSB
	for _, p := range diskInterfaces() {
		st, err := readDisk(p)
		t.Logf("%s: %+v %v", p, st, err)
		if on, ok := volumeDisks("S"); ok && on[st.number] {
			sys.bus = st.bus
		}
	}
	all, err := sys.list(ctx)
	if err != nil || len(all) == 0 {
		t.Fatal(all, err)
	}
	n := 0
	for _, d := range all {
		t.Logf("%+v", d)
		if !d.System {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d disks could be blocked, want only the test disk", n)
	}
	id := "FFFF:FFFF:TEST"
	useRealDrive(t, sys, id, func() bool { return tryWrite(`S:\`) }, func() bool { _, err := os.ReadFile(`S:\there.txt`); return err == nil })
}

func TestControlProgramForReal(t *testing.T) {
	realControl(t)
	win := os.Getenv("SystemRoot")
	names := fileNames(filepath.Join(win, "System32", "notepad.exe"))
	t.Logf("notepad is known as %q", names)
	if len(names) != 3 {
		t.Fatal("the names in a program could not be read")
	}
	var session uint32
	_, _, _ = procProcSession.Call(uintptr(os.Getpid()), uintptr(unsafe.Pointer(&session)))
	if session == 0 {
		t.Skip("this runner works in session 0, where nothing is closed")
	}
	self, _ := os.Executable()
	b, _ := os.ReadFile(self)
	exe := filepath.Join(t.TempDir(), "HelmTestGame.exe")
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	closeRealProgram(t, "HelmTestGame", func() *exec.Cmd {
		c := exec.Command(exe, "-test.run", "TestControlSleeper")
		c.Env = append(os.Environ(), "HELM_SLEEPER=1")
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		return c
	})
}
