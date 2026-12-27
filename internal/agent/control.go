package agent

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

// USB and app control. The plan of this PC can block USB drives, make them read only, and name programs that may not run.
// The rules (a proto.ControlPolicy) arrive from the server and are kept on disk, so they hold without the server too.
//
// Drives are handled one by one, so an approved drive works while others do not, and only drives: keyboards, printers and
// charging are never touched. Nothing is changed for good. A blocked drive works again once the rules allow it, and
// on a PC without the agent after plugging it in again.
//
// Programs are closed as soon as they open. One that is already open when a rule is added stays until it is closed, so
// nobody loses work. Only programs people started are looked at, never what the system runs.

const (
	controlTick   = 2 * time.Second
	controlIdle   = time.Minute      // nothing is blocked: only a new policy matters, and that wakes the loop
	controlRecon  = 30 * time.Second // look at the drives again even when nothing seems to have changed
	controlTellIn = 5 * time.Minute  // the same thing is told and reported once in this time
)

// usbDisk is a USB drive as the system sees it.
type usbDisk struct {
	proto.USBDrive          // State is what the drive can do now; empty while nothing on it is open
	Dev            string   // how the system names it: a device instance (Windows), sda (Linux), disk4 (macOS)
	Parts          []string // what the system needs to find it again
	Instead        bool     // blocked because it could not be made read only
}

// usbSystem is what each operating system has to be able to do.
type usbSystem interface {
	// changed returns something cheap that differs when a drive was plugged in or mounted.
	changed() string
	// list returns the USB drives that can be used now. A drive blocked by block may be missing.
	list(ctx context.Context) ([]usbDisk, error)
	// set makes the drive follow the state: allow, read or block.
	set(ctx context.Context, d usbDisk, state string) error
	// present reports whether a drive that block took away is still plugged in.
	present(d usbDisk) bool
}

type userProc struct {
	pid   int
	name  string   // as shown to people
	names []string // everything the program is known by: file, app bundle, original file name, product
}

type controlEngine struct {
	mu   sync.Mutex // guards pol and rev
	pol  proto.ControlPolicy
	rev  int
	wake chan struct{}

	run    sync.Mutex // one pass at a time; guards the rest
	sys    usbSystem
	apps   func(seen map[int]string) []userProc // programs people started since the last call; keeps seen up to date
	kill   func(pid int) error
	tell   func(title, text string) error
	held   map[string]usbDisk // drives that are blocked or read only because of the rules, by Dev
	seen   map[int]string
	rules  []string       // the program rules of the last pass
	open   map[int]string // programs that were open when their rule was added, with the rule
	told   map[string]time.Time
	last   string
	lastAt time.Time
	retry  bool
}

func newControlEngine() *controlEngine {
	return &controlEngine{wake: make(chan struct{}, 1), sys: newUSBSystem(), apps: newUserApps, kill: killPID, tell: sendUserMessage,
		held: map[string]usbDisk{}, seen: map[int]string{}, open: map[int]string{}, told: map[string]time.Time{}}
}

