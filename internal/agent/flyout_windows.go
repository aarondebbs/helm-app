package agent

import (
	"bytes"
	"encoding/json"
	"math"
	"net/http"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// The status flyout: a small borderless card that opens above the taskbar when the Helm icon is clicked, in the style of
// the Windows 11 tray flyouts. It is drawn with GDI (no browser, no title bar), follows the light or dark setting of
// Windows, closes when you click anywhere else or press Esc, and shows everything at once.

var (
	gdi32f   = syscall.NewLazyDLL("gdi32.dll")
	dwmapiF  = syscall.NewLazyDLL("dwmapi.dll")
	advapiF  = syscall.NewLazyDLL("advapi32.dll")
	fBeginP  = user32t.NewProc("BeginPaint")
	fEndP    = user32t.NewProc("EndPaint")
	fFillRc  = user32t.NewProc("FillRect")
	fDrawTxt = user32t.NewProc("DrawTextW")
	fInval   = user32t.NewProc("InvalidateRect")
	fShowWin = user32t.NewProc("ShowWindow")
	fDestroy = user32t.NewProc("DestroyWindow")
	fSetPos  = user32t.NewProc("SetWindowPos")
	fGetCli  = user32t.NewProc("GetClientRect")
	fSetCur  = user32t.NewProc("SetCursor")
	fLoadCur = user32t.NewProc("LoadCursorW")
	fMonFrom = user32t.NewProc("MonitorFromPoint")
	fMonInfo = user32t.NewProc("GetMonitorInfoW")
	fSysDpi  = user32t.NewProc("GetDpiForSystem")
	fSetDpi  = user32t.NewProc("SetProcessDPIAware")
	fSetFg   = user32t.NewProc("SetForegroundWindow")
	fSysInfo = user32t.NewProc("SystemParametersInfoW")

	fCompDC   = gdi32f.NewProc("CreateCompatibleDC")
	fCompBmp  = gdi32f.NewProc("CreateCompatibleBitmap")
	fSelect   = gdi32f.NewProc("SelectObject")
	fDelObj   = gdi32f.NewProc("DeleteObject")
	fDelDC    = gdi32f.NewProc("DeleteDC")
	fBitBlt   = gdi32f.NewProc("BitBlt")
	fBrush    = gdi32f.NewProc("CreateSolidBrush")
	fPen      = gdi32f.NewProc("CreatePen")
	fRoundRc  = gdi32f.NewProc("RoundRect")
	fEllipse  = gdi32f.NewProc("Ellipse")
	fStock    = gdi32f.NewProc("GetStockObject")
	fBkMode   = gdi32f.NewProc("SetBkMode")
	fTxtColor = gdi32f.NewProc("SetTextColor")
	fFont     = gdi32f.NewProc("CreateFontW")
	fDwmAttr  = dwmapiF.NewProc("DwmSetWindowAttribute")
	fRegOpen  = advapiF.NewProc("RegOpenKeyExW")
	fRegQuery = advapiF.NewProc("RegQueryValueExW")
	fRegClose = advapiF.NewProc("RegCloseKey")
)

type fRect struct{ L, T, R, B int32 }

type fPaint struct {
	Dc      uintptr
	Erase   int32
	Rc      fRect
	Restore int32
	Inc     int32
	Res     [32]byte
}

type fMonitorInfo struct {
	Size    uint32
	Monitor fRect
	Work    fRect
	Flags   uint32
}

type fColors struct {
	bg, card, line, text, muted, accent, accentText, ok, warn, bad, soft, hover uintptr
}

func rgb(r, g, b int) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

var (
	lightColors = fColors{bg: rgb(0xf3, 0xf6, 0xf6), card: rgb(0xff, 0xff, 0xff), line: rgb(0xe1, 0xe7, 0xe5), text: rgb(0x17, 0x20, 0x1e), muted: rgb(0x66, 0x75, 0x6f),
		accent: rgb(0x8a, 0x62, 0x00), accentText: rgb(0xff, 0xff, 0xff), ok: rgb(0x1b, 0x83, 0x48), warn: rgb(0x9a, 0x5f, 0x08), bad: rgb(0xb9, 0x32, 0x28), soft: rgb(0xdc, 0xf1, 0xee), hover: rgb(0xe8, 0xee, 0xee)}
	darkColors = fColors{bg: rgb(0x20, 0x24, 0x28), card: rgb(0x2b, 0x31, 0x37), line: rgb(0x3a, 0x42, 0x4a), text: rgb(0xe6, 0xee, 0xec), muted: rgb(0x9a, 0xa8, 0xa3),
		accent: rgb(0xe3, 0xb0, 0x4b), accentText: rgb(0x1a, 0x12, 0x04), ok: rgb(0x5f, 0xcf, 0x8f), warn: rgb(0xff, 0x9f, 0x43), bad: rgb(0xee, 0x7b, 0x70), soft: rgb(0x12, 0x30, 0x2d), hover: rgb(0x35, 0x3c, 0x43)}
)

const (
	flWidth = 360.0
	flPad   = 16.0
)

type flyoutState struct {
	hwnd    uintptr
	scale   float64
	hover   int // 0 none, 1 chat, 2 support
	msg     string
	closed  time.Time
	opened  time.Time
	btnChat fRect
	btnSup  fRect
	mu      sync.Mutex
}

var flyout flyoutState

func flyoutDark() bool {
	var key uintptr
	p := wstr(`Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`)
	if r, _, _ := fRegOpen.Call(0x80000001, uintptr(unsafe.Pointer(p)), 0, 0x20019, uintptr(unsafe.Pointer(&key))); r != 0 {
		return false
	}
	defer fRegClose.Call(key)
	var v, n uint32 = 1, 4
	if r, _, _ := fRegQuery.Call(key, uintptr(unsafe.Pointer(wstr("AppsUseLightTheme"))), 0, 0, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&n))); r != 0 {
		return false
	}
	return v == 0
}

