//go:build windows

// Helm Viewer: the native remote-screen client for administrators. The console opens it with a helm:// link that holds a
// one-time ticket; it connects to the PC through the Helm server, draws the screen, and sends mouse and keyboard input
// (including Windows key and Alt+Tab, which a browser cannot capture).
package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"helm/internal/viewer"
)

var version = "dev"

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	pRegisterClass  = user32.NewProc("RegisterClassExW")
	pCreateWindow   = user32.NewProc("CreateWindowExW")
	pDefProc        = user32.NewProc("DefWindowProcW")
	pGetMessage     = user32.NewProc("GetMessageW")
	pDispatch       = user32.NewProc("DispatchMessageW")
	pPostMessage    = user32.NewProc("PostMessageW")
	pPostQuit       = user32.NewProc("PostQuitMessage")
	pShowWindow     = user32.NewProc("ShowWindow")
	pDestroyWindow  = user32.NewProc("DestroyWindow")
	pBeginPaint     = user32.NewProc("BeginPaint")
	pEndPaint       = user32.NewProc("EndPaint")
	pFillRect       = user32.NewProc("FillRect")
	pDrawText       = user32.NewProc("DrawTextW")
	pGetClient      = user32.NewProc("GetClientRect")
	pGetWinRect     = user32.NewProc("GetWindowRect")
	pInvalidate     = user32.NewProc("InvalidateRect")
	pSetCapture     = user32.NewProc("SetCapture")
	pReleaseCapture = user32.NewProc("ReleaseCapture")
	pLoadCursor     = user32.NewProc("LoadCursorW")
	pSetText        = user32.NewProc("SetWindowTextW")
	pSetDPIAware    = user32.NewProc("SetProcessDPIAware")
	pGetKeyState    = user32.NewProc("GetKeyState")
	pGetAsyncKey    = user32.NewProc("GetAsyncKeyState")
	pGetFG          = user32.NewProc("GetForegroundWindow")
	pSetHook        = user32.NewProc("SetWindowsHookExW")
	pUnhook         = user32.NewProc("UnhookWindowsHookEx")
	pNextHook       = user32.NewProc("CallNextHookEx")
	pCreateMenu     = user32.NewProc("CreateMenu")
	pCreatePopup    = user32.NewProc("CreatePopupMenu")
	pAppendMenu     = user32.NewProc("AppendMenuW")
	pSetMenu        = user32.NewProc("SetMenu")
	pDeleteMenu     = user32.NewProc("DeleteMenu")
	pCheckItem      = user32.NewProc("CheckMenuItem")
	pCheckRadio     = user32.NewProc("CheckMenuRadioItem")
	pEnableItem     = user32.NewProc("EnableMenuItem")
	pDrawMenuBar    = user32.NewProc("DrawMenuBar")
	pGetLongPtr     = user32.NewProc("GetWindowLongPtrW")
	pSetLongPtr     = user32.NewProc("SetWindowLongPtrW")
	pSetWindowPos   = user32.NewProc("SetWindowPos")
	pMonFromWindow  = user32.NewProc("MonitorFromWindow")
	pGetMonInfo     = user32.NewProc("GetMonitorInfoW")
	pMessageBox     = user32.NewProc("MessageBoxW")
	pOpenClip       = user32.NewProc("OpenClipboard")
	pCloseClip      = user32.NewProc("CloseClipboard")
	pEmptyClip      = user32.NewProc("EmptyClipboard")
	pGetClipData    = user32.NewProc("GetClipboardData")
	pSetClipData    = user32.NewProc("SetClipboardData")
	pGetSysMetrics  = user32.NewProc("GetSystemMetrics")
	pAdjustRect     = user32.NewProc("AdjustWindowRectEx")
	pSetFocus       = user32.NewProc("SetFocus")
	pSetCursor      = user32.NewProc("SetCursor")

	pStretchDIBits = gdi32.NewProc("StretchDIBits")
	pSetStretch    = gdi32.NewProc("SetStretchBltMode")
	pStock         = gdi32.NewProc("GetStockObject")
	pSetBkMode     = gdi32.NewProc("SetBkMode")
	pSetTextColor  = gdi32.NewProc("SetTextColor")
	pCreateBrush   = gdi32.NewProc("CreateSolidBrush")
	pDeleteObject  = gdi32.NewProc("DeleteObject")

	pModule      = kernel32.NewProc("GetModuleHandleW")
	pGlobalAlloc = kernel32.NewProc("GlobalAlloc")
	pGlobalLock  = kernel32.NewProc("GlobalLock")
	pGlobalUnlk  = kernel32.NewProc("GlobalUnlock")
)

