//go:build windows

// Helm Viewer: the native remote-screen client for administrators. The console opens it with a helm:// link that holds a
// one-time ticket; it connects to the PC through the Helm server, draws the screen, and sends mouse and keyboard input
// (including Windows key and Alt+Tab, which a browser cannot capture).
package main

import (
	"context"
	_ "embed"
	"fmt"
	"image"
	"image/color"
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
	"helm/internal/viewer/ui"

	"golang.org/x/sys/windows/registry"
)

//go:embed icon.png
var iconPNG []byte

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
	pGetClient      = user32.NewProc("GetClientRect")
	pGetWinRect     = user32.NewProc("GetWindowRect")
	pInvalidate     = user32.NewProc("InvalidateRect")
	pSetCapture     = user32.NewProc("SetCapture")
	pReleaseCapture = user32.NewProc("ReleaseCapture")
	pLoadCursor     = user32.NewProc("LoadCursorW")
	pSetDPIAware    = user32.NewProc("SetProcessDPIAware")
	pGetKeyState    = user32.NewProc("GetKeyState")
	pGetAsyncKey    = user32.NewProc("GetAsyncKeyState")
	pGetFG          = user32.NewProc("GetForegroundWindow")
	pSetHook        = user32.NewProc("SetWindowsHookExW")
	pUnhook         = user32.NewProc("UnhookWindowsHookEx")
	pNextHook       = user32.NewProc("CallNextHookEx")
	pCreatePopup    = user32.NewProc("CreatePopupMenu")
	pAppendMenu     = user32.NewProc("AppendMenuW")
	pTrackMenu      = user32.NewProc("TrackPopupMenu")
	pTrackLeave     = user32.NewProc("TrackMouseEvent")
	pClientToScr    = user32.NewProc("ClientToScreen")
	pSetTimer       = user32.NewProc("SetTimer")
	pKillTimer      = user32.NewProc("KillTimer")
	pGetDC          = user32.NewProc("GetDC")
	pReleaseDC      = user32.NewProc("ReleaseDC")
	pIconFromRes    = user32.NewProc("CreateIconFromResourceEx")
	pLoadImage      = user32.NewProc("LoadImageW")
	pDeleteMenu     = user32.NewProc("DeleteMenu")
	pCheckItem      = user32.NewProc("CheckMenuItem")
	pCheckRadio     = user32.NewProc("CheckMenuRadioItem")
	pEnableItem     = user32.NewProc("EnableMenuItem")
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
	pSaveDC        = gdi32.NewProc("SaveDC")
	pRestoreDC     = gdi32.NewProc("RestoreDC")
	pClipRect      = gdi32.NewProc("IntersectClipRect")
	pStock         = gdi32.NewProc("GetStockObject")
	pGetDevCaps    = gdi32.NewProc("GetDeviceCaps")
	pCreateBrush   = gdi32.NewProc("CreateSolidBrush")
	pDeleteObject  = gdi32.NewProc("DeleteObject")

	pDwmSetAttr = syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	uxtheme     = syscall.NewLazyDLL("uxtheme.dll")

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
	wmMouseLeave  = 0x02A3
	wmTimer       = 0x0113
	wmGetMinMax   = 0x0024
	wmMouseHWheel = 0x020E
	wmCaptureLost = 0x0215
	wmApp         = 0x8000

	msgFrame    = wmApp + 1
	msgTitle    = wmApp + 2
	msgClip     = wmApp + 3
	msgMonitors = wmApp + 4
	msgStatus   = wmApp + 5
	msgResized  = wmApp + 6
	msgUpdate   = wmApp + 7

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
	idVersion = 331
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

// What the page shows about the person at the PC.
const (
	askNo    = iota
	askWait      // being asked; this PC always asks
	askNow       // being asked; Connect now may skip that
	askSkip      // Connect now was pressed
	askCode      // the console wants a code first
	spinTick = 1 // timer
)