func hexColor(s string) (uintptr, bool) {
	if len(s) != 7 || s[0] != '#' {
		return 0, false
	}
	var c [3]int
	for i := 0; i < 3; i++ {
		v := 0
		for _, ch := range s[1+2*i : 3+2*i] {
			switch {
			case ch >= '0' && ch <= '9':
				v = v*16 + int(ch-'0')
			case ch >= 'a' && ch <= 'f':
				v = v*16 + int(ch-'a'+10)
			case ch >= 'A' && ch <= 'F':
				v = v*16 + int(ch-'A'+10)
			default:
				return 0, false
			}
		}
		c[i] = v
	}
	return rgb(c[0], c[1], c[2]), true
}

// flyoutLayout lists what the card shows and how tall each part is, in logical pixels, so the window can be sized first.
type flyoutLayout struct {
	st                                   TrayStatus
	stale                                bool
	headY, statusY, detailsY, noteY      float64
	btnY, msgY, footY, height            float64
	hasNote, hasButtons, hasMsg, connect bool
}

func (f *flyoutState) layout() flyoutLayout {
	tray.mu.Lock()
	st, stale := tray.st, tray.stale
	tray.mu.Unlock()
	f.mu.Lock()
	hasMsg := f.msg != ""
	f.mu.Unlock()
	l := flyoutLayout{st: st, stale: stale, hasNote: st.SupportText != "", hasButtons: st.AllowSupport && !stale, hasMsg: hasMsg, connect: st.State == "connected" && !stale}
	y := flPad
	l.headY = y
	y += 30
	l.statusY = y
	y += 72 + 10
	l.detailsY = y
	y += 3*36 + 10
	if l.hasNote {
		l.noteY = y
		y += 56 + 10
	}
	if l.hasButtons {
		l.btnY = y
		y += 40 + 8 + 40 + 10
	}
	if l.hasMsg {
		l.msgY = y
		y += 22
	}
	l.footY = y
	y += 26 + flPad - 6
	l.height = y
	return l
}

