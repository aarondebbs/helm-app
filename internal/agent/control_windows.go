//go:build windows

package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"helm/internal/proto"
)

// winUSB blocks a drive by switching its disk device off, or by taking the disk offline where Windows does not let the device
// be switched off. Read only is an attribute of the disk. All of it ends when the drive is plugged in again or Windows
// restarts, and Windows policies are left alone.
type winUSB struct {
	bus uint32 // the bus type that counts as USB; tests use a virtual disk
}

func newUSBSystem() usbSystem { return winUSB{bus: busUSB} }

var (
	cfgmgr32          = syscall.NewLazyDLL("cfgmgr32.dll")
	procCMIfListSize  = cfgmgr32.NewProc("CM_Get_Device_Interface_List_SizeW")
	procCMIfList      = cfgmgr32.NewProc("CM_Get_Device_Interface_ListW")
	procCMLocate      = cfgmgr32.NewProc("CM_Locate_DevNodeW")
	procCMParent      = cfgmgr32.NewProc("CM_Get_Parent")
	procCMDeviceID    = cfgmgr32.NewProc("CM_Get_Device_IDW")
	procCMDisable     = cfgmgr32.NewProc("CM_Disable_DevNode")
	procCMEnable      = cfgmgr32.NewProc("CM_Enable_DevNode")
	versionDLL        = syscall.NewLazyDLL("version.dll")
	procVerSize       = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procVerInfo       = versionDLL.NewProc("GetFileVersionInfoW")
	procVerQuery      = versionDLL.NewProc("VerQueryValueW")
	procProcSession   = kernel32.NewProc("ProcessIdToSessionId")
	procFullImageName = kernel32.NewProc("QueryFullProcessImageNameW")
	guidDiskInterface = syscall.GUID{Data1: 0x53f56307, Data2: 0xb6bf, Data3: 0x11d0, Data4: [8]byte{0x94, 0xf2, 0x00, 0xa0, 0xc9, 0x1e, 0xfb, 0x8b}}
)

const (
	busUSB = 7

	ioctlStorageQuery     = 0x2D1400
	ioctlDeviceNumber     = 0x2D1080
	ioctlCheckMedia       = 0x2D0800
	ioctlDiskGetAttrs     = 0x700F0
	ioctlDiskSetAttrs     = 0x7C0F4
	ioctlDiskUpdateProps  = 0x70140
	ioctlVolumeExtents    = 0x560000
	fsctlLockVolume       = 0x90018
	fsctlUnlockVolume     = 0x9001C
	fsctlDismountVolume   = 0x90020
	diskAttrOffline       = 1
	diskAttrReadOnly      = 2
	cmDisableAbsolute     = 1
	cmDisableUINotOK      = 4
	processQueryLimited   = 0x1000
	shareReadWrite        = syscall.FILE_SHARE_READ | syscall.FILE_SHARE_WRITE
	genericReadWrite      = syscall.GENERIC_READ | syscall.GENERIC_WRITE
	maxDeviceID           = 200
	snapshotProcesses     = 2
	storageDescriptorSize = 1024
)

func openDevice(path string, access uint32) (syscall.Handle, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0, err
	}
	return syscall.CreateFile(p, access, shareReadWrite, nil, syscall.OPEN_EXISTING, 0, 0)
}

func deviceIoctl(h syscall.Handle, code uint32, in, out []byte) (int, error) {
	var n uint32
	var ip, op *byte
	if len(in) > 0 {
		ip = &in[0]
	}
	if len(out) > 0 {
		op = &out[0]
	}
	err := syscall.DeviceIoControl(h, code, ip, uint32(len(in)), op, uint32(len(out)), &n, nil)
	return int(n), err
}

func u32(b []byte, at int) uint32 {
	if at+4 > len(b) {
		return 0
	}
	return uint32(b[at]) | uint32(b[at+1])<<8 | uint32(b[at+2])<<16 | uint32(b[at+3])<<24
}

