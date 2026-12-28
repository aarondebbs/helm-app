//go:build linux

package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"helm/internal/proto"
)

// unixUSB blocks a drive by taking its USB storage driver away (it comes back when the driver is given back, or by plugging
// the drive in again), and makes one read only at the block device.
type unixUSB struct{}

const sysBlock = "/sys/block"

func (unixUSB) changed() string {
	ents, _ := os.ReadDir(sysBlock)
	var b strings.Builder
	for _, e := range ents {
		if n := e.Name(); strings.HasPrefix(n, "sd") || strings.HasPrefix(n, "sr") {
			b.WriteString(n + readFile(filepath.Join(sysBlock, n, "ro")) + " ")
		}
	}
	return b.String()
}

// usbParents finds the USB interface (1-2:1.0) and the USB device (1-2) a disk belongs to.
func usbParents(path string) (iface, dev string) {
	for p := path; len(p) > len("/sys/devices"); p = filepath.Dir(p) {
		base := filepath.Base(p)
		if iface == "" && strings.Contains(base, ":") && readFile(filepath.Join(p, "bInterfaceClass")) != "" {
			iface = p
		}
		if iface != "" && readFile(filepath.Join(p, "idVendor")) != "" {
			return iface, p
		}
	}
	return "", ""
}

func (unixUSB) list(ctx context.Context) ([]usbDisk, error) {
	ents, err := os.ReadDir(sysBlock)
	if err != nil {
		return nil, err
	}
	system := systemDisks()
	out := []usbDisk{}
	for _, e := range ents {
		n := e.Name()
		path, err := filepath.EvalSymlinks(filepath.Join(sysBlock, n))
		if err != nil {
			continue
		}
		iface, dev := usbParents(path)
		if dev == "" {
			continue
		}
		serial := readFile(filepath.Join(dev, "serial"))
		d := usbDisk{Dev: n, Parts: []string{iface}, USBDrive: proto.USBDrive{
			ID:     proto.DriveID(readFile(filepath.Join(dev, "idVendor")), readFile(filepath.Join(dev, "idProduct")), serial),
			Name:   driveName(readFile(filepath.Join(path, "device", "vendor")), readFile(filepath.Join(path, "device", "model"))),
			State:  proto.USBAllow,
			System: system[n], NoSerial: serial == ""}}
		if readFile(filepath.Join(path, "ro")) == "1" {
			d.State = proto.USBRead
		}
		if proto.ValidDriveID(d.ID) {
			out = append(out, d)
		}
	}
	// a card reader or an enclosure is one USB device with several disks: when the system runs from one, all are safe
	for i := range out {
		for j := range out {
			if out[j].System && out[i].Parts[0] == out[j].Parts[0] {
				out[i].System = true
			}
		}
	}
	return out, nil
}

// systemDisks are the disks this computer needs to run: what holds the system, the boot files, swap and Helm itself.
func systemDisks() map[string]bool {
	res := map[string]bool{}
	for _, m := range usbMountTable() {
		switch {
		case m.at == "/", m.at == "/usr", m.at == "/var", m.at == "/home", m.at == "/etc", m.at == "/opt", m.at == "/boot", strings.HasPrefix(m.at, "/boot/"), strings.HasPrefix(m.at, "/var/lib"):
			baseDisks(m.dev, res, 0)
		}
	}
	for i, ln := range strings.Split(readFile("/proc/swaps"), "\n") {
		if f := strings.Fields(ln); i > 0 && len(f) > 0 {
			baseDisks(f[0], res, 0)
		}
	}
	// btrfs and overlay roots do not name a disk in the mount table: ask for the device number instead
	for _, p := range []string{"/", "/boot", "/var", "/usr"} {
		var st syscall.Stat_t
		if syscall.Stat(p, &st) == nil {
			if link, err := filepath.EvalSymlinks(fmt.Sprintf("/sys/dev/block/%d:%d", major(uint64(st.Dev)), minor(uint64(st.Dev)))); err == nil {
				baseDisks(filepath.Base(link), res, 0)
			}
		}
	}
	return res
}

func major(d uint64) uint64 { return d >> 8 & 0xfff }
func minor(d uint64) uint64 { return d&0xff | d>>12&0xfff00 }

// baseDisks follows partitions, encryption, LVM and RAID down to the disks below.
func baseDisks(dev string, res map[string]bool, depth int) {
	if depth > 8 {
		return
	}
	if strings.HasPrefix(dev, "/dev/") {
		p, err := filepath.EvalSymlinks(dev)
		if err != nil {
			return
		}
		dev = filepath.Base(p)
	}
	path, err := filepath.EvalSymlinks(filepath.Join("/sys/class/block", filepath.Base(dev)))
	if err != nil {
		return
	}
	if _, err := os.Stat(filepath.Join(path, "partition")); err == nil {
		baseDisks(filepath.Base(filepath.Dir(path)), res, depth+1)
		return
	}
	res[filepath.Base(path)] = true
	below, _ := os.ReadDir(filepath.Join(path, "slaves"))
	for _, s := range below {
		baseDisks(s.Name(), res, depth+1)
	}
}