func (f *flyoutState) sc(v float64) int32 { return int32(math.Round(v * f.scale)) }

// showFlyout opens the card (or closes it if it is already open). It runs on the tray's message thread.
func showFlyout() {
	if flyout.hwnd != 0 {
		fDestroy.Call(flyout.hwnd)
		return
	}
	if time.Since(flyout.closed) < 300*time.Millisecond {
		return // the click that just closed it landed on the icon
	}
	hinst, _, _ := pGetModuleHandle.Call(0)
	cls := wstr("HelmFlyout")
	cur, _, _ := fLoadCur.Call(0, 32512)
	wc := wndClassEx{Instance: hinst, ClassName: cls, WndProc: syscall.NewCallback(flyoutProc), Cursor: cur, Style: 0x20000 | 3} // CS_DROPSHADOW | redraw
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))) // fails harmlessly when the class already exists

	dpi := 96.0
	if r, _, _ := fSysDpi.Call(); r != 0 {
		dpi = float64(r)
	}
	flyout.scale = dpi / 96
	flyout.hover, flyout.msg = 0, ""
	l := flyout.layout()
	w, h := flyout.sc(flWidth), flyout.sc(l.height)

	var cp point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&cp)))
	// MonitorFromPoint takes the POINT by value: on 64-bit Windows both coordinates travel packed in one register.
	mon, _, _ := fMonFrom.Call(uintptr(uint32(cp.X))|uintptr(uint32(cp.Y))<<32, 2)
	mi := fMonitorInfo{}
	mi.Size = uint32(unsafe.Sizeof(mi))
	if ok, _, _ := fMonInfo.Call(mon, uintptr(unsafe.Pointer(&mi))); ok == 0 || mi.Work.R <= mi.Work.L {
		// could not ask the monitor: use the primary work area
		fSysInfo.Call(0x30, 0, uintptr(unsafe.Pointer(&mi.Work)), 0) // SPI_GETWORKAREA
		if mi.Work.R <= mi.Work.L {
			mi.Work = fRect{0, 0, 1920, 1040}
		}
	}
	margin := flyout.sc(12)
	x := cp.X - w/2
	if x+w > mi.Work.R-margin {
		x = mi.Work.R - margin - w
	}
	if x < mi.Work.L+margin {
		x = mi.Work.L + margin
	}
	y := mi.Work.B - margin - h
	if cp.Y < (mi.Work.T+mi.Work.B)/2 { // taskbar at the top: open below it
		y = mi.Work.T + margin
	}
	if y < mi.Work.T {
		y = mi.Work.T + margin
	}
	// WS_POPUP, WS_EX_TOOLWINDOW (no taskbar button) and TOPMOST
	hw, _, _ := pCreateWindowEx.Call(0x88, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(wstr("Helm"))), 0x80000000,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, hinst, 0)
	if hw == 0 {
		go openPanelWindow() // could not make the card: fall back to the browser window
		return
	}
	flyout.hwnd = hw
	flyout.opened = time.Now()
	round := uint32(2) // DWMWCP_ROUND: rounded corners on Windows 11
	fDwmAttr.Call(hw, 33, uintptr(unsafe.Pointer(&round)), 4)
	fShowWin.Call(hw, swShow)
	fSetFg.Call(hw)
	pSetTimer.Call(hw, 1, 1500, 0)
}

