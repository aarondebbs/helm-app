//go:build !windows

package agent

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"time"

	"helm/internal/ws"
)

// The macOS remote screen. `helm-agent helper` runs as the signed-in user (the daemon starts it with launchctl asuser).
// It speaks the same protocol as the Windows helper (consent, screen size, changed tiles, input) and uses HelmIO, a
// small Swift program in the menu-bar app, to grab the screen and inject mouse and keyboard events.

const macIOPath = "/Library/Application Support/Helm/HelmMenu.app/Contents/MacOS/HelmIO"

// macKeys maps KeyboardEvent.code to macOS virtual key codes (ANSI layout).
var macKeys = map[string]int{
	"KeyA": 0, "KeyS": 1, "KeyD": 2, "KeyF": 3, "KeyH": 4, "KeyG": 5, "KeyZ": 6, "KeyX": 7, "KeyC": 8, "KeyV": 9,
	"IntlBackslash": 10, "KeyB": 11, "KeyQ": 12, "KeyW": 13, "KeyE": 14, "KeyR": 15, "KeyY": 16, "KeyT": 17,
	"Digit1": 18, "Digit2": 19, "Digit3": 20, "Digit4": 21, "Digit6": 22, "Digit5": 23, "Equal": 24, "Digit9": 25,
	"Digit7": 26, "Minus": 27, "Digit8": 28, "Digit0": 29, "BracketRight": 30, "KeyO": 31, "KeyU": 32, "BracketLeft": 33,
	"KeyI": 34, "KeyP": 35, "Enter": 36, "KeyL": 37, "KeyJ": 38, "Quote": 39, "KeyK": 40, "Semicolon": 41,
	"Backslash": 42, "Comma": 43, "Slash": 44, "KeyN": 45, "KeyM": 46, "Period": 47, "Tab": 48, "Space": 49,
	"Backquote": 50, "Backspace": 51, "Escape": 53, "MetaRight": 54, "MetaLeft": 55, "ShiftLeft": 56, "CapsLock": 57,
	"AltLeft": 58, "ControlLeft": 59, "ShiftRight": 60, "AltRight": 61, "ControlRight": 62,
	"F5": 96, "F6": 97, "F7": 98, "F3": 99, "F8": 100, "F9": 101, "F11": 103, "F10": 109, "F12": 111, "F4": 118,
	"F2": 120, "F1": 122, "Home": 115, "PageUp": 116, "Delete": 117, "End": 119, "PageDown": 121,
	"ArrowLeft": 123, "ArrowRight": 124, "ArrowDown": 125, "ArrowUp": 126, "NumpadEnter": 76,
	"NumpadDecimal": 65, "NumpadMultiply": 67, "NumpadAdd": 69, "NumpadDivide": 75, "NumpadSubtract": 78,
	"Numpad0": 82, "Numpad1": 83, "Numpad2": 84, "Numpad3": 85, "Numpad4": 86, "Numpad5": 87, "Numpad6": 88,
	"Numpad7": 89, "Numpad8": 91, "Numpad9": 92,
}

// macFlags turns the browser's modifier state into CGEventFlags. Windows-style shortcuts map Ctrl to Control,
// Alt to Option and the Windows key to Command.
func macFlags(m InputMsg, shift bool) uint64 {
	var f uint64
	if shift {
		f |= 0x20000
	}
	if m.Ctrl {
		f |= 0x40000
	}
	if m.Alt {
		f |= 0x80000
	}
	if m.Meta {
		f |= 0x100000
	}
	return f
}

// macFrame is one captured picture, BGRA. pix is nil when nothing changed since the previous one, and is reused for the
// next picture, which HelmIO only sends when it is asked to.
type macFrame struct {
	w, h int
	pix  []byte
}

type macIO struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	mu    sync.Mutex // one command at a time
	frame chan macFrame
	check chan [2]bool
	errs  chan string
}

func startMacIO(ctx context.Context, path string) (*macIO, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("the Helm menu-bar app is not installed on this Mac (open the Helm package on it once)")
	}
	cmd := exec.CommandContext(ctx, path)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	m := &macIO{cmd: cmd, in: in, out: bufio.NewReaderSize(out, 1<<20), frame: make(chan macFrame, 1), check: make(chan [2]bool, 1), errs: make(chan string, 4)}
	go m.read()
	return m, nil
}