// ptrOf turns an address the system handed us into a pointer without tripping go vet.
func ptrOf(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func u16(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }

// ---- state (all of it touched only on the window's thread, except where noted) ----

var (
	hwnd       uintptr
	clipMenu   uintptr // the menus under the buttons of the bar
	viewMenu   uintptr
	monMenu    uintptr
	theme      ui.Theme
	scale      = 1.0 // 1 is 96 dpi
	bgBrush    uintptr
	started    = time.Now()
	festive    bool
	hover      string       // the button of the bar, or "go" on the page, under the mouse
	dragging   bool         // a mouse button went down on the picture
	pageShown  bool         // our page was painted last, not the picture
	barShown   bool         // full screen: the bar has come down because the mouse is at the top
	asking     atomic.Int32 // see the ask constants
	hook       uintptr
	sess       *viewer.Session
	link       viewer.Link
	connected  atomic.Bool
	brokenAt   atomic.Int64 // since when the connection is being set up again, or 0
	statusText atomic.Value // string: shown in the window until the first frame
	statusBad  atomic.Bool
	titleStats atomic.Value // string
	// a notice stays in the bar until then
	noticeUntil atomic.Int64
	frameQueue  atomic.Bool // a repaint is already queued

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
	if len(os.Args) == 2 { // from the installer and the task it adds; a browser only ever passes a helm: link
		switch os.Args[1] {
		case "--add-task":
			if err := addTask(); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "--update":
			runTask()
			return
		}
	}
	pSetDPIAware.Call()
	exe, _ := os.Executable()
	if portable = !installedCopy(exe); portable {
		registerProtocol(exe)       // a copy run from anywhere else registers itself for this user
		_ = os.Remove(exe + ".old") // what it replaced
	} else {
		dropOldLink()
	}

	if len(os.Args) < 2 || !strings.HasPrefix(strings.ToLower(os.Args[1]), "helm:") {
		home = true
		run(func() { look(serverOf(registry.CURRENT_USER, viewerKey)) })
		return
	}
	if strings.HasPrefix(strings.ToLower(os.Args[1]), "helm://test") {
		box("Helm Viewer works on this computer.\n\nThe Helm console can open it now.", "Helm Viewer", 0x40)
		return
	}
	l, err := viewer.ParseLink(os.Args[1])
	if err != nil {
		box("This link cannot be opened: "+err.Error(), "Helm Viewer", 0x10)
		return
	}
	link = l
	run(connect)
}

// run shows the window, starts work next to it, and returns when the window is closed.
func run(work func()) {
	theme = ui.NewTheme(link.Light, link.Accent, link.Ink)
	festive = ui.Christmas(time.Now())
	runtime.LockOSThread()
	statusText.Store("Connecting to the PC…")
	titleStats.Store("")
	if err := createWindow(); err != nil {
		box("Could not open the window: "+err.Error(), "Helm Viewer", 0x10)
		return
	}
	go work()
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
	afterClose()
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

// dropOldLink removes the helm:// registration that a copy run from another folder made for this user. Windows prefers it to
// the installer's, also when that copy is long gone, and then says "Application not found".
func dropOldLink() {
	c := exec.Command("reg", "delete", `HKCU\Software\Classes\helm`, "/f")
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	_ = c.Run()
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
		Asking: func(now bool) {
			if now {
				asking.Store(askNow)
			} else {
				asking.Store(askWait)
			}
			pPostMessage.Call(hwnd, msgStatus, 0, 0)
		},
		NeedCode: func() {
			asking.Store(askCode)
			pPostMessage.Call(hwnd, msgStatus, 0, 0)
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
		Again: func(msg string) {
			asking.Store(askNo)
			statusText.Store(msg)
			brokenAt.Store(time.Now().UnixNano())
			pPostMessage.Call(hwnd, msgStatus, 0, 0)
		},
		Back: func() {
			asking.Store(askNo)
			brokenAt.Store(0)
			pPostMessage.Call(hwnd, msgStatus, 0, 0)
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
		Notice: func(msg string) {
			noticeUntil.Store(time.Now().Add(8 * time.Second).UnixNano())
			notice(msg)
		},
		Stats: func(st viewer.Stats) {
			line := route(st.Route) + fmt.Sprintf("%.0f fps · %.0f KB/s · capture %.0f ms · encode %.0f ms · decode %.0f ms · link %d ms · window %d · target %d", st.FPS, st.KBps, st.Grab, st.Enc, st.Dec, st.Net, st.Win, st.Target)
			if st.Cap > 0 {
				line += fmt.Sprintf(" · carries %d KB/s", st.Cap)
			}
			logStats(line)
			speed := fmt.Sprintf("%.0f kbit/s", st.KBps*8)
			if st.KBps >= 125 {
				speed = fmt.Sprintf("%.1f Mbit/s", st.KBps/125)
			}
			if time.Now().UnixNano() < noticeUntil.Load() {
				return
			}
			titleStats.Store(fmt.Sprintf("%.0f fps · %s%s · link %d ms", st.FPS, route(st.Route), speed, st.Net))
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
	go func() {
		rememberServer(link.Server)
		look(link.Server)
	}()
	s.Tune(quality, fpsCap, 1)
	err = s.Run()
	connected.Store(false)
	brokenAt.Store(0)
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
	if dc, _, _ := pGetDC.Call(0); dc != 0 {
		if d, _, _ := pGetDevCaps.Call(dc, 90); d >= 96 { // LOGPIXELSY
			scale = float64(d) / 96
		}
		pReleaseDC.Call(0, dc)
	}
	bgBrush, _, _ = pCreateBrush.Call(colorref(theme.Bg))
	if v := windowsBuild(); theme.Dark && v >= 18362 && uxtheme.Load() == nil { // dark menus, from Windows 10 1903
		callOrdinal(135, 2) // SetPreferredAppMode(ForceDark)
		callOrdinal(136, 0) // FlushMenuThemes
	}
	icon, small := loadIcon(inst, 11), loadIcon(inst, 49) // SM_CXICON, SM_CXSMICON
	cb := syscall.NewCallback(wndProc)
	wc := wndClass{Size: uint32(unsafe.Sizeof(wndClass{})), WndProc: cb, Instance: inst, Icon: icon, IconSm: small, Cursor: cur, Background: black, ClassName: u16("HelmViewerWindow")}
	if r, _, e := pRegisterClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
		return e
	}
	buildMenus()
	w, h := int(1280*scale), int(720*scale)+barHeight()
	if home {
		w, h = int(640*scale), int(400*scale)
	}
	if sw, _, _ := pGetSysMetrics.Call(0); sw > 0 && int(sw) < w+80 {
		w = int(sw) - 80
		h = w*9/16 + barHeight()
	}
	r := rect{0, 0, int32(w), int32(h)}
	pAdjustRect.Call(uintptr(unsafe.Pointer(&r)), wsOverlapped, 0, 0)
	title := "Helm Viewer"
	if link.Name != "" {
		title = link.Name + " — Helm Viewer"
	}
	h2, _, e := pCreateWindow.Call(0, uintptr(unsafe.Pointer(u16("HelmViewerWindow"))), uintptr(unsafe.Pointer(u16(title))),
		wsOverlapped|wsVisible, 0x80000000, 0x80000000, uintptr(r.R-r.L), uintptr(r.B-r.T), 0, 0, inst, 0)
	if h2 == 0 {
		return e
	}
	hwnd = h2
	// the title bar follows: dark (20), and on Windows 11 in the bar's own colour with our text colour (35, 36)
	dark := uint32(0)
	if theme.Dark {
		dark = 1
	}
	pDwmSetAttr.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4)
	capCol, txtCol := uint32(colorref(theme.Bar)), uint32(colorref(theme.Muted))
	pDwmSetAttr.Call(hwnd, 35, uintptr(unsafe.Pointer(&capCol)), 4)
	pDwmSetAttr.Call(hwnd, 36, uintptr(unsafe.Pointer(&txtCol)), 4)
	pSetTimer.Call(hwnd, spinTick, 60, 0)
	pShowWindow.Call(hwnd, swShow)
	installHook()
	return nil
}

// loadIcon picks the drawing made for the size that Windows shows, from the program's resources.
func loadIcon(inst, metric uintptr) uintptr {
	n, _, _ := pGetSysMetrics.Call(metric)
	if h, _, _ := pLoadImage.Call(inst, 1, 1, n, n, 0); h != 0 { // IMAGE_ICON
		return h
	}
	h, _, _ := pIconFromRes.Call(uintptr(unsafe.Pointer(&iconPNG[0])), uintptr(len(iconPNG)), 1, 0x00030000, 0, 0, 0)
	return h // built without resources
}

// buildMenus makes the menus that open under the buttons of the bar.
func buildMenus() {
	menu := func() uintptr { m, _, _ := pCreatePopup.Call(); return m }
	add := func(m uintptr, flags, id uintptr, text string) {
		pAppendMenu.Call(m, flags, id, uintptr(unsafe.Pointer(u16(text))))
	}
	clipMenu, viewMenu, monMenu = menu(), menu(), menu()
	add(clipMenu, 0, idSendClp, "Send my clipboard to the PC")
	add(clipMenu, 0, idGetClp, "Copy the PC's clipboard to mine")

	v := viewMenu
	add(v, 0, idFull, "Full screen\tCtrl+Alt+Break")
	add(v, 0x8, idFit, "Fit to window")
	add(v, 0, idRefresh, "Redraw the picture")
	add(v, 0x800, 0, "")
	add(v, 0, idQLow, "Lower quality, faster")
	add(v, 0, idQMed, "Balanced")
	add(v, 0, idQHigh, "Sharper")
	add(v, 0x800, 0, "")
	add(v, 0, idF15, "15 frames per second")
	add(v, 0, idF30, "30 frames per second")
	add(v, 0, idF60, "Up to 60 frames per second")
	add(v, 0x800, 0, "")
	add(v, 0, idHalf, "Half size (much less data)")
	add(v, 0x800, 0, "")
	add(v, 0, idClose, "Disconnect")
	add(v, 0x800, 0, "")
	add(v, 0x1, idVersion, "Helm Viewer "+version)
	pCheckRadio.Call(v, idQLow, idQHigh, idQMed, 0)
	pCheckRadio.Call(v, idF15, idF60, idF60, 0)
}

// windowsBuild is the build number of this Windows. Below 18362 number 135 of uxtheme.dll is another function.
func windowsBuild() int {
	var maj, min, build uint32
	syscall.NewLazyDLL("ntdll.dll").NewProc("RtlGetNtVersionNumbers").Call(uintptr(unsafe.Pointer(&maj)), uintptr(unsafe.Pointer(&min)), uintptr(unsafe.Pointer(&build)))
	return int(build & 0xFFFF)
}

func colorref(c color.RGBA) uintptr { return uintptr(c.R) | uintptr(c.G)<<8 | uintptr(c.B)<<16 }

// callOrdinal calls a function of uxtheme.dll that has a number and no name. An old Windows that lacks it keeps light menus.
func callOrdinal(n, arg uintptr) {
	if a, _, _ := kernel32.NewProc("GetProcAddress").Call(uxtheme.Handle(), n); a != 0 {
		_, _, _ = syscall.SyscallN(a, arg)
	}
}

func installHook() {
	cb := syscall.NewCallback(func(code, wp, lp uintptr) uintptr {
		if int32(code) >= 0 && connected.Load() && brokenAt.Load() == 0 {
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

// notice shows a short message in the bar until the next statistics update.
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

func barHeight() int {
	if home {
		return 0
	}
	return ui.BarHeight(scale)
}

// live says whether the PC's picture is on the screen; before that and afterwards there is a page of ours.
func live() bool {
	w, _ := pictureSize()
	return w > 0 && connected.Load() && brokenAt.Load() == 0
}

// waitingPage says whether our page takes the place of the picture although there is one: the connection broke off, and
// it takes longer than a moment, or the person at the PC is asked again.
func waitingPage() bool {
	at := brokenAt.Load()
	return at != 0 && (asking.Load() != askNo || time.Since(time.Unix(0, at)) > 1500*time.Millisecond)
}

// barVisible says whether the bar is on the screen; in full screen it comes down when the mouse touches the top edge.
func barVisible() bool { return !home && (!fullscreen || barShown || !connected.Load()) }

// imageRect is where the PC's picture sits inside the window.
func imageRect() (x, y, w, h int) {
	x, y, w, h = pictureIn(clientSize())
	if !fullscreen {
		y += barHeight()
	}
	return
}

func pictureIn(cw, ch int) (x, y, w, h int) {
	if !fullscreen {
		ch = max(ch-barHeight(), 1)
	}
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
		if cw, ch := clientSize(); barVisible() { // the bar changes far less often than the picture
			r := rect{0, int32(barHeight()), int32(cw), int32(ch)}
			pInvalidate.Call(h, uintptr(unsafe.Pointer(&r)), 0)
		} else {
			pInvalidate.Call(h, 0, 0)
		}
		return 0
	case msgResized:
		pInvalidate.Call(h, 0, 0)
		return 0
	case msgStatus:
		if brokenAt.Load() != 0 { // the PC lets go of them by itself
			held, dragging = map[int]bool{}, false
		}
		pInvalidate.Call(h, 0, 0)
		return 0
	case msgUpdate:
		if in := newVersion.Load(); in != nil && !home {
			pDeleteMenu.Call(viewMenu, idVersion, 0)
			pAppendMenu.Call(viewMenu, 0x1, idVersion, uintptr(unsafe.Pointer(u16("Helm Viewer "+version+", "+in.Version+" follows when you close it"))))
		}
		pInvalidate.Call(h, 0, 0)
		return 0
	case msgTitle:
		invalidateBar()
		return 0
	case wmTimer:
		if fw, _ := pictureSize(); (fw == 0 || waitingPage()) && !statusBad.Load() {
			if fw != 0 && !pageShown { // the picture gives way to the page
				pInvalidate.Call(h, 0, 0)
			} else {
				invalidatePage()
			}
		}
		return 0
	case wmMouseLeave:
		setHover("")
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
		if !dragging && overBar(sx(lp), sy(lp)) || !live() {
			trackLeave()
			setHover(buttonAt(sx(lp), sy(lp)))
			return 0
		}
		setHover("")
		if sess != nil && time.Since(lastMove) > 8*time.Millisecond {
			lastMove = time.Now()
			x, y := frac(lp)
			sess.Move(x, y)
		}
		return 0
	case wmLDown, wmMDown, wmRDown:
		if overBar(sx(lp), sy(lp)) || !live() {
			pSetFocus.Call(h)
			if m == wmLDown {
				press(buttonAt(sx(lp), sy(lp)))
			}
			return 0
		}
		dragging = true
		pSetCapture.Call(h)
		pSetFocus.Call(h)
		mouseButton(m, lp, true)
		return 0
	case wmLUp, wmMUp, wmRUp:
		pReleaseCapture.Call()
		if dragging { // not the end of a click on the bar
			mouseButton(m, lp, false)
			dragging = wp&(0x1|0x2|0x10) != 0 // another button is still down
		}
		return 0
	case wmMouseWheel:
		if sess != nil && live() {
			d := float64(int16(wp>>16)) / 120 * 100
			sess.Wheel(0, -d)
		}
		return 0
	case wmMouseHWheel:
		if sess != nil && live() {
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
		if live() {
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
	if sess == nil || !live() {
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
		pCheckItem.Call(viewMenu, idFit, f)
		pInvalidate.Call(hwnd, 0, 1)
	case id >= idQLow && id <= idQHigh:
		quality = map[int]int{idQLow: 40, idQMed: 60, idQHigh: 80}[id]
		pCheckRadio.Call(viewMenu, idQLow, idQHigh, uintptr(id), 0)
		tune()
	case id >= idF15 && id <= idF60:
		fpsCap = map[int]int{idF15: 15, idF30: 30, idF60: 60}[id]
		pCheckRadio.Call(viewMenu, idF15, idF60, uintptr(id), 0)
		tune()
	case id == idHalf:
		half = !half
		f := uintptr(0)
		if half {
			f = 0x8
		}
		pCheckItem.Call(viewMenu, idHalf, f)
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
		r, _, _ := pDeleteMenu.Call(monMenu, 0, 0x400)
		if r == 0 {
			break
		}
	}
	for i, mo := range monitors {
		if len(monitors) < 2 {
			break
		}
		label := fmt.Sprintf("Display %d  (%d×%d)", i+1, mo.W, mo.H)
		if mo.Primary {
			label = fmt.Sprintf("Display %d, main  (%d×%d)", i+1, mo.W, mo.H)
		}
		pAppendMenu.Call(monMenu, 0, uintptr(idMon0+i), uintptr(unsafe.Pointer(u16(label))))
	}
	if len(monitors) >= 2 {
		pCheckRadio.Call(monMenu, uintptr(idMon0), uintptr(idMon0+len(monitors)-1), uintptr(idMon0+monCur), 0)
	}
	invalidateBar()
}

func toggleFullscreen() {
	const gwlStyle = ^uintptr(15) // -16
	if !fullscreen {
		pGetWinRect.Call(hwnd, uintptr(unsafe.Pointer(&savedRect)))
		mon, _, _ := pMonFromWindow.Call(hwnd, 2)
		mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		pGetMonInfo.Call(mon, uintptr(unsafe.Pointer(&mi)))
		pSetLongPtr.Call(hwnd, gwlStyle, wsVisible)
		pSetWindowPos.Call(hwnd, 0, uintptr(mi.Monitor.L), uintptr(mi.Monitor.T), uintptr(mi.Monitor.R-mi.Monitor.L), uintptr(mi.Monitor.B-mi.Monitor.T), 0x20|0x200|0x40)
		fullscreen = true
		barShown = true // shown at first, so it is clear where it went
		pInvalidate.Call(hwnd, 0, 0)
		return
	}
	pSetLongPtr.Call(hwnd, gwlStyle, wsOverlapped|wsVisible)
	pSetWindowPos.Call(hwnd, 0, uintptr(savedRect.L), uintptr(savedRect.T), uintptr(savedRect.R-savedRect.L), uintptr(savedRect.B-savedRect.T), 0x20|0x200|0x40)
	fullscreen, barShown = false, false
	pInvalidate.Call(hwnd, 0, 0)
}

// ---- the bar and the page ----

var (
	barButtons  []ui.Button
	pageButtons []ui.Button // in the page's own coordinates
)

func pictureSize() (int, int) {
	if sess == nil {
		return 0, 0
	}
	return sess.Size()
}

func overBar(x, y int) bool {
	h := barHeight()
	if fullscreen && connected.Load() { // comes down at the top edge and goes away below it
		show := y <= 1 || (barShown && y < h+int(12*scale))
		if show != barShown {
			barShown = show
			pInvalidate.Call(hwnd, 0, 0)
		}
	}
	return barVisible() && y < h
}

// pageOrigin is where the page (see ui.DrawPage) sits in the window.
func pageOrigin() (int, int) {
	cw, ch := clientSize()
	w, h := ui.PageSize(scale)
	return (cw - w) / 2, barHeight() + max(ch-barHeight()-h, 0)/2
}

func buttonAt(x, y int) string {
	if barVisible() && y < barHeight() {
		return ui.At(barButtons, x, y)
	}
	if fw, _ := pictureSize(); fw == 0 {
		ox, oy := pageOrigin()
		return ui.At(pageButtons, x-ox, y-oy)
	}
	return ""
}

func setHover(id string) {
	if id == hover {
		return
	}
	hover = id
	invalidateBar()
	invalidatePage()
}

func trackLeave() {
	t := struct {
		Size, Flags uint32
		Hwnd        uintptr
		Time        uint32
	}{Flags: 2, Hwnd: hwnd} // TME_LEAVE
	t.Size = uint32(unsafe.Sizeof(t))
	pTrackLeave.Call(uintptr(unsafe.Pointer(&t)))
}

func invalidateBar() {
	if barVisible() {
		w, _ := clientSize()
		r := rect{0, 0, int32(w), int32(barHeight())}
		pInvalidate.Call(hwnd, uintptr(unsafe.Pointer(&r)), 0)
	}
}

func invalidatePage() {
	if fw, _ := pictureSize(); fw == 0 {
		x, y := pageOrigin()
		w, h := ui.PageSize(scale)
		r := rect{int32(x), int32(y), int32(x + w), int32(y + h)}
		pInvalidate.Call(hwnd, uintptr(unsafe.Pointer(&r)), 0)
	}
}

// press acts on a click on the bar or the page.
func press(id string) {
	drop := func(menu uintptr) {
		for _, b := range barButtons {
			if b.ID == id {
				p := point{int32(b.R.Min.X), int32(b.R.Max.Y)}
				pClientToScr.Call(hwnd, uintptr(unsafe.Pointer(&p)))
				pTrackMenu.Call(menu, 0, uintptr(p.X), uintptr(p.Y), 0, hwnd, 0)
				setHover("")
			}
		}
	}
	switch id {
	case "cad":
		command(idCAD)
	case "full":
		toggleFullscreen()
	case "clip":
		if connected.Load() {
			drop(clipMenu)
		}
	case "display":
		if connected.Load() {
			drop(monMenu)
		}
	case "view":
		drop(viewMenu)
	case "go":
		if home {
			homeButton()
			return
		}
		if sess != nil && asking.Load() == askNow {
			asking.Store(askSkip)
			go sess.ConnectNow()
			invalidatePage()
		}
	}
}

// homeButton acts on the button of the page that the Start menu opens.
func homeButton() {
	switch updState.Load() {
	case updAvailable:
		if portable {
			restart = true
		} else if startTask() != nil {
			updState.Store(updNotStarted)
			pInvalidate.Call(hwnd, 0, 0)
			return
		}
		pPostMessage.Call(hwnd, wmClose, 0, 0)
	case updChecking, updNoServer:
	default:
		go look(serverOf(registry.CURRENT_USER, viewerKey))
	}
}

// homePage is what the Start menu opens: which version this is, and whether there is a newer one.
func homePage() ui.Page {
	p := ui.Page{Title: "Helm Viewer", Text: "Version " + version, Festive: festive, Hover: hover == "go", Spin: -1,
		Note: "To see a PC, open it in the Helm Cloud console and choose Remote screen."}
	switch updState.Load() {
	case updChecking:
		p.Text += "\nLooking for a newer version…"
		p.Spin = float64(time.Since(started).Milliseconds()%1600) / 1600
	case updCurrent:
		p.Text += ", up to date"
		p.Button = "Check again"
	case updAvailable:
		p.Text = "Version " + newVersion.Load().Version + " is ready. You have " + version + "."
		p.Button = "Update now"
		p.Note = "Helm Viewer closes for the update. You can open it again after about a minute."
		if portable {
			p.Note = "Helm Viewer closes for the update and opens again by itself."
		}
	case updFailed:
		p.Text += "\nYour Helm Cloud server did not answer."
		p.Button = "Try again"
	case updNoServer:
		p.Note += " After the first time Helm Viewer also keeps itself up to date."
	case updNotStarted:
		p.Text += "\nWindows did not start the update."
		p.Button = "Try again"
		p.Note = "If it happens again, install Helm Viewer once more from Download agent in the console."
	}
	return p
}

func page() ui.Page {
	if home {
		return homePage()
	}
	st, _ := statusText.Load().(string)
	p := ui.Page{Title: link.Name, Text: st, Festive: festive, Hover: hover == "go", Spin: float64(time.Since(started).Milliseconds()%1600) / 1600}
	if p.Title == "" {
		p.Title = "Helm Viewer"
	}
	if statusBad.Load() {
		p.Bad, p.Spin = true, -1
		return p
	}
	switch asking.Load() {
	case askNow:
		p.Button = "Connect now"
		p.Note = "Does not wait for an answer. The PC shows that you are connected, and the activity log keeps it."
	case askWait:
		p.Note = "This PC is set to always ask."
	case askSkip:
		p.Text = "Connecting without waiting for an answer…"
	case askCode:
		p.Text = "Enter your code in the Helm console to connect now."
		p.Note = "The console page that opened this window is asking for it."
	}
	return p
}

// ---- drawing ----

// blit paints a picture of ours at x, y.
func blit(hdc uintptr, m *image.RGBA, x, y int) {
	ui.BGRA(m)
	w, h := m.Rect.Dx(), m.Rect.Dy()
	hdr := bmiHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, Bits: 32}
	pSetStretch.Call(hdc, 3)
	pStretchDIBits.Call(hdc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, uintptr(w), uintptr(h),
		uintptr(unsafe.Pointer(&m.Pix[0])), uintptr(unsafe.Pointer(&hdr)), 0, 0x00CC0020)
}

func paint(h uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(h, uintptr(unsafe.Pointer(&ps)))
	cw, ch := clientSize()
	fill := func(r rect, brush uintptr) {
		if r.R > r.L && r.B > r.T {
			pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), brush)
		}
	}
	top := 0
	if barVisible() {
		top = barHeight()
		if ps.Paint.T < int32(top) { // the picture changes many times a second, the bar does not
			s, _ := titleStats.Load().(string)
			if statusBad.Load() {
				s = "Not connected"
			} else if !connected.Load() || s == "" {
				s = "Connecting"
			}
			if brokenAt.Load() != 0 && !statusBad.Load() {
				s = "Reconnecting"
			}
			if fw, _ := pictureSize(); (fw == 0 || waitingPage()) && asking.Load() != askNo && !statusBad.Load() {
				s = "Waiting"
			}
			var m *image.RGBA
			m, barButtons = ui.DrawBar(cw, scale, theme, ui.Bar{Name: link.Name, Live: connected.Load() && brokenAt.Load() == 0, Bad: statusBad.Load(), Stats: s,
				Displays: len(monitors), Hover: hover, Full: fullscreen, Festive: festive})
			blit(hdc, m, 0, 0)
		}
	}

	fw, fh := pictureSize()
	drawn := false
	if x, y, w, hh := imageRect(); !waitingPage() && fw > 0 && fh > 0 && w > 0 && hh > 0 {
		// the edges around the picture
		black, _, _ := pStock.Call(4)
		fill(rect{0, int32(top), int32(cw), int32(y)}, black)
		fill(rect{0, int32(y + hh), int32(cw), int32(ch)}, black)
		fill(rect{0, int32(max(y, top)), int32(x), int32(y + hh)}, black)
		fill(rect{int32(x + w), int32(max(y, top)), int32(cw), int32(y + hh)}, black)
		mode := uintptr(3) // COLORONCOLOR
		if w < fw {
			mode = 4 // HALFTONE when shrinking
		}
		save, _, _ := pSaveDC.Call(hdc)
		pClipRect.Call(hdc, 0, uintptr(top), uintptr(cw), uintptr(ch)) // never over the bar
		pSetStretch.Call(hdc, mode)
		hdr := bmiHeader{Size: 40, Width: int32(fw), Height: -int32(fh), Planes: 1, Bits: 32}
		sess.WithPixels(func(pix []byte, pw, ph int) {
			if pw == fw && ph == fh && len(pix) >= fw*fh*4 {
				pStretchDIBits.Call(hdc, uintptr(x), uintptr(y), uintptr(w), uintptr(hh), 0, 0, uintptr(fw), uintptr(fh),
					uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&hdr)), 0, 0x00CC0020)
				drawn = true
			}
		})
		pRestoreDC.Call(hdc, save)
	}
	pageShown = !drawn || statusBad.Load()
	if !pageShown {
		return
	}
	// no picture yet, or the session is over: the page
	var m *image.RGBA
	m, pageButtons = ui.DrawPage(scale, theme, page())
	ox, oy := pageOrigin()
	w, hh := m.Rect.Dx(), m.Rect.Dy()
	fill(rect{0, int32(top), int32(cw), int32(oy)}, bgBrush)
	fill(rect{0, int32(oy + hh), int32(cw), int32(ch)}, bgBrush)
	fill(rect{0, int32(oy), int32(ox), int32(oy + hh)}, bgBrush)
	fill(rect{int32(ox + w), int32(oy), int32(cw), int32(oy + hh)}, bgBrush)
	blit(hdc, m, ox, oy)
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

// route names the way the picture takes.
func route(way string) string {
	if way != "" {
		return way + " · "
	}
	return ""
}