func flyoutProc(hwnd, m, wp, lp uintptr) uintptr {
	f := &flyout
	switch uint32(m) {
	case 0x14: // WM_ERASEBKGND: the card paints everything itself
		return 1
	case 0x0F: // WM_PAINT
		f.paint(hwnd)
		return 0
	case 0x06: // WM_ACTIVATE: closed as soon as something else is clicked
		if uint16(wp) == 0 {
			fDestroy.Call(hwnd)
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if wp == 0x1B {
			fDestroy.Call(hwnd)
		}
		return 0
	case 0x0113: // WM_TIMER: follow the latest status
		// If Windows would not give the card focus, it could never notice a click elsewhere: close it instead of leaving it up.
		if fg, _, _ := user32t.NewProc("GetForegroundWindow").Call(); fg != hwnd && time.Since(f.opened) > 600*time.Millisecond {
			fDestroy.Call(hwnd)
			return 0
		}
		l := f.layout()
		var rc fRect
		fGetCli.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
		if want := f.sc(l.height); rc.B != want {
			var wr fRect
			user32t.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&wr)))
			fSetPos.Call(hwnd, 0, uintptr(wr.L), uintptr(wr.B-want), uintptr(rc.R), uintptr(want), 0x14) // keep the bottom edge in place
		}
		fInval.Call(hwnd, 0, 0)
		return 0
	case 0x0200: // WM_MOUSEMOVE
		x, y := int32(int16(lp)), int32(int16(lp>>16))
		h := 0
		switch {
		case inRect(f.btnChat, x, y):
			h = 1
		case inRect(f.btnSup, x, y):
			h = 2
		}
		if h != f.hover {
			f.hover = h
			fInval.Call(hwnd, 0, 0)
		}
		if h != 0 {
			c, _, _ := fLoadCur.Call(0, 32649) // hand
			fSetCur.Call(c)
		} else {
			c, _, _ := fLoadCur.Call(0, 32512)
			fSetCur.Call(c)
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		x, y := int32(int16(lp)), int32(int16(lp>>16))
		l := f.layout()
		switch {
		case inRect(f.btnChat, x, y):
			st := l.st
			fDestroy.Call(hwnd)
			go openChatBrowser(st)
		case inRect(f.btnSup, x, y):
			f.mu.Lock()
			f.msg = "Sending…"
			f.mu.Unlock()
			st := l.st
			go func() {
				text := supportRequestText(st)
				f.mu.Lock()
				f.msg = text
				f.mu.Unlock()
			}()
			fInval.Call(hwnd, 0, 0)
		}
		return 0
	case 0x0002: // WM_DESTROY
		user32t.NewProc("KillTimer").Call(hwnd, 1)
		f.hwnd = 0
		f.closed = time.Now()
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, m, wp, lp)
	return r
}

func inRect(r fRect, x, y int32) bool { return r.R > r.L && x >= r.L && x < r.R && y >= r.T && y < r.B }