func (m *macIO) read() {
	defer close(m.errs)
	var pix []byte
	for {
		t, err := m.out.ReadByte()
		if err != nil {
			return
		}
		switch t {
		case 'F':
			var h [8]byte
			if _, err := io.ReadFull(m.out, h[:]); err != nil {
				return
			}
			w, hh := int(binary.BigEndian.Uint32(h[:4])), int(binary.BigEndian.Uint32(h[4:]))
			if w <= 0 || hh <= 0 || w*hh > 64<<20 {
				return
			}
			if len(pix) != w*hh*4 {
				pix = make([]byte, w*hh*4)
			}
			if _, err := io.ReadFull(m.out, pix); err != nil {
				return
			}
			m.frame <- macFrame{w, hh, pix}
		case 'N':
			m.frame <- macFrame{}
		case 'C':
			var b [2]byte
			if _, err := io.ReadFull(m.out, b[:]); err != nil {
				return
			}
			m.check <- [2]bool{b[0] == 1, b[1] == 1}
		case 'E':
			var h [4]byte
			if _, err := io.ReadFull(m.out, h[:]); err != nil {
				return
			}
			n := int(binary.BigEndian.Uint32(h[:]))
			if n < 0 || n > 4096 {
				return
			}
			b := make([]byte, n)
			if _, err := io.ReadFull(m.out, b); err != nil {
				return
			}
			select {
			case m.errs <- string(b):
			default:
			}
		default:
			return
		}
	}
}

func (m *macIO) send(format string, a ...any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, _ = fmt.Fprintf(m.in, format+"\n", a...)
}

func (m *macIO) stop() {
	_ = m.in.Close()
	if m.cmd.Process != nil {
		_ = m.cmd.Process.Kill()
	}
	_ = m.cmd.Wait()
}

// macConsent asks the person at the Mac. It reports false when they decline or do not answer within a minute.
func macConsent(ctx context.Context, org string) bool {
	who := "Your administrator"
	if org != "" {
		who = org
	}
	script := fmt.Sprintf(`display dialog %q buttons {"Don't allow","Allow"} default button "Don't allow" cancel button "Don't allow" with title "Helm" with icon caution giving up after 60`,
		who+" wants to see and control this screen. Allow it?")
	out, err := exec.CommandContext(ctx, "osascript", "-e", script).Output()
	return err == nil && strings.Contains(string(out), "button returned:Allow") && !strings.Contains(string(out), "gave up:true")
}

// macIdle is how long nobody has touched the mouse or keyboard; 0 when that is unknown.
func macIdle() time.Duration {
	out, err := exec.Command("/usr/sbin/ioreg", "-r", "-d", "1", "-c", "IOHIDSystem", "-k", "HIDIdleTime").Output()
	if err != nil {
		return 0
	}
	return parseMacIdle(string(out))
}

func parseMacIdle(out string) time.Duration {
	_, v, ok := strings.Cut(out, `"HIDIdleTime" = `)
	if !ok {
		return 0
	}
	v, _, _ = strings.Cut(v, "\n")
	n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return time.Duration(n)
}

// macAsk asks the person at the Mac when the consent mode calls for it. unasked is true when the session starts without an
// answer although someone is signed in: nobody has touched the Mac for a while, or the administrator did not wait.
func macAsk(ctx context.Context, c *ws.Conn, mode string, sig helperSignals) (ok, unasked bool) {
	if mode == ConsentUnattended {
		return true, false
	}
	if mode == ConsentPromptIfPresent && macIdle() >= idleAfter {
		return true, true
	}
	_ = sendJSON(c, map[string]any{"t": "asking"})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // takes the question off the screen
	res := make(chan bool, 1)
	go func() { res <- macConsent(ctx, "") }()
	select {
	case ok = <-res:
		return ok, false
	case <-sig.now:
		cancel()
		<-res
		return true, true
	case <-sig.gone:
		cancel()
		<-res
		return false, false
	}
}

func macNotice(text string) {
	_ = exec.Command("osascript", "-e", fmt.Sprintf(`display notification %q with title "Helm"`, text)).Run()
}