func killPID(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

func (a *Agent) controlLoad() {
	e := a.control
	if b, err := os.ReadFile(a.selfPath("control.json")); err == nil {
		e.mu.Lock()
		_ = json.Unmarshal(b, &e.pol)
		rules := e.pol.Apps
		e.mu.Unlock()
		e.run.Lock()
		e.rules = rules
		e.run.Unlock()
	}
	if b, err := os.ReadFile(a.selfPath("control-held.json")); err == nil {
		e.run.Lock()
		_ = json.Unmarshal(b, &e.held)
		if e.held == nil {
			e.held = map[string]usbDisk{}
		}
		e.run.Unlock()
	}
}

func (a *Agent) setControl(p proto.ControlPolicy) {
	e := a.control
	e.mu.Lock()
	same := string(mustJSON(p)) == string(mustJSON(e.pol))
	e.pol = p
	if !same {
		e.rev++
	}
	e.mu.Unlock()
	if same {
		return
	}
	a.selfWrite("control.json", p)
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (a *Agent) controlLoop(ctx context.Context) {
	a.controlLoad()
	for {
		wait := controlIdle
		if a.controlPass(ctx) {
			wait = controlTick
		}
		select {
		case <-ctx.Done():
			return
		case <-a.control.wake:
		case <-time.After(wait):
		}
	}
}

// driveState is what the rules say about a drive.
func driveState(p proto.ControlPolicy, d proto.USBDrive, now time.Time) string {
	if p.USB != proto.USBRead && p.USB != proto.USBBlock || d.System || now.Unix() < p.Unlock || inList(p.Drives, d.ID) {
		return proto.USBAllow
	}
	return p.USB
}

// controlPass brings drives and programs in line with the rules. It reports whether it has to keep watching.
func (a *Agent) controlPass(ctx context.Context) (busy bool) {
	e := a.control
	defer func() {
		if r := recover(); r != nil {
			a.log.Printf("usb and app control: panic: %v", r)
			busy = true
		}
	}()
	e.run.Lock()
	defer e.run.Unlock()
	e.mu.Lock()
	p, rev := e.pol, e.rev
	e.mu.Unlock()
	usb := p.USB == proto.USBRead || p.USB == proto.USBBlock
	if usb || len(e.held) > 0 {
		a.controlDrives(ctx, p, rev)
	}
	if len(p.Apps) > 0 {
		a.controlApps(p)
	} else {
		clear(e.seen)
		clear(e.open)
		e.rules = nil
	}
	return usb || len(e.held) > 0 || len(p.Apps) > 0
}

func (a *Agent) controlDrives(ctx context.Context, p proto.ControlPolicy, rev int) {
	e, now := a.control, time.Now()
	key := string(mustJSON([]any{rev, now.Unix() < p.Unlock, e.sys.changed()}))
	if key == e.last && !e.retry && now.Sub(e.lastAt) < controlRecon {
		return
	}
	// Taken before acting: what changes while this runs, or because of it, gets another look.
	e.last, e.lastAt, e.retry = key, now, false
	before := string(mustJSON(e.held))
	fail := func(d usbDisk, what string, err error) {
		e.retry = true
		if e.once("fail " + d.Dev + what) {
			a.emit(proto.SelfEvent{Kind: "usb", Detail: "Could not " + what + " the USB drive " + d.Name + ": " + err.Error(), Drive: d.ID, Name: d.Name})
		}
	}
	for dev, d := range e.held { // State is what was done to the drive: undo it when the rules changed
		if want := driveState(p, d.USBDrive, now); want == d.State || want == proto.USBRead && d.Instead {
			continue
		}
		if e.sys.present(d) {
			if err := e.sys.set(ctx, d, proto.USBAllow); err != nil {
				fail(d, "allow", err)
				continue
			}
			a.log.Printf("usb control: %s is no longer held (%s)", d.Name, d.State)
		}
		delete(e.held, dev)
	}
	disks, err := e.sys.list(ctx)
	if err != nil {
		a.log.Printf("usb control: %v", err)
		e.retry = true
	}
	for _, d := range disks {
		want := driveState(p, d.USBDrive, now)
		if d.State == "" || want == d.State || want == proto.USBAllow { // read only by its own switch is fine
			continue
		}
		// written down first, so that a crash in between does not leave a drive nobody releases
		_, again := e.held[d.Dev]
		d.State = want
		e.held[d.Dev] = d
		a.selfWrite("control-held.json", e.held)
		err := e.sys.set(ctx, d, want)
		if err != nil && want == proto.USBRead { // never leave it writable
			a.log.Printf("usb control: %s could not be made read only, blocking it: %v", d.Name, err)
			want, d.State, d.Instead = proto.USBBlock, proto.USBBlock, true
			e.held[d.Dev] = d
			err = e.sys.set(ctx, d, want)
		}
		if err != nil {
			if !again {
				delete(e.held, d.Dev)
			}
			fail(d, "block", err)
			continue
		}
		if !e.once(want + " " + d.ID) {
			continue
		}
		if d.Instead {
			a.emit(proto.SelfEvent{Kind: "usb", OK: true, Detail: "Blocked the USB drive " + d.Name + ", because it cannot be made read only", Drive: d.ID, Name: d.Name})
			a.controlTell(p, "USB drive blocked", d.Name+" does not open, because it cannot be made read only.")
		} else if want == proto.USBBlock {
			a.emit(proto.SelfEvent{Kind: "usb", OK: true, Detail: "Blocked the USB drive " + d.Name, Drive: d.ID, Name: d.Name})
			a.controlTell(p, "USB drive blocked", d.Name+" does not open, because USB drives are blocked on this computer.")
		} else {
			a.emit(proto.SelfEvent{Kind: "usb", OK: true, Detail: "Made the USB drive " + d.Name + " read only", Drive: d.ID, Name: d.Name})
			a.controlTell(p, "USB drive is read only", "You can open and copy files from "+d.Name+", but not save to it.")
		}
	}
	for dev, d := range e.held { // unplugged
		if !e.sys.present(d) {
			delete(e.held, dev)
		}
	}
	if string(mustJSON(e.held)) != before {
		a.selfWrite("control-held.json", e.held)
	}
}

// once reports whether something was not told in the last minutes, and notes that it is now.
func (e *controlEngine) once(key string) bool {
	now := time.Now()
	for k, t := range e.told {
		if now.Sub(t) > controlTellIn {
			delete(e.told, k)
		}
	}
	if _, ok := e.told[key]; ok {
		return false
	}
	e.told[key] = now
	return true
}

func (a *Agent) controlTell(p proto.ControlPolicy, title, text string) {
	if p.Contact != "" {
		text += "\n\nNeed it? " + p.Contact
	} else {
		text += "\n\nNeed it? Ask whoever looks after this computer."
	}
	if err := a.control.tell(title, text); err != nil {
		a.log.Printf("usb and app control: the person at the PC was not told: %v", err)
	}
}

// blockedApp returns the rule that names the program, or "".
func blockedApp(rules []string, p userProc) string {
	for _, n := range append([]string{p.name}, p.names...) {
		if proto.NeverBlock(n) {
			return ""
		}
	}
	for _, r := range rules {
		k := proto.AppKey(r)
		if k == "" || proto.NeverBlock(r) {
			continue
		}
		for _, n := range p.names {
			if proto.AppKey(n) == k {
				return r
			}
		}
	}
	return ""
}

func (a *Agent) controlApps(p proto.ControlPolicy) {
	e := a.control
	added := []string{}
	for _, r := range p.Apps {
		if !inList(e.rules, r) {
			added = append(added, r)
		}
	}
	e.rules = append([]string{}, p.Apps...)
	if len(added) > 0 {
		clear(e.seen) // look at everything that is running once more
	}
	started := e.apps(e.seen)
	for pid, r := range e.open {
		if _, alive := e.seen[pid]; !alive || !inList(p.Apps, r) {
			delete(e.open, pid)
		}
	}
	for _, pr := range started {
		if r := blockedApp(added, pr); r != "" {
			e.open[pr.pid] = r
		}
	}
	stays := map[string]bool{}
	for _, r := range e.open {
		stays[r] = true // and so may what it starts, such as the tabs of a browser
	}
	for _, pr := range started {
		rule := blockedApp(p.Apps, pr)
		if rule == "" || stays[rule] || pr.pid <= 1 || pr.pid == os.Getpid() {
			continue
		}
		if err := e.kill(pr.pid); err != nil {
			delete(e.seen, pr.pid) // try again; it may also just be gone
			if e.once("fail app " + proto.AppKey(rule)) {
				a.log.Printf("app control: %s: %v", pr.name, err)
			}
			continue
		}
		if e.once("app " + proto.AppKey(rule)) {
			detail := "Closed " + rule
			if !strings.EqualFold(proto.AppKey(pr.name), proto.AppKey(rule)) {
				detail += ", running as " + pr.name
			}
			a.emit(proto.SelfEvent{Kind: "apps", OK: true, Detail: detail})
			a.controlTell(p, "Program blocked", rule+" is not allowed on this computer, so it was closed.")
		}
	}
}

// controlRelease lifts everything, before Helm is removed from this PC.
func (a *Agent) controlRelease(ctx context.Context) {
	a.setControl(proto.ControlPolicy{})
	a.controlPass(ctx)
}

// cmdUSBList shows the USB drives of this PC, including the ones that are blocked.
func (a *Agent) cmdUSBList(ctx context.Context, c *cmdCtx) (any, error) {
	e := a.control
	e.run.Lock()
	defer e.run.Unlock()
	disks, err := e.sys.list(ctx)
	if err != nil {
		return nil, err
	}
	out, have := []proto.USBDrive{}, map[string]bool{}
	for _, d := range disks {
		have[d.Dev] = true
		if d.State == "" {
			if d.State = proto.USBAllow; e.held[d.Dev].State != "" {
				d.State = e.held[d.Dev].State
			}
		}
		out = append(out, d.USBDrive)
	}
	for dev, d := range e.held {
		if !have[dev] && e.sys.present(d) {
			d.State = proto.USBBlock
			out = append(out, d.USBDrive)
		}
	}
	return map[string]any{"drives": out}, nil
}