func putU32(b []byte, at int, v uint32) {
	b[at], b[at+1], b[at+2], b[at+3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
}

// diskInterfaces lists the paths of the disks that work now. A switched-off disk has none.
func diskInterfaces() []string {
	for range 3 { // the list can grow between the two calls
		var n uint32
		if r, _, _ := procCMIfListSize.Call(uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&guidDiskInterface)), 0, 0); r != 0 || n == 0 {
			return nil
		}
		buf := make([]uint16, n)
		if r, _, _ := procCMIfList.Call(uintptr(unsafe.Pointer(&guidDiskInterface)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(n), 0); r != 0 {
			continue
		}
		return splitMultiSZ(buf)
	}
	return nil
}

func splitMultiSZ(buf []uint16) []string {
	var out []string
	start := 0
	for i, c := range buf {
		if c == 0 {
			if i > start {
				out = append(out, syscall.UTF16ToString(buf[start:i]))
			}
			start = i + 1
		}
	}
	return out
}

func (w winUSB) changed() string {
	var b strings.Builder
	for _, p := range diskInterfaces() {
		b.WriteString(p)
		if !hasMedia(p) {
			b.WriteString(" empty")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// hasMedia is false for a card reader without a card.
func hasMedia(path string) bool {
	h, err := openDevice(path, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	_, err = deviceIoctl(h, ioctlCheckMedia, nil, nil)
	return err == nil
}

func locateDev(id string) (uint32, bool) {
	p, err := syscall.UTF16PtrFromString(id)
	if err != nil {
		return 0, false
	}
	var dn uint32
	r, _, _ := procCMLocate.Call(uintptr(unsafe.Pointer(&dn)), uintptr(unsafe.Pointer(p)), 0)
	return dn, r == 0
}

func deviceID(dn uint32) string {
	buf := make([]uint16, maxDeviceID+1)
	if r, _, _ := procCMDeviceID.Call(uintptr(dn), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0); r != 0 {
		return ""
	}
	return syscall.UTF16ToString(buf)
}

// usbIdentity walks up from a disk to its USB device and reads maker, model and serial number from its name.
func usbIdentity(instance string) (id string, noSerial bool) {
	dn, ok := locateDev(instance)
	for i := 0; ok && i < 5; i++ {
		var up uint32
		if r, _, _ := procCMParent.Call(uintptr(unsafe.Pointer(&up)), uintptr(dn), 0); r != 0 {
			return "", false
		}
		dn = up
		if id, noSerial := parseUSBInstance(deviceID(dn)); id != "" {
			return id, noSerial
		}
	}
	return "", false
}

// deviceState is what a disk tells about itself.
type deviceState struct {
	bus      uint32
	number   uint32
	name     string
	readOnly bool
}

func readDisk(path string) (deviceState, error) {
	var st deviceState
	h, err := openDevice(path, 0)
	if err != nil {
		return st, err
	}
	defer syscall.CloseHandle(h)
	out := make([]byte, storageDescriptorSize)
	n, err := deviceIoctl(h, ioctlStorageQuery, make([]byte, 12), out) // StorageDeviceProperty, PropertyStandardQuery
	if err != nil {
		return st, err
	}
	out = out[:n]
	st.bus = u32(out, 28)
	text := func(at uint32) string {
		if at == 0 || int(at) >= len(out) {
			return ""
		}
		s, _, _ := strings.Cut(string(out[at:]), "\x00")
		return s
	}
	st.name = driveName(text(u32(out, 12)), text(u32(out, 16)))
	num := make([]byte, 12) // STORAGE_DEVICE_NUMBER: type, number, partition
	if _, err := deviceIoctl(h, ioctlDeviceNumber, nil, num); err != nil {
		return st, err
	}
	st.number = u32(num, 4)
	return st, nil
}

// diskAttrs reads whether a disk is offline or read only. It needs read access, which a drive without a card in it does
// not give.
func diskAttrs(path string) uint32 {
	h, err := openDevice(path, syscall.GENERIC_READ)
	if err != nil {
		return 0
	}
	defer syscall.CloseHandle(h)
	out := make([]byte, 16) // GET_DISK_ATTRIBUTES: version, reserved, attributes
	if _, err := deviceIoctl(h, ioctlDiskGetAttrs, nil, out); err != nil {
		return 0
	}
	return u32(out, 8)
}

// systemDiskNumbers are the disks Windows runs from. When they cannot be told, ok is false and nothing is blocked.
func systemDiskNumbers() (map[uint32]bool, bool) {
	buf := make([]uint16, 300)
	r, _, _ := kernel32.NewProc("GetSystemWindowsDirectoryW").Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	win := syscall.UTF16ToString(buf)
	if r == 0 || len(win) < 2 || win[1] != ':' {
		return nil, false
	}
	return volumeDisks(win[:1])
}

func volumeDisks(letter string) (map[uint32]bool, bool) {
	h, err := openDevice(`\\.\`+letter+`:`, 0)
	if err != nil {
		return nil, false
	}
	defer syscall.CloseHandle(h)
	out := make([]byte, 8+24*32) // VOLUME_DISK_EXTENTS: count, padding, then {disk, padding, start, length}
	n, err := deviceIoctl(h, ioctlVolumeExtents, nil, out)
	if err != nil || n < 32 {
		return nil, false
	}
	res := map[uint32]bool{}
	for i := 0; i < int(u32(out, 0)) && 8+24*i+4 <= n; i++ {
		res[u32(out, 8+24*i)] = true
	}
	return res, len(res) > 0
}

func (w winUSB) list(ctx context.Context) ([]usbDisk, error) {
	system, ok := systemDiskNumbers()
	if !ok {
		return nil, fmt.Errorf("could not find the disk Windows runs from")
	}
	out := []usbDisk{}
	for _, path := range diskInterfaces() {
		st, err := readDisk(path)
		if err != nil || st.bus != w.bus {
			continue
		}
		dev := instanceOfInterface(path)
		id, noSerial := usbIdentity(dev)
		if w.bus != busUSB && id == "" { // tests
			id = "FFFF:FFFF:TEST"
		}
		if id == "" {
			continue
		}
		d := usbDisk{Dev: dev, Parts: []string{path}, USBDrive: proto.USBDrive{ID: id, Name: st.name, NoSerial: noSerial, State: proto.USBAllow, System: system[st.number]}}
		if !hasMedia(path) {
			d.State = ""
		} else if at := diskAttrs(path); at&diskAttrOffline != 0 {
			d.State = proto.USBBlock
		} else if at&diskAttrReadOnly != 0 {
			d.State = proto.USBRead
		}
		out = append(out, d)
	}
	return out, nil
}

func (w winUSB) set(ctx context.Context, d usbDisk, state string) error {
	dn, ok := locateDev(d.Dev)
	if !ok {
		return fmt.Errorf("the drive is not there any more")
	}
	switch state {
	case proto.USBBlock:
		w.dismount(d) // saves what is still waiting to be written, and lets go of the drive
		r, _, _ := procCMDisable.Call(uintptr(dn), cmDisableAbsolute|cmDisableUINotOK, 0)
		if r == 0 {
			return nil
		}
		if err := w.setAttrs(d, diskAttrOffline, diskAttrOffline); err != nil {
			return fmt.Errorf("Windows would not switch it off (code %d) or take it offline: %v", r, err)
		}
		return nil
	case proto.USBRead:
		return w.setAttrs(d, diskAttrReadOnly, diskAttrReadOnly)
	}
	if len(d.Parts) > 0 && inList(diskInterfaces(), d.Parts[0]) { // it was not the device that was switched off
		return w.setAttrs(d, 0, diskAttrOffline|diskAttrReadOnly)
	}
	if r, _, _ := procCMEnable.Call(uintptr(dn), 0); r != 0 {
		return fmt.Errorf("Windows would not switch it on (code %d)", r)
	}
	return nil
}

// dismount closes the volumes of a drive. The ones in use are closed too: programs get an error on their next write.
func (winUSB) dismount(d usbDisk) {
	if len(d.Parts) == 0 {
		return
	}
	st, err := readDisk(d.Parts[0])
	if err != nil {
		return
	}
	for c := 'A'; c <= 'Z'; c++ {
		on, ok := volumeDisks(string(c))
		if !ok || !on[st.number] {
			continue
		}
		h, err := openDevice(`\\.\`+string(c)+`:`, genericReadWrite)
		if err != nil {
			continue
		}
		_ = syscall.FlushFileBuffers(h)
		_, lockErr := deviceIoctl(h, fsctlLockVolume, nil, nil)
		_, _ = deviceIoctl(h, fsctlDismountVolume, nil, nil)
		if lockErr == nil {
			_, _ = deviceIoctl(h, fsctlUnlockVolume, nil, nil)
		}
		syscall.CloseHandle(h)
	}
}

// setAttrs changes the attributes in mask, until the drive is plugged in again.
func (w winUSB) setAttrs(d usbDisk, attrs, mask byte) error {
	if len(d.Parts) == 0 {
		return fmt.Errorf("the drive is not there any more")
	}
	h, err := openDevice(d.Parts[0], genericReadWrite)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	in := make([]byte, 40) // SET_DISK_ATTRIBUTES: version, persist (no) + padding, attributes, mask, reserved
	putU32(in, 0, 40)
	in[8], in[16] = attrs, mask
	if _, err := deviceIoctl(h, ioctlDiskSetAttrs, in, nil); err != nil {
		return err
	}
	_, _ = deviceIoctl(h, ioctlDiskUpdateProps, nil, nil)
	w.dismount(d) // Windows opens the volumes again, now knowing
	if diskAttrs(d.Parts[0])&uint32(mask) != uint32(attrs) {
		return fmt.Errorf("Windows did not accept the change")
	}
	return nil
}

func (winUSB) present(d usbDisk) bool {
	_, ok := locateDev(d.Dev)
	return ok
}

// ---- programs ----

// newUserApps finds the programs people started since the last call. Session 0 belongs to Windows and its services.
func newUserApps(seen map[int]string) []userProc {
	snap, err := syscall.CreateToolhelp32Snapshot(snapshotProcesses, 0)
	if err != nil {
		return nil
	}
	defer syscall.CloseHandle(snap)
	var e syscall.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	alive := map[int]bool{}
	var out []userProc
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		pid, name := int(e.ProcessID), syscall.UTF16ToString(e.ExeFile[:])
		if pid <= 4 {
			continue
		}
		alive[pid] = true
		if seen[pid] == name {
			continue
		}
		seen[pid] = name
		var session uint32
		if r, _, _ := procProcSession.Call(uintptr(pid), uintptr(unsafe.Pointer(&session))); r == 0 || session == 0 {
			continue
		}
		p := userProc{pid: pid, name: name, names: []string{name}}
		if path := processPath(uint32(pid)); path != "" {
			p.names = append(p.names, filepath.Base(path))
			p.names = append(p.names, fileNames(path)...)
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

func processPath(pid uint32) string {
	h, err := syscall.OpenProcess(processQueryLimited, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if r, _, _ := procFullImageName.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

// fileNames reads the names the maker wrote into a program, so that renaming the file does not get around a rule.
func fileNames(path string) []string {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil
	}
	size, _, _ := procVerSize.Call(uintptr(unsafe.Pointer(p)), 0)
	if size == 0 || size > 1<<20 {
		return nil
	}
	buf := make([]byte, size)
	if r, _, _ := procVerInfo.Call(uintptr(unsafe.Pointer(p)), 0, size, uintptr(unsafe.Pointer(&buf[0]))); r == 0 {
		return nil
	}
	query := func(what string) []byte {
		q, _ := syscall.UTF16PtrFromString(what)
		var at unsafe.Pointer
		var n uint32
		if r, _, _ := procVerQuery.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(q)), uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&n))); r == 0 || at == nil || n == 0 {
			return nil
		}
		off := uintptr(at) - uintptr(unsafe.Pointer(&buf[0]))
		if off >= size {
			return nil
		}
		return buf[off:]
	}
	tr := query(`\VarFileInfo\Translation`)
	if len(tr) < 4 {
		return nil
	}
	lang := fmt.Sprintf("%02x%02x%02x%02x", tr[1], tr[0], tr[3], tr[2])
	var out []string
	for _, k := range []string{"OriginalFilename", "ProductName", "FileDescription"} {
		b := query(`\StringFileInfo\` + lang + `\` + k)
		var s []uint16
		for i := 0; i+1 < len(b) && i < 400; i += 2 {
			c := uint16(b[i]) | uint16(b[i+1])<<8
			if c == 0 {
				break
			}
			s = append(s, c)
		}
		if t := strings.TrimSpace(syscall.UTF16ToString(s)); t != "" {
			out = append(out, t)
		}
	}
	return out
}
