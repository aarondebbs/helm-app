package agent

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

type fakeUSB struct {
	disks  []usbDisk // plugged in
	state  map[string]string
	noRead bool
	calls  []string
}

func (f *fakeUSB) changed() string { return string(mustJSON([]any{f.disks, f.state})) }
func (f *fakeUSB) list(context.Context) ([]usbDisk, error) {
	var out []usbDisk
	for _, d := range f.disks {
		if d.State = f.state[d.Dev]; d.State == "" {
			d.State = proto.USBAllow
		}
		if d.State != proto.USBBlock {
			out = append(out, d)
		}
	}
	return out, nil
}
func (f *fakeUSB) set(_ context.Context, d usbDisk, s string) error {
	f.calls = append(f.calls, d.Dev+"="+s)
	if s == proto.USBRead && f.noRead {
		return errors.New("not supported")
	}
	f.state[d.Dev] = s
	return nil
}
func (f *fakeUSB) present(d usbDisk) bool {
	for _, x := range f.disks {
		if x.Dev == d.Dev && x.ID == d.ID {
			return true
		}
	}
	return false
}

func controlAgent(t *testing.T, dir string, sys *fakeUSB) (*Agent, *[]string) {
	t.Helper()
	a, err := New(Config{Server: "https://x", DataDir: dir}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	told := &[]string{}
	a.control.sys = sys
	a.control.tell = func(title, text string) error { *told = append(*told, title+": "+text); return nil }
	a.control.apps = func(map[int]string) []userProc { return nil }
	return a, told
}

const (
	stickID = "0781:5581:AA"
	otherID = "0951:1666:BB"
)

func stick(dev, id string) usbDisk {
	return usbDisk{Dev: dev, USBDrive: proto.USBDrive{ID: id, Name: "Stick " + dev}}
}

func TestControlBlocksAndReleasesDrives(t *testing.T) {
	ctx := context.Background()
	sys := &fakeUSB{state: map[string]string{}, disks: []usbDisk{stick("a", stickID), stick("b", otherID)}}
	root := stick("root", "1234:1234:SYS")
	root.System = true
	sys.disks = append(sys.disks, root)
	dir := t.TempDir()
	a, told := controlAgent(t, dir, sys)
	a.controlPass(ctx)
	if len(sys.calls) != 0 {
		t.Fatalf("without rules nothing may be touched: %v", sys.calls)
	}
	a.setControl(proto.ControlPolicy{USB: proto.USBBlock, Drives: []string{otherID}, Contact: "ext 12"})
	a.controlPass(ctx)
	a.controlPass(ctx)
	if sys.state["a"] != proto.USBBlock || sys.state["b"] != "" || sys.state["root"] != "" {
		t.Fatalf("only the unapproved drive should be blocked: %v", sys.state)
	}
	if len(*told) != 1 || !strings.Contains((*told)[0], "ext 12") {
		t.Fatalf("the person should be told once, with the contact: %v", *told)
	}
	evs := a.self.pending
	if len(evs) != 1 || evs[0].Kind != "usb" || !evs[0].OK || evs[0].Drive != stickID {
		t.Fatalf("event: %+v", evs)
	}

	// A new agent (an update, a restart) still knows what it has to release, without the server.
	b, _ := controlAgent(t, dir, sys)
	b.controlLoad()
	b.setControl(proto.ControlPolicy{USB: proto.USBBlock, Drives: []string{stickID, otherID}})
	b.controlPass(ctx)
	if sys.state["a"] != proto.USBAllow || len(b.control.held) != 0 {
		t.Fatalf("an approved drive must work again: %v %v", sys.state, b.control.held)
	}

	// A timed unlock ends by itself.
	b.setControl(proto.ControlPolicy{USB: proto.USBBlock, Unlock: time.Now().Add(time.Hour).Unix()})
	b.controlPass(ctx)
	if sys.state["a"] != proto.USBAllow {
		t.Fatal("unlocked, but blocked")
	}
	b.control.pol.Unlock = time.Now().Add(-time.Second).Unix()
	b.controlPass(ctx)
	if sys.state["a"] != proto.USBBlock || sys.state["b"] != proto.USBBlock {
		t.Fatalf("the unlock is over: %v", sys.state)
	}

	// From blocked to read only, and then off.
	b.setControl(proto.ControlPolicy{USB: proto.USBRead})
	b.controlPass(ctx)
	b.controlPass(ctx)
	if sys.state["a"] != proto.USBRead {
		t.Fatalf("read only: %v", sys.state)
	}
	b.controlRelease(ctx)
	if sys.state["a"] != proto.USBAllow || sys.state["b"] != proto.USBAllow || len(b.control.held) != 0 {
		t.Fatalf("release: %v %v", sys.state, b.control.held)
	}
	if sys.state["root"] != "" {
		t.Fatal("the disk the PC runs from was touched")
	}
}

func TestControlBlocksWhatCannotBeReadOnly(t *testing.T) {
	ctx := context.Background()
	sys := &fakeUSB{state: map[string]string{}, noRead: true, disks: []usbDisk{stick("a", stickID)}}
	a, told := controlAgent(t, t.TempDir(), sys)
	a.setControl(proto.ControlPolicy{USB: proto.USBRead})
	for range 4 {
		a.controlPass(ctx)
	}
	if sys.state["a"] != proto.USBBlock || len(sys.calls) != 2 || len(*told) != 1 {
		t.Fatalf("want it blocked once and left so: %v %v %v", sys.state, sys.calls, *told)
	}
	sys.disks = nil // unplugged: nothing to remember
	a.controlPass(ctx)
	if len(a.control.held) != 0 {
		t.Fatalf("held: %v", a.control.held)
	}
}

func TestControlClosesPrograms(t *testing.T) {
	ctx := context.Background()
	a, told := controlAgent(t, t.TempDir(), &fakeUSB{state: map[string]string{}})
	running := map[int]userProc{10: {pid: 10, name: "steam.exe", names: []string{"steam.exe"}}, 11: {pid: 11, name: "notepad.exe", names: []string{"notepad.exe"}}}
	var killed []int
	a.control.apps = func(seen map[int]string) (out []userProc) {
		for pid := range seen {
			if _, ok := running[pid]; !ok {
				delete(seen, pid)
			}
		}
		for pid, p := range running {
			if seen[pid] == "" {
				seen[pid] = p.name
				out = append(out, p)
			}
		}
		return out
	}
	a.control.kill = func(pid int) error { killed = append(killed, pid); delete(running, pid); return nil }
	a.setControl(proto.ControlPolicy{Apps: []string{"Steam", "explorer.exe"}})
	a.controlPass(ctx)
	if len(killed) != 0 {
		t.Fatalf("what is open when the rule arrives stays open: %v", killed)
	}
	running[12] = userProc{pid: 12, name: "steam.exe", names: []string{"steam.exe"}}
	running[13] = userProc{pid: 13, name: "explorer.exe", names: []string{"explorer.exe"}}
	a.controlPass(ctx)
	if len(killed) != 0 {
		t.Fatalf("and so does what it starts: %v", killed)
	}
	delete(running, 10)
	delete(running, 12)
	a.controlPass(ctx)
	running[20] = userProc{pid: 20, name: "game.exe", names: []string{"game.exe", "Steam.exe", "Steam"}} // renamed
	running[21] = userProc{pid: 21, name: "steam.exe", names: []string{"steam.exe"}}
	a.controlPass(ctx)
	if len(killed) != 2 || len(*told) != 1 || len(a.self.pending) != 1 || a.self.pending[0].Kind != "apps" {
		t.Fatalf("killed %v told %v events %+v", killed, *told, a.self.pending)
	}
	if _, ok := running[13]; !ok {
		t.Fatal("explorer must never be closed")
	}
}

func TestParseUSBInstance(t *testing.T) {
	for in, want := range map[string]string{
		`USB\VID_0781&PID_5581\4C530001230987`:   "0781:5581:4C530001230987",
		`USB\VID_abcd&PID_1234\6&2a3b&0&3`:       "ABCD:1234:",
		`USB\VID_0781&PID_5581&MI_00\7&1&0&0000`: "",
		`USB\ROOT_HUB30\4&1`:                     "",
		`PCI\VEN_8086`:                           "",
	} {
		if got, none := parseUSBInstance(in); got != want || want != "" && none != strings.HasSuffix(want, ":") {
			t.Errorf("%s: %q %v, want %q", in, got, none, want)
		}
	}
	if got := instanceOfInterface(`\\?\usbstor#disk&ven_sandisk&prod_ultra&rev_1.00#4c53&0#{53f56307-b6bf-11d0-94f2-00a0c91efb8b}`); got != `USBSTOR\DISK&VEN_SANDISK&PROD_ULTRA&REV_1.00\4C53&0` {
		t.Error(got)
	}
	if n := driveName(" SanDisk ", "SanDisk  Ultra"); n != "SanDisk Ultra" {
		t.Error(n)
	}
	if n := driveName("Generic", ""); n != "USB drive" && n != "Generic" {
		t.Error(n)
	}
}