const (
	wmDestroy     = 0x0002
	wmSize        = 0x0005
	wmSetFocus    = 0x0007
	wmKillFocus   = 0x0008
	wmPaint       = 0x000F
	wmClose       = 0x0010
	wmEraseBkgnd  = 0x0014
	wmSetCursor   = 0x0020
	wmKeyDown     = 0x0100
	wmKeyUp       = 0x0101
	wmSysKeyDown  = 0x0104
	wmSysKeyUp    = 0x0105
	wmCommand     = 0x0111
	wmMouseMove   = 0x0200
	wmLDown       = 0x0201
	wmLUp         = 0x0202
	wmRDown       = 0x0204
	wmRUp         = 0x0205
	wmMDown       = 0x0207
	wmMUp         = 0x0208
	wmMouseWheel  = 0x020A
	wmMouseHWheel = 0x020E
	wmCaptureLost = 0x0215
	wmApp         = 0x8000

	msgFrame    = wmApp + 1
	msgTitle    = wmApp + 2
	msgClip     = wmApp + 3
	msgMonitors = wmApp + 4
	msgStatus   = wmApp + 5
	msgResized  = wmApp + 6

	wsOverlapped = 0x00CF0000
	wsVisible    = 0x10000000
	swShow       = 5

	idCAD     = 101
	idSendClp = 102
	idGetClp  = 103
	idRefresh = 104
	idClose   = 105
	idFull    = 201
	idFit     = 202
	idQLow    = 301
	idQMed    = 302
	idQHigh   = 303
	idF15     = 311
	idF30     = 312
	idF60     = 313
	idHalf    = 321
	idMon0    = 400
)

type point struct{ X, Y int32 }
type rect struct{ L, T, R, B int32 }
type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}
type wndClass struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}
type paintStruct struct {
	Hdc     uintptr
	Erase   int32
	Paint   rect
	Restore int32
	IncUpd  int32
	Rsvd    [32]byte
}
type bmiHeader struct {
	Size          uint32
	Width, Height int32
	Planes, Bits  uint16
	Compression   uint32
	SizeImage     uint32
	XPels, YPels  int32
	ClrUsed       uint32
	ClrImportant  uint32
}
type monitorInfo struct {
	Size    uint32
	Monitor rect
	Work    rect
	Flags   uint32
}
type kbdHook struct {
	VK, Scan, Flags, Time uint32
	Extra                 uintptr
}

