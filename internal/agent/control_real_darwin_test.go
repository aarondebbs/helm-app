//go:build darwin

package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"helm/internal/proto"
)

// macTestUSB is a disk image that takes the place of a USB drive, which a hosted Mac does not have.
type macTestUSB struct {
	usbSystem
	d usbDisk
}

func (m macTestUSB) present(usbDisk) bool { return true }

func (m macTestUSB) list(ctx context.Context) ([]usbDisk, error) {
	d := m.d
	d.State, d.System = macDiskState(d, macMountTable())
	return []usbDisk{d}, nil
}

func realMacDrive(t *testing.T) {
	if len(macMountTable()) == 0 {
		t.Fatal("the mount table is empty")
	}
	if st, system := macDiskState(usbDisk{Parts: []string{macMountTable()[0].dev}}, macMountTable()); !system {
		t.Fatalf("the disk with %s must count as the system's (%s)", macMountTable()[0].at, st)
	}
	img := filepath.Join(t.TempDir(), "stick.dmg")
	if out, err := exec.Command("hdiutil", "create", "-size", "60m", "-fs", "APFS", "-volname", "HELMSTICK", img).CombinedOutput(); err != nil {
		t.Fatalf("%s %v", out, err)
	}
	out, err := exec.Command("hdiutil", "attach", img).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v", out, err)
	}
	t.Logf("%s", out)
	parts := regexp.MustCompile(`disk\d+(s\d+)*`).FindAllString(string(out), -1)
	defer exec.Command("hdiutil", "detach", "-force", parts[0]).Run()
	mnt := "/Volumes/HELMSTICK"
	if err := os.WriteFile(mnt+"/there.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	sys := macTestUSB{usbSystem: unixUSB{}, d: usbDisk{Dev: parts[0], Parts: parts, USBDrive: proto.USBDrive{ID: "FFFF:FFFF:TEST", Name: "Test stick"}}}
	t.Logf("%+v; wholes %s", sys.d, strings.Join(macWholeDisks(parts), " "))
	useRealDrive(t, sys, "FFFF:FFFF:TEST", func() bool { return tryWrite(mnt) }, func() bool { _, err := os.ReadFile(mnt + "/there.txt"); return err == nil })
}