type linuxMount struct{ dev, at string }

func usbMountTable() []linuxMount {
	unesc := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)
	var out []linuxMount
	for _, ln := range strings.Split(readFile("/proc/self/mounts"), "\n") {
		if f := strings.Fields(ln); len(f) > 2 {
			out = append(out, linuxMount{unesc.Replace(f[0]), unesc.Replace(f[1])})
		}
	}
	return out
}

func (unixUSB) mountsOf(disk string) []linuxMount {
	var out []linuxMount
	for _, m := range usbMountTable() {
		if !strings.HasPrefix(m.dev, "/dev/") {
			continue
		}
		on := map[string]bool{}
		if baseDisks(m.dev, on, 0); on[disk] {
			out = append(out, m)
		}
	}
	return out
}

func (u unixUSB) unmount(disk string) {
	syscall.Sync()
	ms := u.mountsOf(disk)
	for i := len(ms) - 1; i >= 0; i-- { // the innermost first
		if syscall.Unmount(ms[i].at, 0) != nil {
			_ = syscall.Unmount(ms[i].at, syscall.MNT_DETACH)
		}
	}
}

func (u unixUSB) set(ctx context.Context, d usbDisk, state string) error {
	if len(d.Parts) == 0 {
		return errUSBGone
	}
	iface := d.Parts[0]
	switch state {
	case proto.USBBlock:
		drv, err := filepath.EvalSymlinks(filepath.Join(iface, "driver"))
		if err != nil {
			return errUSBGone
		}
		u.unmount(d.Dev)
		return os.WriteFile(filepath.Join(drv, "unbind"), []byte(filepath.Base(iface)), 0o200)
	case proto.USBRead:
		for _, m := range u.mountsOf(d.Dev) {
			if _, err := lrun(ctx, 20*time.Second, nil, "mount", "-o", "remount,ro", m.at); err != nil {
				u.unmount(d.Dev) // something is writing: take it away, it can be opened again read only
				break
			}
		}
		return u.readOnly(ctx, d.Dev, true)
	}
	if _, err := os.Stat(iface); err != nil {
		return errUSBGone
	}
	if _, err := os.Stat(filepath.Join(iface, "driver")); err != nil {
		return os.WriteFile("/sys/bus/usb/drivers_probe", []byte(filepath.Base(iface)), 0o200)
	}
	if err := u.readOnly(ctx, d.Dev, false); err != nil {
		return err
	}
	for _, m := range u.mountsOf(d.Dev) { // still open the way it was
		if _, err := lrun(ctx, 20*time.Second, nil, "mount", "-o", "remount,rw", m.at); err != nil {
			u.unmount(d.Dev) // it can be opened again, now for writing
			break
		}
	}
	return nil
}

func (unixUSB) readOnly(ctx context.Context, disk string, on bool) error {
	flag := "--setrw"
	if on {
		flag = "--setro"
	}
	args := []string{flag, "/dev/" + disk}
	parts, _ := filepath.Glob(filepath.Join(sysBlock, disk, disk+"*"))
	for _, p := range parts {
		args = append(args, "/dev/"+filepath.Base(p))
	}
	_, err := lrun(ctx, 20*time.Second, nil, "blockdev", args...)
	return err
}

func (unixUSB) present(d usbDisk) bool {
	if len(d.Parts) == 0 {
		return false
	}
	dev := filepath.Dir(d.Parts[0]) // another drive in the same port is another drive
	return d.ID == proto.DriveID(readFile(filepath.Join(dev, "idVendor")), readFile(filepath.Join(dev, "idProduct")), readFile(filepath.Join(dev, "serial")))
}

// linuxUserApps reads /proc. Programs of the system's own accounts are left out.
func linuxUserApps(seen map[int]string) []userProc {
	ents, _ := os.ReadDir("/proc")
	alive := map[int]bool{}
	var out []userProc
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		dir := "/proc/" + e.Name()
		fi, err := os.Stat(dir)
		if err != nil {
			continue
		}
		st, ok := fi.Sys().(*syscall.Stat_t)
		if !ok || st.Uid < 1000 || st.Uid >= 65534 {
			continue
		}
		exe, _ := os.Readlink(dir + "/exe")
		exe = strings.TrimSuffix(exe, " (deleted)")
		alive[pid] = true
		comm := readFile(dir + "/comm")
		if exe == "" || seen[pid] == exe+comm {
			continue
		}
		seen[pid] = exe + comm
		argv0, _, _ := strings.Cut(readFile(dir+"/cmdline"), "\x00")
		p := userProc{pid: pid, name: filepath.Base(exe), names: []string{filepath.Base(exe), comm}}
		if strings.HasPrefix(argv0, "/") {
			p.names = append(p.names, filepath.Base(argv0))
		}
		out = append(out, p)
	}
	for pid := range seen {
		if !alive[pid] {
			delete(seen, pid)
		}
	}
	return out
}