// ptrOf turns an address the system handed us into a pointer without tripping go vet.
func ptrOf(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// ---- state (all of it touched only on the window's thread, except where noted) ----

var (
	hwnd       uintptr
	hMenu      uintptr
	hMonSub    uintptr
	hook       uintptr
	sess       *viewer.Session
	link       viewer.Link
	connected  atomic.Bool
	statusText atomic.Value // string: shown in the window until the first frame
	statusBad  atomic.Bool
	titleStats atomic.Value // string
	frameQueue atomic.Bool  // a repaint is already queued

	fullscreen  bool
	savedRect   rect
	fit         = true
	quality     = 60
	fpsCap      = 60
	half        bool
	held        = map[int]bool{} // scan | ext<<8 of keys currently down on the PC
	lastMove    time.Time
	monitors    []viewer.Monitor
	monCur      int
	pendingClip struct {
		sync.Mutex
		text string
	}
	pendingMon struct {
		sync.Mutex
		list []viewer.Monitor
		cur  int
	}
	remoteW, remoteH int
)

func main() {
	pSetDPIAware.Call()
	exe, _ := os.Executable()
	if !installedCopy(exe) {
		registerProtocol(exe) // a copy run from anywhere else registers itself for this user
	}

	if len(os.Args) < 2 || !strings.HasPrefix(strings.ToLower(os.Args[1]), "helm:") {
		box("Helm Viewer is ready.\n\nOpen a PC in the Helm console, go to its Remote screen tab and choose “Open in Helm Viewer”.", "Helm Viewer", 0x40)
		return
	}
	l, err := viewer.ParseLink(os.Args[1])
	if err != nil {
		box("This link cannot be opened: "+err.Error(), "Helm Viewer", 0x10)
		return
	}
	link = l
	runtime.LockOSThread()
	statusText.Store("Connecting to the PC…")
	titleStats.Store("")
	if err := createWindow(); err != nil {
		box("Could not open the window: "+err.Error(), "Helm Viewer", 0x10)
		return
	}
	go connect()
	var m msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pDispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
	if hook != 0 {
		pUnhook.Call(hook)
	}
}

// installedCopy reports whether the program runs from Program Files, where the installer owns the helm:// registration
// (and removes it again on uninstall).
func installedCopy(exe string) bool {
	low := strings.ToLower(exe)
	for _, v := range []string{"ProgramFiles", "ProgramW6432"} {
		if p := strings.ToLower(os.Getenv(v)); p != "" && strings.HasPrefix(low, p+`\`) {
			return true
		}
	}
	return false
}

func box(text, title string, flags uintptr) {
	pMessageBox.Call(0, uintptr(unsafe.Pointer(u16(text))), uintptr(unsafe.Pointer(u16(title))), flags)
}

// registerProtocol makes helm:// links open this program for the current user. It runs every start, so it repairs itself
// if the program is moved or updated.
func registerProtocol(exe string) {
	run := func(args ...string) {
		c := exec.Command("reg", append([]string{"add"}, args...)...)
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
		_ = c.Run()
	}
	const k = `HKCU\Software\Classes\helm`
	run(k, "/ve", "/d", "URL:Helm Viewer", "/f")
	run(k, "/v", "URL Protocol", "/d", "", "/f")
	run(k+`\shell\open\command`, "/ve", "/d", `"`+exe+`" "%1"`, "/f")
}

// connect runs on its own goroutine: it dials, then reads until the session ends.
func connect() {
	s, err := viewer.Dial(context.Background(), link.WSURL(), viewer.Events{
		Resized: func(w, h int) {
			remoteW, remoteH = w, h
			pPostMessage.Call(hwnd, msgResized, uintptr(w), uintptr(h))
		},
		Dirty: func() {
			if frameQueue.CompareAndSwap(false, true) {
				pPostMessage.Call(hwnd, msgFrame, 0, 0)
			}
		},
		Status: func(m string, bad bool) {
			statusText.Store(m)
			statusBad.Store(bad)
			pPostMessage.Call(hwnd, msgStatus, 0, 0)
		},
		Monitors: func(list []viewer.Monitor, cur int) {
			pendingMon.Lock()
			pendingMon.list, pendingMon.cur = list, cur
			pendingMon.Unlock()
			pPostMessage.Call(hwnd, msgMonitors, 0, 0)
		},
		Clip: func(text string, ok bool) {
			if !ok {
				notice("Could not read the PC's clipboard")
				return
			}
			pendingClip.Lock()
			pendingClip.text = text
			pendingClip.Unlock()
			pPostMessage.Call(hwnd, msgClip, 0, 0)
		},
		Stats: func(st viewer.Stats) {
			line := route(st.Direct) + fmt.Sprintf("%.0f fps · %.0f KB/s · capture %.0f ms · encode %.0f ms · decode %.0f ms · link %d ms · window %d · target %d", st.FPS, st.KBps, st.Grab, st.Enc, st.Dec, st.Net, st.Win, st.Target)
			if st.Cap > 0 {
				line += fmt.Sprintf(" · carries %d KB/s", st.Cap)
			}
			titleStats.Store(line)
			logStats(line)
			pPostMessage.Call(hwnd, msgTitle, 0, 0)
		},
	})
	if err != nil {
		statusText.Store(err.Error())
		statusBad.Store(true)
		pPostMessage.Call(hwnd, msgStatus, 0, 0)
		return
	}
	sess = s
	connected.Store(true)
	s.Tune(quality, fpsCap, 1)
	err = s.Run()
	connected.Store(false)
	reason := "The session ended."
	if err != nil {
		reason = "Disconnected: " + err.Error()
	}
	statusText.Store(reason)
	statusBad.Store(true)
	pPostMessage.Call(hwnd, msgStatus, 0, 0)
}

// ---- window ----

func createWindow() error {
	inst, _, _ := pModule.Call(0)
	cur, _, _ := pLoadCursor.Call(0, 32512) // IDC_ARROW
	black, _, _ := pStock.Call(4)
	cb := syscall.NewCallback(wndProc)
	wc := wndClass{Size: uint32(unsafe.Sizeof(wndClass{})), WndProc: cb, Instance: inst, Cursor: cur, Background: black, ClassName: u16("HelmViewerWindow")}
	if r, _, e := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return e
	}
	hMenu = buildMenu()
	w, h := 1280, 720
	if sw, _, _ := pGetSysMetrics.Call(0); sw > 0 && int(sw) < w+80 {
		w = int(sw) - 80
		h = w * 9 / 16
	}
	r := rect{0, 0, int32(w), int32(h)}
	pAdjustRect.Call(uintptr(unsafe.Pointer(&r)), wsOverlapped, 1, 0)
	title := "Helm Viewer"
	if link.Name != "" {
		title = link.Name + " — Helm Viewer"
	}
	h2, _, e := pCreateWindow.Call(0, uintptr(unsafe.Pointer(u16("HelmViewerWindow"))), uintptr(unsafe.Pointer(u16(title))),
		wsOverlapped|wsVisible, 0x80000000, 0x80000000, uintptr(r.R-r.L), uintptr(r.B-r.T), 0, hMenu, inst, 0)
	if h2 == 0 {
		return e
	}
	hwnd = h2
	pShowWindow.Call(hwnd, swShow)
	installHook()
	return nil
}

func buildMenu() uintptr {
	bar, _, _ := pCreateMenu.Call()
	add := func(m uintptr, flags, id uintptr, text string) {
		pAppendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(u16(text))))
	}
	sub := func() uintptr { m, _, _ := pCreatePopup.Call(); return m }

	s := sub()
	add(s, 0, idCAD, "Send Ctrl+Alt+Del")
	add(s, 0, idSendClp, "Send my clipboard to the PC")
	add(s, 0, idGetClp, "Copy the PC's clipboard to mine")
	add(s, 0, idRefresh, "Redraw the picture")
	add(s, 0x800, 0, "")
	add(s, 0, idClose, "Disconnect")
	add(bar, 0x10, s, "Session")

	v := sub()
	add(v, 0, idFull, "Full screen\tCtrl+Alt+Break")
	add(v, 0x8, idFit, "Fit to window")
	hMonSub = sub()
	add(hMonSub, 0x2, 0, "One display")
	add(v, 0x10, hMonSub, "Display")
	add(bar, 0x10, v, "View")

	q := sub()
	add(q, 0, idQLow, "Lower quality, faster")
	add(q, 0, idQMed, "Balanced")
	add(q, 0, idQHigh, "Sharper")
	add(q, 0x800, 0, "")
	add(q, 0, idF15, "15 frames per second")
	add(q, 0, idF30, "30 frames per second")
	add(q, 0, idF60, "Up to 60 frames per second")
	add(q, 0x800, 0, "")
	add(q, 0, idHalf, "Half size (much less data)")
	pCheckRadio.Call(q, idQLow, idQHigh, idQMed, 0)
	pCheckRadio.Call(q, idF15, idF60, idF60, 0)
	add(bar, 0x10, q, "Quality")
	qualityMenu = q
	return bar
}

var qualityMenu uintptr

func installHook() {
	cb := syscall.NewCallback(func(code, wp, lp uintptr) uintptr {
		if int32(code) >= 0 && connected.Load() {
			if fg, _, _ := pGetFG.Call(); fg == hwnd {
				k := (*kbdHook)(ptrOf(lp))
				alt := k.Flags&0x20 != 0
				ctrl := func() bool { r, _, _ := pGetAsyncKey.Call(0x11); return r&0x8000 != 0 }
				swallow := false
				switch k.VK {
				case 0x5B, 0x5C: // Windows keys
					swallow = true
				case 0x09: // Tab
					swallow = alt
				case 0x1B: // Esc
					swallow = alt || ctrl()
				}
				if swallow && k.Flags&0x10 == 0 { // 0x10: injected by another program, leave alone
					sendScan(int(k.Scan), k.Flags&1 != 0, k.Flags&0x80 != 0)
					return 1
				}
			}
		}
		r, _, _ := pNextHook.Call(0, code, wp, lp)
		return r
	})
	inst, _, _ := pModule.Call(0)
	hook, _, _ = pSetHook.Call(13, cb, inst, 0)
}

func sendScan(scan int, ext, up bool) {
	if sess == nil || scan == 0 {
		return
	}
	k := scan
	if ext {
		k |= 0x100
	}
	if up {
		delete(held, k)
	} else {
		held[k] = true
	}
	sess.Key(scan, ext, up)
}

func releaseAll() {
	for k := range held {
		if sess != nil {
			sess.Key(k&0xFF, k&0x100 != 0, true)
		}
	}
	held = map[int]bool{}
}

// notice shows a short message in the title bar until the next statistics update.
func notice(m string) {
	titleStats.Store(m)
	pPostMessage.Call(hwnd, msgTitle, 0, 0)
}

func loword(v uintptr) int { return int(v & 0xFFFF) }
func sx(v uintptr) int     { return int(int16(v & 0xFFFF)) }
func sy(v uintptr) int     { return int(int16((v >> 16) & 0xFFFF)) }

func clientSize() (int, int) {
	var r rect
	pGetClient.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return int(r.R), int(r.B)
}

// imageRect is where the PC's picture sits inside the window.
func imageRect() (x, y, w, h int) {
	cw, ch := clientSize()
	fw, fh := 0, 0
	if sess != nil {
		fw, fh = sess.Size()
	}
	if fw == 0 || fh == 0 {
		return 0, 0, cw, ch
	}
	if !fit {
		return 0, 0, fw, fh
	}
	sc := float64(cw) / float64(fw)
	if s2 := float64(ch) / float64(fh); s2 < sc {
		sc = s2
	}
	w, h = int(float64(fw)*sc), int(float64(fh)*sc)
	return (cw - w) / 2, (ch - h) / 2, w, h
}

func frac(lp uintptr) (float64, float64) {
	x, y, w, h := imageRect()
	if w == 0 || h == 0 {
		return 0, 0
	}
	fx, fy := float64(sx(lp)-x)/float64(w), float64(sy(lp)-y)/float64(h)
	return clamp(fx), clamp(fy)
}

func clamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func wndProc(h, m, wp, lp uintptr) uintptr {
	switch m {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		paint(h)
		return 0
	case msgFrame:
		frameQueue.Store(false)
		pInvalidate.Call(h, 0, 0)
		return 0
	case msgResized:
		pInvalidate.Call(h, 0, 0)
		return 0
	case msgStatus:
		pInvalidate.Call(h, 0, 0)
		return 0
	case msgTitle:
		s, _ := titleStats.Load().(string)
		t := "Helm Viewer"
		if link.Name != "" {
			t = link.Name + " — Helm Viewer"
		}
		if s != "" {
			t += " — " + s
		}
		pSetText.Call(h, uintptr(unsafe.Pointer(u16(t))))
		return 0
	case msgMonitors:
		pendingMon.Lock()
		monitors, monCur = pendingMon.list, pendingMon.cur
		pendingMon.Unlock()
		rebuildMonitors()
		return 0
	case msgClip:
		pendingClip.Lock()
		t := pendingClip.text
		pendingClip.Unlock()
		if setClipboard(t) {
			notice("The PC's clipboard is now on yours")
		} else {
			notice("Could not copy to your clipboard")
		}
		return 0
	case wmSetCursor:
		if loword(lp) == 1 { // client area
			cur, _, _ := pLoadCursor.Call(0, 32512)
			pSetCursor.Call(cur)
			return 1
		}
	case wmMouseMove:
		if sess != nil && connected.Load() && time.Since(lastMove) > 8*time.Millisecond {
			lastMove = time.Now()
			x, y := frac(lp)
			sess.Move(x, y)
		}
		return 0
	case wmLDown, wmMDown, wmRDown:
		pSetCapture.Call(h)
		pSetFocus.Call(h)
		mouseButton(m, lp, true)
		return 0
	case wmLUp, wmMUp, wmRUp:
		pReleaseCapture.Call()
		mouseButton(m, lp, false)
		return 0
	case wmMouseWheel:
		if sess != nil {
			d := float64(int16(wp>>16)) / 120 * 100
			sess.Wheel(0, -d)
		}
		return 0
	case wmMouseHWheel:
		if sess != nil {
			d := float64(int16(wp>>16)) / 120 * 100
			sess.Wheel(d, 0)
		}
		return 0
	case wmKeyDown, wmSysKeyDown, wmKeyUp, wmSysKeyUp:
		up := m == wmKeyUp || m == wmSysKeyUp
		if !up && (wp == 0x03 || wp == 0x13) && keyDown(0x11) && keyDown(0x12) { // Ctrl+Alt+Break
			toggleFullscreen()
			return 0
		}
		if connected.Load() {
			scan := int((lp >> 16) & 0xFF)
			ext := lp&(1<<24) != 0
			sendScan(scan, ext, up)
		}
		return 0 // never let Windows act on it (Alt would open the menu, F10 too)
	case wmKillFocus, wmCaptureLost:
		if m == wmKillFocus {
			releaseAll()
		}
		return 0
	case wmCommand:
		command(loword(wp))
		return 0
	case wmSize:
		pInvalidate.Call(h, 0, 0)
		return 0
	case wmClose:
		releaseAll()
		if sess != nil {
			sess.Close()
		}
		pDestroyWindow.Call(h)
		return 0
	case wmDestroy:
		pPostQuit.Call(0)
		return 0
	}
	r, _, _ := pDefProc.Call(h, m, wp, lp)
	return r
}

func keyDown(vk uintptr) bool { r, _, _ := pGetKeyState.Call(vk); return r&0x8000 != 0 }

func mouseButton(m uintptr, lp uintptr, down bool) {
	if sess == nil || !connected.Load() {
		return
	}
	b := 0
	switch m {
	case wmMDown, wmMUp:
		b = 1
	case wmRDown, wmRUp:
		b = 2
	}
	x, y := frac(lp)
	sess.Button(b, down, x, y)
}

func command(id int) {
	switch {
	case id == idCAD:
		if sess != nil {
			sess.CtrlAltDel()
		}
	case id == idSendClp:
		if t, ok := getClipboard(); ok && sess != nil {
			if len(t) > 262144 {
				t = t[:262144]
			}
			sess.ClipSet(t)
			notice("Your clipboard was sent. Paste it on the PC")
		}
	case id == idGetClp:
		if sess != nil {
			sess.ClipGet()
		}
	case id == idRefresh:
		if sess != nil {
			sess.Refresh()
		}
	case id == idClose:
		pPostMessage.Call(hwnd, wmClose, 0, 0)
	case id == idFull:
		toggleFullscreen()
	case id == idFit:
		fit = !fit
		f := uintptr(0)
		if fit {
			f = 0x8
		}
		pCheckItem.Call(hMenu, idFit, f)
		pInvalidate.Call(hwnd, 0, 1)
	case id >= idQLow && id <= idQHigh:
		quality = map[int]int{idQLow: 40, idQMed: 60, idQHigh: 80}[id]
		pCheckRadio.Call(qualityMenu, idQLow, idQHigh, uintptr(id), 0)
		tune()
	case id >= idF15 && id <= idF60:
		fpsCap = map[int]int{idF15: 15, idF30: 30, idF60: 60}[id]
		pCheckRadio.Call(qualityMenu, idF15, idF60, uintptr(id), 0)
		tune()
	case id == idHalf:
		half = !half
		f := uintptr(0)
		if half {
			f = 0x8
		}
		pCheckItem.Call(qualityMenu, idHalf, f)
		tune()
	case id >= idMon0 && id < idMon0+16:
		if sess != nil {
			sess.SelectMonitor(id - idMon0)
		}
	}
}

func tune() {
	if sess == nil {
		return
	}
	sc := 1
	if half {
		sc = 2
	}
	sess.Tune(quality, fpsCap, sc)
}

func rebuildMonitors() {
	for {
		r, _, _ := pDeleteMenu.Call(hMonSub, 0, 0x400)
		if r == 0 {
			break
		}
	}
	if len(monitors) < 2 {
		pAppendMenu.Call(hMonSub, 0x2, 0, uintptr(unsafe.Pointer(u16("One display"))))
	}
	for i, mo := range monitors {
		if len(monitors) < 2 {
			break
		}
		label := fmt.Sprintf("Display %d  (%d×%d)", i+1, mo.W, mo.H)
		if mo.Primary {
			label = fmt.Sprintf("Display %d, main  (%d×%d)", i+1, mo.W, mo.H)
		}
		pAppendMenu.Call(hMonSub, 0, uintptr(idMon0+i), uintptr(unsafe.Pointer(u16(label))))
	}
	if len(monitors) >= 2 {
		pCheckRadio.Call(hMonSub, uintptr(idMon0), uintptr(idMon0+len(monitors)-1), uintptr(idMon0+monCur), 0)
	}
	if !fullscreen {
		pDrawMenuBar.Call(hwnd)
	}
}

func toggleFullscreen() {
	const gwlStyle = ^uintptr(15) // -16
	if !fullscreen {
		pGetWinRect.Call(hwnd, uintptr(unsafe.Pointer(&savedRect)))
		mon, _, _ := pMonFromWindow.Call(hwnd, 2)
		mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		pGetMonInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		pSetLongPtr.Call(hwnd, gwlStyle, wsVisible)
		pSetMenu.Call(hwnd, 0)
		pSetWindowPos.Call(hwnd, 0, uintptr(mi.Monitor.L), uintptr(mi.Monitor.T), uintptr(mi.Monitor.R-mi.Monitor.L), uintptr(mi.Monitor.B-mi.Monitor.T), 0x20|0x200|0x40)
		fullscreen = true
		return
	}
	pSetLongPtr.Call(hwnd, gwlStyle, wsOverlapped|wsVisible)
	pSetMenu.Call(hwnd, hMenu)
	pSetWindowPos.Call(hwnd, 0, uintptr(savedRect.L), uintptr(savedRect.T), uintptr(savedRect.R-savedRect.L), uintptr(savedRect.B-savedRect.T), 0x20|0x200|0x40)
	fullscreen = false
}

// ---- drawing ----

func paint(h uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
	cw, ch := clientSize()
	black, _, _ := pStock.Call(4)
	whole := rect{0, 0, int32(cw), int32(ch)}

	fw, fh := 0, 0
	if sess != nil {
		fw, fh = sess.Size()
	}
	drawn := false
	if fw > 0 && fh > 0 {
		x, y, w, hh := imageRect()
		if w > 0 && hh > 0 {
			// the bars around the picture
			bar := func(r rect) {
				if r.R > r.L && r.B > r.T {
					pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), black)
				}
			}
			bar(rect{0, 0, int32(cw), int32(y)})
			bar(rect{0, int32(y + hh), int32(cw), int32(ch)})
			bar(rect{0, int32(y), int32(x), int32(y + hh)})
			bar(rect{int32(x + w), int32(y), int32(cw), int32(y + hh)})
			mode := uintptr(3) // COLORONCOLOR
			if w < fw {
				mode = 4 // HALFTONE when shrinking
			}
			pSetStretch.Call(hdc, mode)
			hdr := bmiHeader{Size: 40, Width: int32(fw), Height: -int32(fh), Planes: 1, Bits: 32}
			sess.WithPixels(func(pix []byte, pw, ph int) {
				if pw == fw && ph == fh && len(pix) >= fw*fh*4 {
					pStretchDIBits.Call(hdc, uintptr(x), uintptr(y), uintptr(w), uintptr(hh), 0, 0, uintptr(fw), uintptr(fh),
						uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&hdr)), 0, 0x00CC0020)
					drawn = true
				}
			})
		}
	}
	if !drawn {
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&whole)), black)
	}
	if st, _ := statusText.Load().(string); st != "" && (!drawn || statusBad.Load()) {
		pSetBkMode.Call(hdc, 1)
		col := uintptr(0xD0D0D0)
		if statusBad.Load() {
			col = 0x7070FF // light red (BGR)
		}
		pSetTextColor.Call(hdc, col)
		r := whole
		if drawn {
			r.T = int32(ch - 40)
		}
		// DT_CENTER | DT_VCENTER | DT_WORDBREAK without DT_SINGLELINE needs the box as tall as the text; centre in two steps
		r.L, r.R = int32(cw/10), int32(cw-cw/10)
		if !drawn {
			r.T, r.B = int32(ch/2-60), int32(ch/2+60)
		}
		pDrawText.Call(hdc, uintptr(unsafe.Pointer(u16(st))), ^uintptr(0), uintptr(unsafe.Pointer(&r)), 0x1|0x10) // DT_CENTER | DT_WORDBREAK
	}
}

// ---- clipboard ----

func getClipboard() (string, bool) {
	if r, _, _ := pOpenClip.Call(hwnd); r == 0 {
		return "", false
	}
	defer pCloseClip.Call()
	hm, _, _ := pGetClipData.Call(13) // CF_UNICODETEXT
	if hm == 0 {
		return "", false
	}
	p, _, _ := pGlobalLock.Call(hm)
	if p == 0 {
		return "", false
	}
	defer pGlobalUnlk.Call(hm)
	var u []uint16
	for i := uintptr(0); i < 1<<20; i++ {
		c := *(*uint16)(ptrOf(p + i*2))
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	return string(utf16.Decode(u)), true
}

func setClipboard(t string) bool {
	u := utf16.Encode([]rune(t))
	u = append(u, 0)
	hm, _, _ := pGlobalAlloc.Call(0x2, uintptr(len(u)*2)) // GMEM_MOVEABLE
	if hm == 0 {
		return false
	}
	p, _, _ := pGlobalLock.Call(hm)
	if p == 0 {
		return false
	}
	for i, c := range u {
		*(*uint16)(ptrOf(p + uintptr(i)*2)) = c
	}
	pGlobalUnlk.Call(hm)
	if r, _, _ := pOpenClip.Call(hwnd); r == 0 {
		return false
	}
	defer pCloseClip.Call()
	pEmptyClip.Call()
	r, _, _ := pSetClipData.Call(13, hm)
	return r != 0
}

// logStats appends the live numbers to helm-viewer-stats.log in the temporary folder, so a slow session can be looked at
// afterwards. The file starts over when it passes 1 MB.
var statsLog struct {
	sync.Mutex
	f *os.File
}

func logStats(line string) {
	statsLog.Lock()
	defer statsLog.Unlock()
	if statsLog.f == nil {
		p := filepath.Join(os.TempDir(), "helm-viewer-stats.log")
		if fi, err := os.Stat(p); err == nil && fi.Size() > 1<<20 {
			_ = os.Remove(p)
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		statsLog.f = f
	}
	_, _ = fmt.Fprintf(statsLog.f, "%s  %s\n", time.Now().Format("15:04:05"), line)
}

// route names the way the picture takes, for the title bar.
func route(direct bool) string {
	if direct {
		return "direct · "
	}
	return ""
}