func (f *flyoutState) paint(hwnd uintptr) {
	var ps fPaint
	hdc, _, _ := fBeginP.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer fEndP.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var rc fRect
	fGetCli.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	W, H := rc.R, rc.B

	// draw into memory first, then copy over in one go (no flicker)
	mdc, _, _ := fCompDC.Call(hdc)
	bmp, _, _ := fCompBmp.Call(hdc, uintptr(W), uintptr(H))
	old, _, _ := fSelect.Call(mdc, bmp)
	defer func() { fSelect.Call(mdc, old); fDelObj.Call(bmp); fDelDC.Call(mdc) }()

	col := lightColors
	if flyoutDark() {
		col = darkColors
	}
	l := f.layout()
	if ac, ok := hexColor(l.st.Accent); ok && col.bg == lightColors.bg {
		col.accent = ac
	}
	f.mu.Lock()
	msg := f.msg
	f.mu.Unlock()

	fill := func(r fRect, c uintptr) {
		b, _, _ := fBrush.Call(c)
		fFillRc.Call(mdc, uintptr(unsafe.Pointer(&r)), b)
		fDelObj.Call(b)
	}
	round := func(r fRect, rad float64, c, line uintptr) {
		b, _, _ := fBrush.Call(c)
		p, _, _ := fPen.Call(0, 1, line)
		ob, _, _ := fSelect.Call(mdc, b)
		op, _, _ := fSelect.Call(mdc, p)
		d := uintptr(f.sc(rad * 2))
		fRoundRc.Call(mdc, uintptr(r.L), uintptr(r.T), uintptr(r.R), uintptr(r.B), d, d)
		fSelect.Call(mdc, ob)
		fSelect.Call(mdc, op)
		fDelObj.Call(b)
		fDelObj.Call(p)
	}
	font := func(size float64, weight int) uintptr {
		h, _, _ := fFont.Call(uintptr(-f.sc(size)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wstr("Segoe UI"))))
		return h
	}
	fTitle, fBold, fBody, fSmall := font(16, 600), font(14, 600), font(13, 400), font(12, 400)
	defer func() { fDelObj.Call(fTitle); fDelObj.Call(fBold); fDelObj.Call(fBody); fDelObj.Call(fSmall) }()
	fBkMode.Call(mdc, 1) // transparent text background
	text := func(s string, r fRect, fnt, c uintptr, flags uintptr) {
		if s == "" {
			return
		}
		o, _, _ := fSelect.Call(mdc, fnt)
		fTxtColor.Call(mdc, c)
		u := syscall.StringToUTF16(s)
		fDrawTxt.Call(mdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), flags|0x800) // DT_NOPREFIX
		fSelect.Call(mdc, o)
	}
	box := func(x, y, w, h float64) fRect { return fRect{f.sc(x), f.sc(y), f.sc(x + w), f.sc(y + h)} }
	const (
		dtLeft, dtRight, dtCenter, dtVCenter, dtSingle, dtEllipsis, dtWord = 0, 2, 1, 4, 0x20, 0x8000, 0x10
	)

	fill(fRect{0, 0, W, H}, col.bg)
	if festive(time.Now()) { // a string of lights along the top edge
		fill(box(0, 0, flWidth, 2), col.line)
		for i := 0; i < 15; i++ {
			c := festiveLights[i%len(festiveLights)]
			round(box(8+float64(i)*24, 2, 6, 9), 3, rgb(c[0], c[1], c[2]), rgb(c[0], c[1], c[2]))
		}
	}

	// header
	title := "Helm Agent"
	if l.st.Org != "" {
		title = l.st.Org
	}
	text(title, box(flPad+2, l.headY, flWidth-2*flPad, 26), fTitle, col.text, dtLeft|dtVCenter|dtSingle|dtEllipsis)

	// status
	round(box(flPad, l.statusY, flWidth-2*flPad, 72), 10, col.card, col.line)
	state, head, _ := tray.view()
	dot := col.warn
	switch state {
	case "connected":
		dot = col.ok
	case "offline", "stopped":
		dot = col.bad
	}
	db, _, _ := fBrush.Call(dot)
	dp, _, _ := fPen.Call(5, 0, 0) // PS_NULL
	ob, _, _ := fSelect.Call(mdc, db)
	op, _, _ := fSelect.Call(mdc, dp)
	dr := box(flPad+18, l.statusY+30, 12, 12)
	fEllipse.Call(mdc, uintptr(dr.L), uintptr(dr.T), uintptr(dr.R), uintptr(dr.B))
	fSelect.Call(mdc, ob)
	fSelect.Call(mdc, op)
	fDelObj.Call(db)
	fDelObj.Call(dp)
	_, sub := panelHeadline(state, l.st.Problem)
	if state == "stopped" {
		head, sub = "The Helm agent is not running", "It starts by itself with this computer."
	}
	if len(sub) > 42 { // two lines
		text(head, box(flPad+42, l.statusY+8, flWidth-2*flPad-54, 22), fBold, col.text, dtLeft|dtVCenter|dtSingle|dtEllipsis)
		text(sub, box(flPad+42, l.statusY+30, flWidth-2*flPad-54, 38), fSmall, col.muted, dtLeft|dtWord|dtEllipsis)
		head, sub = "", ""
	}
	text(head, box(flPad+42, l.statusY+14, flWidth-2*flPad-54, 24), fBold, col.text, dtLeft|dtVCenter|dtSingle|dtEllipsis)
	text(sub, box(flPad+42, l.statusY+38, flWidth-2*flPad-54, 20), fSmall, col.muted, dtLeft|dtVCenter|dtSingle|dtEllipsis)

	// details
	round(box(flPad, l.detailsY, flWidth-2*flPad, 108), 10, col.card, col.line)
	by := l.st.Org
	if by == "" {
		by = l.st.Server
	}
	rows := [][2]string{{"This computer", l.st.Computer}, {"Managed by", by}, {"Agent version", l.st.Version}}
	for i, r := range rows {
		ry := l.detailsY + float64(i)*36
		text(r[0], box(flPad+16, ry, 110, 36), fBody, col.muted, dtLeft|dtVCenter|dtSingle)
		text(r[1], box(flPad+130, ry, flWidth-2*flPad-146, 36), fBody, col.text, dtRight|dtVCenter|dtSingle|dtEllipsis)
		if i < 2 {
			fill(box(flPad+16, ry+36, flWidth-2*flPad-32, 1), col.line)
		}
	}

	// note from the administrator
	if l.hasNote {
		round(box(flPad, l.noteY, flWidth-2*flPad, 56), 10, col.soft, col.soft)
		text(l.st.SupportText, box(flPad+14, l.noteY+6, flWidth-2*flPad-28, 44), fSmall, col.text, dtLeft|dtWord)
	}

	// buttons
	f.btnChat, f.btnSup = fRect{}, fRect{}
	if l.hasButtons {
		f.btnChat = box(flPad, l.btnY, flWidth-2*flPad, 40)
		c := col.accent
		if f.hover == 1 {
			c = shade(col.accent, col.bg == darkColors.bg)
		}
		round(f.btnChat, 8, c, c)
		label := "Chat with support"
		if l.st.ChatUnread > 0 {
			label += "  ·  " + itoa(l.st.ChatUnread) + " new"
		}
		text(label, f.btnChat, fBold, col.accentText, dtCenter|dtVCenter|dtSingle)
		f.btnSup = box(flPad, l.btnY+48, flWidth-2*flPad, 40)
		bg := col.card
		if f.hover == 2 {
			bg = col.hover
		}
		round(f.btnSup, 8, bg, col.line)
		text("Request support", f.btnSup, fBold, col.text, dtCenter|dtVCenter|dtSingle)
	}
	if l.hasMsg || msg != "" {
		text(msg, box(flPad, l.msgY, flWidth-2*flPad, 20), fSmall, col.muted, dtCenter|dtVCenter|dtSingle|dtEllipsis)
	}
	text("Helm keeps this computer updated and secure.", box(flPad, l.footY, flWidth-2*flPad, 20), fSmall, col.muted, dtCenter|dtVCenter|dtSingle)

	fBitBlt.Call(hdc, 0, 0, uintptr(W), uintptr(H), mdc, 0, 0, 0x00CC0020)
}

func shade(c uintptr, dark bool) uintptr {
	r, g, b := int(c&0xff), int(c>>8&0xff), int(c>>16&0xff)
	d := -18
	if dark {
		d = 18
	}
	cl := func(v int) int { return max(0, min(255, v+d)) }
	return rgb(cl(r), cl(g), cl(b))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}

// supportRequestText sends a support request through the agent and says how it went, in words for the flyout.
func supportRequestText(s TrayStatus) string {
	if s.Control == "" {
		return "The agent is not ready yet. Try again in a moment."
	}
	body, _ := json.Marshal(map[string]string{"msg": "Support requested from the tray on " + s.Computer + " by " + os.Getenv("USERNAME")})
	req, _ := http.NewRequest("POST", "http://"+s.Control+"/support", bytes.NewReader(body))
	req.Header.Set("X-Helm-Tray", "1")
	resp, err := (&http.Client{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return "Could not reach the Helm agent on this PC."
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		return "Sent. Your administrator will see it in Helm."
	case http.StatusTooManyRequests:
		return "A request was sent a moment ago. Please wait a minute."
	}
	return "Could not send: this PC is not connected right now."
}
