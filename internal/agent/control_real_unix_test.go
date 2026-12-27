//go:build !windows

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestControlDriveForReal(t *testing.T) {
	ctx := realControl(t)
	d, err := newUSBSystem().list(ctx)
	t.Logf("USB drives of this machine: %+v %v", d, err)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		realMacDrive(t)
		return
	}
	mnt := os.Getenv("HELM_USB_MOUNT") // prepared by the workflow: an emulated USB stick, mounted here
	if mnt == "" {
		t.Skip("no emulated USB stick on this machine")
	}
	if len(d) != 1 || d[0].System {
		t.Fatalf("want exactly the emulated stick: %+v", d)
	}
	mount := func() { // what the desktop does
		if m, _ := filepath.Glob("/dev/disk/by-label/HELMSTICK"); len(m) == 1 && exec.Command("mountpoint", "-q", mnt).Run() != nil {
			_ = exec.Command("mount", m[0], mnt).Run()
		}
	}
	on := func() bool { mount(); return exec.Command("mountpoint", "-q", mnt).Run() == nil }
	useRealDrive(t, newUSBSystem(), d[0].ID, func() bool { return on() && tryWrite(mnt) },
		func() bool { _, err := os.ReadFile(mnt + "/there.txt"); return on() && err == nil })
}

func TestControlProgramForReal(t *testing.T) {
	realControl(t)
	self, _ := os.Executable()
	b, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "helm")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	exe := filepath.Join(dir, "HelmTestGame")
	if runtime.GOOS == "darwin" {
		exe = filepath.Join(dir, "HelmTestGame.app", "Contents", "MacOS", "run")
	}
	_ = os.MkdirAll(filepath.Dir(exe), 0o755)
	_ = os.Chmod(dir, 0o755)
	if err := os.WriteFile(exe, b, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("codesign", "-f", "-s", "-", exe).CombinedOutput()
		t.Logf("codesign: %s %v", out, err)
	}
	closeRealProgram(t, "HelmTestGame", func() *exec.Cmd {
		c := exec.Command(exe, "-test.run", "TestControlSleeper")
		c.Dir = dir
		c.Env = append(os.Environ(), "HELM_SLEEPER=1")
		if os.Getuid() == 0 {
			uid := uint32(1001)
			if runtime.GOOS == "darwin" {
				uid = 501
			}
			c.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uid, Gid: 20}}
		}
		if err := c.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond)
		out, _ := exec.Command("ps", "-axo", "pid=,uid=,comm=").Output()
		for _, l := range strings.Split(string(out), "\n") {
			if strings.Contains(l, "HelmTest") {
				t.Log(l)
			}
		}
		return c
	})
}