func runMacHelper(args []string) int {
	fs := flag.NewFlagSet("helper", flag.ContinueOnError)
	addr := fs.String("addr", "", "service rendezvous address")
	token := fs.String("token", "", "rendezvous token")
	consent := fs.String("consent", ConsentPromptIfPresent, "consent mode")
	viewOnly := fs.Bool("viewonly", false, "view-only session")
	if err := fs.Parse(args); err != nil || *addr == "" || *token == "" {
		return 2
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := http.Header{}
	h.Set("X-Helm-Token", *token)
	c, err := ws.Dial(ctx, "ws://"+*addr+"/helper", ws.DialOptions{Header: h})
	if err != nil {
		return 3
	}
	defer c.Close(ws.CloseNormal, "")
	c.SetReadLimit(1 << 20)
	c.KeepAlive(10 * time.Second)

	sig := readSignals(c)
	ok, unasked := macAsk(ctx, c, *consent, sig)
	if !ok {
		_ = sendJSON(c, map[string]any{"t": "consent", "ok": false, "msg": "the person at the Mac declined or did not answer the request"})
		time.Sleep(300 * time.Millisecond)
		return 0
	}
	io0, err := startMacIO(ctx, macIOPath)
	if err != nil {
		_ = sendJSON(c, map[string]any{"t": "error", "msg": err.Error()})
		time.Sleep(300 * time.Millisecond)
		return 0
	}
	defer io0.stop()
	io0.send("chk")
	select {
	case st := <-io0.check:
		if !st[0] || !st[1] && !*viewOnly {
			if u, ok := activeDesktopUser(); ok { // macOS asks the person at the Mac, and lists Helm in System Settings
				_ = u.inSession(menuApp+"/Contents/MacOS/HelmMenu", "--ask-access").Run()
			}
		}
		if !st[0] {
			_ = sendJSON(c, map[string]any{"t": "error", "msg": "Screen Recording is not allowed for Helm on this Mac. Open System Settings, Privacy & Security, Screen Recording, turn on HelmMenu, then try again."})
			time.Sleep(300 * time.Millisecond)
			return 0
		}
		if !st[1] && !*viewOnly {
			_ = sendJSON(c, map[string]any{"t": "error", "msg": "Accessibility is not allowed for Helm on this Mac, so mouse and keyboard cannot be controlled. Open System Settings, Privacy & Security, Accessibility, turn on HelmMenu, then try again. (View only works without it.)"})
			time.Sleep(300 * time.Millisecond)
			return 0
		}
	case <-time.After(10 * time.Second):
		_ = sendJSON(c, map[string]any{"t": "error", "msg": "The Helm screen tool on this Mac did not answer."})
		return 0
	}
	_ = sendJSON(c, map[string]any{"t": "consent", "ok": true})
	select { // wait for the start signal
	case <-sig.start:
	case <-sig.gone:
		return 0
	}
	if unasked {
		go macNotice("An administrator is connected to this Mac's screen.")
	}

	s := newMacSession(c, io0, *viewOnly)
	defer s.st.Close()
	in := make(chan InputMsg, 256)
	go func() {
		defer cancel()
		for {
			op, d, err := c.ReadMessage()
			if err != nil {
				return
			}
			if op != ws.OpText {
				continue
			}
			var m InputMsg
			if json.Unmarshal(d, &m) == nil {
				select {
				case in <- m:
				default:
				}
			}
		}
	}()
	s.loop(ctx, in)
	return 0
}

type macSession struct {
	c        *ws.Conn
	io       *macIO
	viewOnly bool
	st       *Streamer
	scale    int
	mods     ModTracker // modifier keys held by the viewer (raw scan codes carry no flags)
}

func newMacSession(c *ws.Conn, io *macIO, viewOnly bool) *macSession {
	return &macSession{c: c, io: io, viewOnly: viewOnly, st: NewStreamer(c, 30, 60), scale: 1}
}

func (s *macSession) handle(m InputMsg) {
	switch m.T {
	case "ack":
		s.st.Ack(m.N)
		return
	case "q":
		s.st.Tune(m)
		if m.Scale == 1 || m.Scale == 2 {
			s.scale = m.Scale
		}
		return
	case "refresh":
		s.st.Refresh()
		return
	case "route":
		s.st.Reroute(false)
		return
	case "reset":
		s.st.Reroute(true)
		s.mods.Reset()
		return
	case "mon":
		return // one display for now
	}
	if s.viewOnly {
		return
	}
	switch m.T {
	case "mm":
		s.io.send("mm %.5f %.5f", m.X, m.Y)
	case "md", "mu":
		s.io.send("%s %.5f %.5f %d", m.T, m.X, m.Y, m.B)
	case "wh":
		s.io.send("wh %.1f %.1f", m.DX, m.DY)
	case "kd", "ku":
		if r := []rune(m.Key); len(r) == 1 && r[0] >= 0x20 && r[0] != 0x7f && !m.Ctrl && !m.Meta {
			if m.T == "kd" {
				s.io.send("txt %s", hex.EncodeToString([]byte(string(r))))
			}
			return
		}
		code, ok := macKeys[m.Code]
		if !ok {
			return
		}
		s.io.send("%s %d %d", m.T, code, macFlags(m, false))
	case "ks": // raw scan code from the native viewer
		km, ok := s.mods.KeyMsg(m)
		if !ok {
			return
		}
		if code, ok := macKeys[km.Code]; ok {
			s.io.send("%s %d %d", km.T, code, macFlags(km, s.mods.Shift))
		}
	case "txt":
		if m.Text != "" {
			s.io.send("txt %s", hex.EncodeToString([]byte(m.Text)))
		}
	case "clipset":
		cmd := exec.Command("pbcopy")
		cmd.Stdin = strings.NewReader(m.Text)
		if cmd.Run() != nil {
			_ = sendJSON(s.c, map[string]any{"t": "clip", "ok": false})
		}
	case "clipget":
		out, err := exec.Command("pbpaste").Output()
		_ = sendJSON(s.c, map[string]any{"t": "clip", "ok": err == nil, "s": string(out)})
	}
}

// loop asks HelmIO for pictures and passes input on. Input never waits for a capture: while HelmIO is busy with a
// picture this keeps reading what the viewer sends.
func (s *macSession) loop(ctx context.Context, in <-chan InputMsg) {
	var cur macFrame
	capturing := false
	var asked time.Time
	next, lastPerf := time.Now(), time.Now()
	var grabNs, grabs int64
	timer := time.NewTimer(0)
	defer timer.Stop()
	for ctx.Err() == nil {
		now := time.Now()
		wait := 10 * time.Second // a Mac that wakes its display or changes its resolution can be slow once
		switch {
		case capturing:
			wait -= now.Sub(asked)
			if wait <= 0 {
				_ = sendJSON(s.c, map[string]any{"t": "error", "msg": "The screen could not be captured."})
				return
			}
		case now.Before(next):
			wait = next.Sub(now)
		case !s.st.Ready():
			wait = 15 * time.Millisecond // an acknowledgement normally ends the wait earlier
		default:
			s.io.send("cap %d same", 1920/s.scale)
			capturing, asked = true, now
			next = next.Add(s.st.Interval()) // from the previous deadline, so one slow picture does not lower the rate for good
			if next.Before(now) {
				next = now
			}
			continue
		}
		timer.Reset(wait)
		select {
		case <-ctx.Done():
			return
		case <-s.st.Failed():
			return
		case <-timer.C:
		case m := <-in:
			s.handle(m)
			if isActionInput(m.T) { // show the result of a click or key press straight away, not at the next tick
				if t := time.Now().Add(12 * time.Millisecond); t.Before(next) {
					next = t
				}
			}
		case msg, ok := <-s.io.errs:
			if ok {
				_ = sendJSON(s.c, map[string]any{"t": "error", "msg": msg})
			}
			return
		case f := <-s.io.frame:
			capturing = false
			grabNs, grabs = grabNs+int64(time.Since(asked)), grabs+1
			same := f.pix == nil // HelmIO says nothing changed since its last picture
			if !same {
				cur = f
			}
			if cur.pix == nil {
				continue
			}
			if s.st.Frame(cur.pix, cur.w, cur.h, same) != nil {
				return
			}
			if time.Since(lastPerf) >= time.Second {
				lastPerf = time.Now()
				_ = sendJSON(s.c, s.st.Perf(grabNs/grabs/1e6))
				grabNs, grabs = 0, 0
			}
		}
	}
}

// consoleUID is the user id of whoever is signed in at the Mac, for launchctl asuser.
func consoleUID() (string, error) {
	name := cmdOut("stat", "-f", "%Su", "/dev/console")
	if name == "" || name == "root" {
		return "", fmt.Errorf("nobody is signed in at this Mac, so there is no screen to show")
	}
	u, err := user.Lookup(name)
	if err != nil {
		return "", err
	}
	return u.Uid, nil
}

// launchMacHelper starts the helper inside the signed-in user's session.
func launchMacHelper(ctx context.Context, hl helperLaunch) (func(), error) {
	uid, err := consoleUID()
	if err != nil {
		return nil, err
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	args := []string{"asuser", uid, exe, "helper", "--addr", hl.Addr, "--token", hl.Token, "--consent", hl.Consent}
	if hl.ViewOnly {
		args = append(args, "--viewonly")
	}
	cmd := exec.CommandContext(ctx, "launchctl", args...)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return func() {
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		select {
		case <-done: // it ends by itself when the connection to it closes, and takes a question off the screen first
		case <-time.After(time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	}, nil
}
