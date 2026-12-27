//go:build darwin

package agent

import (
	"context"
	"fmt"
	"os"
	"strings"
	"syscall"
	"time"

	"helm/internal/proto"
)

// unixUSB keeps the volumes of a drive unmounted, or mounted read only. macOS leaves taking a drive away completely to
// Apple's device management, so Helm looks at what is mounted every two seconds.
type unixUSB struct{}

type macMount struct {
	dev, at string // dev without /dev/
	ro      bool
}

func macMountTable() []macMount {
	n, err := syscall.Getfsstat(nil, 2) // MNT_NOWAIT
	if err != nil || n <= 0 {
		return nil
	}
	buf := make([]syscall.Statfs_t, n+8)
	if n, err = syscall.Getfsstat(buf, 2); err != nil {
		return nil
	}
	str := func(b []int8) string {
		var sb strings.Builder
		for _, c := range b {
			if c == 0 {
				break
			}
			sb.WriteByte(byte(c))
		}
		return sb.String()
	}
	var out []macMount
	for _, s := range buf[:min(n, len(buf))] {
		if dev := str(s.Mntfromname[:]); strings.HasPrefix(dev, "/dev/disk") {
			out = append(out, macMount{dev: strings.TrimPrefix(dev, "/dev/"), at: str(s.Mntonname[:]), ro: s.Flags&1 != 0}) // MNT_RDONLY
		}
	}
	return out
}

func (unixUSB) changed() string {
	var b strings.Builder
	ents, _ := os.ReadDir("/dev")
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "disk") {
			b.WriteString(e.Name() + " ")
		}
	}
	for _, m := range macMountTable() {
		fmt.Fprintf(&b, "%s=%s:%v ", m.dev, m.at, m.ro)
	}
	return b.String()
}

func (unixUSB) list(ctx context.Context) ([]usbDisk, error) {
	raw, err := macIORegUSB(ctx)
	if err != nil {
		return nil, err
	}
	disks, err := parseIORegDisks(raw)
	if err != nil {
		return nil, err
	}
	mounts := macMountTable()
	for i := range disks {
		disks[i].State, disks[i].System = macDiskState(disks[i], mounts)
	}
	return disks, nil
}

// macDiskState says what can be done with a drive now, from what is mounted. With nothing mounted there is no state yet.
func macDiskState(d usbDisk, mounts []macMount) (state string, system bool) {
	n, ro := 0, 0
	for _, m := range mounts {
		if !macOnDisk(m.dev, d.Parts) {
			continue
		}
		if m.at == "/" || strings.HasPrefix(m.at, "/System/Volumes/") || strings.HasPrefix(m.at, "/private/var") {
			system = true
		}
		if n++; m.ro {
			ro++
		}
	}
	switch {
	case n == 0:
		return "", system
	case ro == n:
		return proto.USBRead, system
	}
	return proto.USBAllow, system
}

func (unixUSB) set(ctx context.Context, d usbDisk, state string) error {
	var mine []macMount
	for _, m := range macMountTable() {
		if macOnDisk(m.dev, d.Parts) {
			mine = append(mine, m)
		}
	}
	unmount := func(m macMount) error {
		if _, err := lrun(ctx, 30*time.Second, nil, "diskutil", "unmount", m.dev); err == nil {
			return nil
		}
		_, err := lrun(ctx, 30*time.Second, nil, "diskutil", "unmount", "force", m.dev)
		return err
	}
	switch state {
	case proto.USBBlock:
		for _, m := range mine {
			if err := unmount(m); err != nil {
				return err
			}
		}
		return nil
	case proto.USBRead:
		for _, m := range mine {
			if m.ro {
				continue
			}
			if err := unmount(m); err != nil {
				return err
			}
			if _, err := lrun(ctx, 60*time.Second, nil, "diskutil", "mount", "readOnly", m.dev); err != nil {
				return err
			}
		}
		return nil
	}
	for _, m := range mine { // read only until now
		if m.ro {
			if err := unmount(m); err != nil {
				return err
			}
		}
	}
	var last error
	for _, w := range macWholeDisks(d.Parts) {
		if _, err := lrun(ctx, 60*time.Second, nil, "diskutil", "mountDisk", w); err != nil {
			last = err
		}
	}
	return last
}

func (unixUSB) present(d usbDisk) bool {
	raw, err := macIORegUSB(context.Background())
	if err != nil {
		return true // unknown: keep it on the list
	}
	disks, err := parseIORegDisks(raw)
	if err != nil {
		return true
	}
	for _, x := range disks {
		if x.ID == d.ID && x.Dev == d.Dev {
			return true
		}
	}
	return false
}

func linuxUserApps(seen map[int]string) []userProc { return nil }
