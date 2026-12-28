package agent

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"helm/internal/proto"
)

// The chat window: a window of the agent itself, with no browser behind it. The conversation is drawn here (shapes and
// arrangement in chatdraw.go, text by Windows); the box to write in and the buttons are ordinary Windows controls, so
// input methods, the keyboard and screen readers work. It lives on the tray's UI thread. If it cannot be created, the
// tray falls back to the page in a browser (openChatBrowser).

const (
	wsClipChildren = 0x02000000
	wsOverlapped   = 0x00CF0000 // overlapped window with caption, sizing frame and buttons
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	wsTabStop      = 0x00010000
	esMultiline    = 0x0004
	esAutoVScroll  = 0x0040
	esWantReturn   = 0x1000
	bsOwnerDraw    = 0x000B

	wmSize       = 0x0005
	wmActivate   = 0x0006
	wmSetFocus   = 0x0007
	wmKillFocus  = 0x0008
	wmPaint      = 0x000F
	wmClose      = 0x0010
	wmEraseBg    = 0x0014
	wmSettingChg = 0x001A
	wmMinMax     = 0x0024
	wmDrawItem   = 0x002B
	wmSetFont    = 0x0030
	wmKeyDown    = 0x0100
	wmChar       = 0x0102
	wmCtlEdit    = 0x0133
	wmCtlStatic  = 0x0138
	wmMouseMove  = 0x0200
	wmLDown      = 0x0201
	wmLUp        = 0x0202
	wmRUp        = 0x0205
	wmWheel      = 0x020A
	wmMouseLeave = 0x02A3
	wmDropFiles  = 0x0233
	wmPaste      = 0x0302

	wmChatShow  = 0x8000 + 2 // posted to the tray window: show the chat window
	wmChatState = 0x8000 + 3 // posted to the chat window: new conversation text is ready
	wmChatSent  = 0x8000 + 4 // posted to the chat window: a send finished
	wmChatDraw  = 0x8000 + 5 // posted to the chat window: a picture has arrived

	emGetLineCount = 0x00BA
	emReplaceSel   = 0x00C2
	emSetSel       = 0x00B1
	emLimitText    = 0x00C5
	enChange       = 0x0300
	swHide         = 0
	swRestore      = 9

	idSendBtn  = 1
	idInput    = 102
	idClip     = 103
	idCamera   = 104
	timerChat  = 7
	timerShot  = 8
	maxPending = 5
)

var (
	pShowWindow       = user32t.NewProc("ShowWindow")
	pMoveWindow       = user32t.NewProc("MoveWindow")
	pSetWindowText    = user32t.NewProc("SetWindowTextW")
	pGetWindowText    = user32t.NewProc("GetWindowTextW")
	pGetTextLen       = user32t.NewProc("GetWindowTextLengthW")
	pSendMessage      = user32t.NewProc("SendMessageW")
	pGetClientRect    = user32t.NewProc("GetClientRect")
	pSetFocus         = user32t.NewProc("SetFocus")
	pIsDialogMessage  = user32t.NewProc("IsDialogMessageW")
	pFlashWindowEx    = user32t.NewProc("FlashWindowEx")
	pLoadCursor       = user32t.NewProc("LoadCursorW")
	pIsWindow         = user32t.NewProc("IsWindow")
	pIsIconic         = user32t.NewProc("IsIconic")
	pDestroyWindow    = user32t.NewProc("DestroyWindow")
	pKillTimer        = user32t.NewProc("KillTimer")
	pGetForegroundWnd = user32t.NewProc("GetForegroundWindow")
	pEnableWindow     = user32t.NewProc("EnableWindow")
	pSetWindowLong    = user32t.NewProc("SetWindowLongPtrW")
	pCallWindowProc   = user32t.NewProc("CallWindowProcW")
	pTrackMouse       = user32t.NewProc("TrackMouseEvent")
	pSetCapture       = user32t.NewProc("SetCapture")
	pReleaseCapture   = user32t.NewProc("ReleaseCapture")
	pGetKeyState      = user32t.NewProc("GetKeyState")
	pGetDC            = user32t.NewProc("GetDC")
	pReleaseDC        = user32t.NewProc("ReleaseDC")
	pMetrics          = user32t.NewProc("GetSystemMetrics")
	pOpenClip         = user32t.NewProc("OpenClipboard")
	pCloseClip        = user32t.NewProc("CloseClipboard")
	pEmptyClip        = user32t.NewProc("EmptyClipboard")
	pGetClip          = user32t.NewProc("GetClipboardData")
	pSetClip          = user32t.NewProc("SetClipboardData")
	pHasClip          = user32t.NewProc("IsClipboardFormatAvailable")
	pScreenToClient   = user32t.NewProc("ScreenToClient")
	pFindWindow       = user32t.NewProc("FindWindowW")
	pThreadProc       = user32t.NewProc("GetWindowThreadProcessId")
	pAllowFg          = user32t.NewProc("AllowSetForegroundWindow")
	pCreateDIB        = gdi32f.NewProc("CreateDIBSection")
	pGetObject        = gdi32f.NewProc("GetObjectW")
	pGdiFlush         = gdi32f.NewProc("GdiFlush")
	pGlobalAlloc      = k32t.NewProc("GlobalAlloc")
	pGlobalLock       = k32t.NewProc("GlobalLock")
	pGlobalUnlock     = k32t.NewProc("GlobalUnlock")
	pDragAccept       = shell32.NewProc("DragAcceptFiles")
	pDragQuery        = shell32.NewProc("DragQueryFileW")
	pDragFinish       = shell32.NewProc("DragFinish")
	pKnownFolder      = shell32.NewProc("SHGetKnownFolderPath")
	pTaskFree         = syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree")
	pOpenName         = syscall.NewLazyDLL("comdlg32.dll").NewProc("GetOpenFileNameW")
	pInitControls     = syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControlsEx")
)

type flashInfo struct {
	Size    uint32
	Wnd     uintptr
	Flags   uint32
	Count   uint32
	Timeout uint32
}

type drawItem struct {
	Type, ID, Item, Action, State uint32
	Wnd, Dc                       uintptr
	Rc                            fRect
	Data                          uintptr
}

type bitmapInfo struct {
	Size                   uint32
	Width, Height          int32
	Planes, Bits           uint16
	Compression, SizeImage uint32
	XPPM, YPPM             int32
	Used, Important        uint32
	Colors                 [4]uint32
}

type toolInfo struct {
	Size, Flags     uint32
	Wnd, ID         uintptr
	Rc              fRect
	Inst            uintptr
	Text            *uint16
	Param, Reserved uintptr
}

type openFileName struct {
	Size                     uint32
	Owner, Instance          uintptr
	Filter, CustomFilter     *uint16
	MaxCustFilter, FilterIdx uint32
	File                     *uint16
	MaxFile                  uint32
	FileTitle                *uint16
	MaxFileTitle             uint32
	InitialDir, Title        *uint16
	Flags                    uint32
	FileOffset, FileExt      uint16
	DefExt                   *uint16
	CustData, Hook           uintptr
	TemplateName             *uint16
	PvReserved               uintptr
	DwReserved, FlagsEx      uint32
}

// A pending file waits above the box until Send is pressed, so that nobody sends a picture of the screen unseen.
type pendingFile struct {
	name  string
	data  []byte
	thumb *image.RGBA
	r, x  image.Rectangle // where it is drawn, and its close button
}

type chatWin struct {
	wnd, input, send, clip, camera, tip uintptr
	fonts                               [cfCount]uintptr
	oldEdit, oldBtn, subEdit, subBtn    uintptr // window procedures
	brush                               uintptr
	registered                          bool
	scale                               float64
	theme                               chatTheme
	hover                               uintptr // the button under the mouse
	shown                               chatState
	have                                bool // shown holds an answer of the agent
	items                               []chatItem
	total, scroll                       int // height of the conversation, and how far it is scrolled
	stick                               bool
	drag, dragFrom                      int // the scroll bar is being pulled: mouse and scroll position at the start
	dragging                            bool
	body, bar, compose                  image.Rectangle
	lines                               int
	lastSig                             string
	lastAdmin                           int
	primed                              bool
	standalone                          bool
	shots                               int

	mu      sync.Mutex // for everything below, which other goroutines write
	st      TrayStatus // where the local agent's chat endpoint is
	pending *chatState
	pendErr string // the agent does not answer
	note    string // what went wrong with the last action
	busy    string // what is going on, for example "Sending…"
	files   []*pendingFile
	thumbs  map[string]*image.RGBA // nil while a picture is on its way
	logo    *image.RGBA
	logoFor bool
	told    time.Time // when support was last told that somebody is writing here
	sentOK  bool
}

var cw chatWin

func (c *chatWin) px(v float64) int { return int(math.Round(v * c.scale)) }

func (c *chatWin) status() TrayStatus {
	if s, err := readTrayStatus(); err == nil && s.ChatToken != "" { // the address changes when the agent restarts
		c.mu.Lock()
		c.st = s
		c.mu.Unlock()
		return s
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.st
}

func (c *chatWin) say(note, busy string) {
	c.mu.Lock()
	c.note, c.busy = note, busy
	c.mu.Unlock()
	c.redraw()
}

func (c *chatWin) redraw() {
	if w := c.wnd; w != 0 {
		pPostMessage.Call(w, wmChatDraw, 0, 0)
	}
}

// openChatWindow asks the tray's UI thread to show the chat window.
func openChatWindow(s TrayStatus) {
	if chatURL(s) == "" {
		messageBox("Helm Agent", "The agent is not ready yet. Try again in a moment.")
		return
	}
	cw.mu.Lock()
	cw.st = s
	cw.mu.Unlock()
	if tray.wnd == 0 {
		openChatBrowser(s)
		return
	}
	pPostMessage.Call(tray.wnd, wmChatShow, 0, 0)
}

func wproc(w uintptr, proc uintptr) uintptr {
	r, _, _ := pSetWindowLong.Call(w, ^uintptr(3), proc) // GWLP_WNDPROC = -4
	return r
}

// showChatWindow runs on the tray's UI thread.
func showChatWindow() {
	if w := cw.wnd; w != 0 {
		if r, _, _ := pIsWindow.Call(w); r != 0 {
			if min, _, _ := pIsIconic.Call(w); min != 0 {
				pShowWindow.Call(w, swRestore)
			} else {
				pShowWindow.Call(w, swShow)
			}
			pSetForegroundWnd.Call(w)
			pSetFocus.Call(cw.input)
			go chatPoll(false)
			return
		}
		cw.wnd = 0
	}
	hinst, _, _ := pGetModuleHandle.Call(0)
	cls := wstr("HelmAgentChat")
	if !cw.registered {
		cur, _, _ := pLoadCursor.Call(0, 32512) // IDC_ARROW
		ic := loadIcon(iconOK)
		wc := wndClassEx{Instance: hinst, ClassName: cls, WndProc: syscall.NewCallback(chatWndProc), Cursor: cur, Icon: ic, IconSm: ic}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if r, _, _ := pRegisterClassEx.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			fallbackChat()
			return
		}
		cw.subEdit, cw.subBtn = syscall.NewCallback(chatEditProc), syscall.NewCallback(chatBtnProc)
		cw.registered = true
		ic2 := [2]uint32{8, 0x4} // ICC_BAR_CLASSES: tool tips
		pInitControls.Call(uintptr(unsafe.Pointer(&ic2)))
	}
	cw.scale = 1
	if r, _, _ := fSysDpi.Call(); r != 0 {
		cw.scale = float64(r) / 96
	}
	for i, f := range [cfCount]struct {
		size   float64
		weight uintptr
	}{cfText: {14, 400}, cfBold: {13.5, 600}, cfSmall: {12, 400}, cfTitle: {16, 600}} {
		cw.fonts[i], _, _ = fFont.Call(uintptr(-cw.px(f.size)), 0, 0, 0, f.weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wstr("Segoe UI"))))
	}
	cw.mu.Lock()
	st := cw.st
	cw.note, cw.busy, cw.files, cw.thumbs, cw.logo, cw.logoFor = "", "", nil, map[string]*image.RGBA{}, nil, false
	cw.mu.Unlock()
	cw.shown, cw.have, cw.items, cw.lastSig, cw.primed, cw.stick, cw.scroll, cw.lines = chatState{Org: st.Org, Accent: st.Accent}, false, nil, "", false, true, 0, 1
	cw.retheme()
	w, h := cw.px(440), cw.px(640)
	x, y := uintptr(0x80000000), uintptr(0x80000000) // wherever Windows likes
	var work fRect
	if fSysInfo.Call(0x30, 0, uintptr(unsafe.Pointer(&work)), 0); work.R-work.L > int32(w) && work.B > work.T { // at the right edge, above the taskbar icon
		h = min(h, int(work.B-work.T)-cw.px(24))
		x, y = uintptr(int(work.R)-w-cw.px(16)), uintptr(int(work.B)-h-cw.px(12))
	}
	hw, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(wstr(chatTitle(st.Org)))), wsOverlapped|wsClipChildren, x, y, uintptr(w), uintptr(h), 0, 0, hinst, 0)
	if hw == 0 {
		fallbackChat()
		return
	}
	cw.wnd = hw
	mk := func(class, text string, style, id, proc uintptr) (uintptr, uintptr) {
		c, _, _ := pCreateWindowEx.Call(0, uintptr(unsafe.Pointer(wstr(class))), uintptr(unsafe.Pointer(wstr(text))), wsChild|wsVisible|wsTabStop|style, 0, 0, 10, 10, hw, id, hinst, 0)
		return c, wproc(c, proc)
	}
	cw.input, cw.oldEdit = mk("EDIT", "", esMultiline|esAutoVScroll|esWantReturn, idInput, cw.subEdit)
	cw.clip, cw.oldBtn = mk("BUTTON", "Attach a file", bsOwnerDraw, idClip, cw.subBtn)
	cw.camera, _ = mk("BUTTON", "Take a picture of the screen", bsOwnerDraw, idCamera, cw.subBtn)
	cw.send, _ = mk("BUTTON", "Send", bsOwnerDraw, idSendBtn, cw.subBtn)
	pSendMessage.Call(cw.input, wmSetFont, cw.fonts[cfText], 0)
	pSendMessage.Call(cw.input, emLimitText, 2000, 0)
	cw.tip, _, _ = pCreateWindowEx.Call(8, uintptr(unsafe.Pointer(wstr("tooltips_class32"))), 0, 0x80000003, 0, 0, 0, 0, hw, 0, hinst, 0)
	for b, t := range map[uintptr]string{cw.clip: "Attach a file", cw.camera: "Take a picture of the screen", cw.send: "Send (Enter)"} {
		ti := toolInfo{Flags: 0x11, Wnd: hw, ID: b, Text: wstr(t)} // TTF_IDISHWND | TTF_SUBCLASS
		ti.Size = uint32(unsafe.Sizeof(ti)) - uint32(unsafe.Sizeof(ti.Reserved))
		pSendMessage.Call(cw.tip, 0x0432, 0, uintptr(unsafe.Pointer(&ti))) // TTM_ADDTOOLW
	}
	pDragAccept.Call(hw, 1)
	chatLayout()
	pSetTimer.Call(hw, timerChat, uintptr((2 * time.Second).Milliseconds()), 0)
	pShowWindow.Call(hw, swShow)
	pSetForegroundWnd.Call(hw)
	pSetFocus.Call(cw.input)
	go chatPoll(false)
}

func chatTitle(org string) string {
	if org != "" {
		return org + " support"
	}
	return "Chat with support"
}

func fallbackChat() {
	cw.mu.Lock()
	s := cw.st
	cw.mu.Unlock()
	go openChatBrowser(s)
}

// retheme follows the light or dark setting of Windows and the organisation's colour.
func (c *chatWin) retheme() {
	c.theme = newChatTheme(flyoutDark(), c.shown.Accent)
	if c.brush != 0 {
		fDelObj.Call(c.brush)
	}
	c.brush, _, _ = fBrush.Call(colorRef(c.theme.panel))
	if c.wnd != 0 {
		dark := uint32(0)
		if c.theme.dark {
			dark = 1
		}
		fDwmAttr.Call(c.wnd, 20, uintptr(unsafe.Pointer(&dark)), 4) // dark title bar
		bar := uint32(colorRef(c.theme.bar))
		fDwmAttr.Call(c.wnd, 35, uintptr(unsafe.Pointer(&bar)), 4) // Windows 11: the title bar in the colour of the header
	}
}

func colorRef(c rgba) uintptr { return rgb(int(c.R), int(c.G), int(c.B)) }

func (c *chatWin) client() (int, int) {
	var r fRect
	pGetClientRect.Call(c.wnd, uintptr(unsafe.Pointer(&r)))
	return int(r.R), int(r.B)
}

// chatLayout places the controls and arranges the conversation for the size of the window.
func chatLayout() {
	c := &cw
	w, h := c.client()
	if w == 0 || h == 0 {
		return // minimised
	}
	c.mu.Lock()
	files := append([]*pendingFile{}, c.files...)
	c.mu.Unlock()
	pad, btn := c.px(12), c.px(36)
	line := c.px(19)
	boxH := max(btn+c.px(10), c.lines*line+c.px(22))
	c.compose = image.Rect(pad, h-pad-boxH, w-pad, h-pad)
	strip := 0
	if len(files) > 0 {
		strip = c.px(56) + c.px(8)
	}
	noteH := c.px(20)
	head := c.px(60)
	if festive(time.Now()) {
		head += c.px(8) // the lights hang below the header
	}
	c.body = image.Rect(0, head, w, c.compose.Min.Y-noteH-strip-c.px(4))
	x := pad
	for _, f := range files {
		fw := min(c.px(168), (w-2*pad-c.px(6)*(len(files)-1))/len(files))
		f.r = image.Rect(x, c.compose.Min.Y-c.px(8)-c.px(56), x+fw, c.compose.Min.Y-c.px(8))
		f.x = image.Rect(f.r.Max.X-c.px(24), f.r.Min.Y+c.px(4), f.r.Max.X-c.px(4), f.r.Min.Y+c.px(24))
		x += fw + c.px(6)
	}
	by := uintptr(c.compose.Max.Y - c.px(5) - btn)
	left := c.compose.Min.X + c.px(6)
	show := uintptr(swHide)
	if c.shown.MaxFile > 0 {
		show = swShow
		pMoveWindow.Call(c.clip, uintptr(left), by, uintptr(btn), uintptr(btn), 1)
		pMoveWindow.Call(c.camera, uintptr(left+btn), by, uintptr(btn), uintptr(btn), 1)
		left += 2*btn + c.px(4)
	} else {
		left += c.px(6)
	}
	pShowWindow.Call(c.clip, show)
	pShowWindow.Call(c.camera, show)
	right := c.compose.Max.X - c.px(7) - btn
	pMoveWindow.Call(c.send, uintptr(right), by, uintptr(btn), uintptr(btn), 1)
	eh := c.lines * line
	pMoveWindow.Call(c.input, uintptr(left), uintptr(c.compose.Min.Y+(boxH-eh)/2), uintptr(max(10, right-left-c.px(8))), uintptr(eh+c.px(1)), 1)

	hdc, _, _ := pGetDC.Call(c.wnd)
	c.items, c.total = arrange(c.shown.Note, c.shown.typing(), c.shown.Messages, w, c.scale, time.Now(), func(s string, f, width int) (int, int) { return c.measure(hdc, s, f, width) })
	pReleaseDC.Call(c.wnd, hdc)
	if c.stick {
		c.scroll = c.total
	}
	c.clamp()
	fInval.Call(c.wnd, 0, 0)
	for _, b := range []uintptr{c.clip, c.camera, c.send} {
		fInval.Call(b, 0, 0)
	}
}

func (c *chatWin) clamp() {
	most := max(0, c.total-c.body.Dy())
	c.scroll = max(0, min(c.scroll, most))
	c.stick = c.scroll >= most-c.px(40)
}

func (c *chatWin) scrollBy(d int) {
	c.scroll += d
	c.clamp()
	fInval.Call(c.wnd, 0, 0)
}

const dtMessage = 0x10 | 0x2000 | 0x40 | 0x800 // word wrap, break long words like an edit box, expand tabs, no & prefix

func (c *chatWin) measure(hdc uintptr, s string, font, width int) (int, int) {
	r := fRect{0, 0, int32(width), 0}
	o, _, _ := fSelect.Call(hdc, c.fonts[font])
	u, _ := syscall.UTF16FromString(s)
	if len(u) > 1 {
		fDrawTxt.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&r)), dtMessage|0x400) // DT_CALCRECT
	}
	fSelect.Call(hdc, o)
	return int(r.R), int(r.B)
}

// chatPoll fetches the conversation off the UI thread and hands it over with a posted message.
func chatPoll(peek bool) {
	st, err := chatFetch(cw.status(), peek)
	cw.mu.Lock()
	if err != nil {
		cw.pending, cw.pendErr = nil, err.Error()
	} else {
		cw.pending, cw.pendErr = &st, ""
	}
	cw.mu.Unlock()
	if err == nil {
		cw.fetchPictures(st)
	}
	if w := cw.wnd; w != 0 {
		pPostMessage.Call(w, wmChatState, 0, 0)
	}
}

// fetchPictures loads the logo and the pictures of the conversation that are not there yet, one after the other.
func (c *chatWin) fetchPictures(st chatState) {
	s := c.status()
	c.mu.Lock()
	wantLogo := st.Logo && !c.logoFor
	if wantLogo {
		c.logoFor = true
	}
	var want []chatLine
	for _, m := range st.Messages {
		if _, started := c.thumbs[idOf(m)]; showsPicture(m) && !started && c.thumbs != nil {
			c.thumbs[m.File.ID] = nil
			want = append(want, m)
		}
	}
	c.mu.Unlock()
	if !wantLogo && len(want) == 0 {
		return
	}
	go func() {
		if wantLogo {
			if b, err := chatGet(s, "logo", 1<<20); err == nil {
				if im := decodeSmall(b, c.px(110), c.px(30)); im != nil {
					c.mu.Lock()
					c.logo = im
					c.mu.Unlock()
					c.redraw()
				}
			}
		}
		for i := len(want) - 1; i >= 0; i-- { // the newest first: it is the one in view
			f := want[i].File
			b, err := chatGet(s, "file/"+f.ID, f.Size)
			im := (*image.RGBA)(nil)
			if err == nil {
				im = decodeSmall(b, c.px(280), c.px(240))
			}
			c.mu.Lock()
			if im != nil {
				c.thumbs[f.ID] = im
			} else if err != nil {
				delete(c.thumbs, f.ID) // try again with the next look
			}
			c.mu.Unlock()
			c.redraw()
		}
	}()
}

func idOf(m chatLine) string {
	if m.File == nil {
		return ""
	}
	return m.File.ID
}

// decodeSmall reads a picture and makes it small enough for w by h. Pictures of absurd dimensions are left out.
func decodeSmall(b []byte, w, h int) *image.RGBA {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > 80_000_000 {
		return nil
	}
	im, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil
	}
	nw, nh := fit(cfg.Width, cfg.Height, w, h)
	return shrink(im, nw, nh)
}

func chatApply() {
	c := &cw
	c.mu.Lock()
	st, sent := c.pending, c.sentOK
	c.sentOK = false
	c.mu.Unlock()
	if st == nil {
		c.shown.Online = false
		fInval.Call(c.wnd, 0, 0)
		fInval.Call(c.send, 0, 0)
		return
	}
	if !c.have || st.Org != c.shown.Org {
		pSetWindowText.Call(c.wnd, uintptr(unsafe.Pointer(wstr(chatTitle(st.Org)))))
	}
	sig := fmt.Sprint(st.Online, st.Enabled, st.typing(), st.Org, st.Accent, st.MaxFile, st.Note, time.Now().YearDay())
	admin := 0
	for _, m := range st.Messages {
		sig += m.ID
		if m.Read {
			sig += "r"
		}
		if m.Wait {
			sig += "w"
		}
		if m.From == "admin" {
			admin++
		}
	}
	if sig != c.lastSig || !c.have {
		recolor := st.Accent != c.shown.Accent
		c.lastSig, c.shown, c.have = sig, *st, true
		if recolor {
			c.retheme()
		}
		c.stick = c.stick || sent
		chatLayout()
	}
	if c.primed && admin > c.lastAdmin {
		if fg, _, _ := pGetForegroundWnd.Call(); fg != c.wnd {
			fi := flashInfo{Wnd: c.wnd, Flags: 0xE, Count: 4} // FLASHW_TRAY | FLASHW_TIMERNOFG
			fi.Size = uint32(unsafe.Sizeof(fi))
			pFlashWindowEx.Call(uintptr(unsafe.Pointer(&fi)))
		}
	}
	c.lastAdmin, c.primed = admin, true
}

func (c *chatWin) canSend() bool { return c.have && c.shown.Online && c.shown.Enabled }

func (c *chatWin) typed() string {
	n, _, _ := pGetTextLen.Call(c.input)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	pGetWindowText.Call(c.input, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return strings.TrimSpace(strings.ReplaceAll(syscall.UTF16ToString(buf), "\r\n", "\n"))
}

func chatSend() {
	c := &cw
	text := c.typed()
	c.mu.Lock()
	files, busy := append([]*pendingFile{}, c.files...), c.busy != ""
	c.mu.Unlock()
	if busy || text == "" && len(files) == 0 {
		return
	}
	if !c.canSend() {
		c.say("This PC is not connected right now, so nothing can be sent.", "")
		return
	}
	c.say("", "Sending…")
	pEnableWindow.Call(c.input, 0)
	w := c.wnd
	go func() {
		s, err := c.status(), error(nil)
		for i, f := range files {
			t := ""
			if i == len(files)-1 {
				t = text // the text goes with the last file
			}
			if err = chatPostFile(s, f.name, t, f.data); err != nil {
				break
			}
			c.mu.Lock()
			for k, x := range c.files {
				if x == f {
					c.files = append(c.files[:k:k], c.files[k+1:]...)
					break
				}
			}
			c.mu.Unlock()
		}
		if len(files) == 0 {
			err = chatPost(s, text)
		}
		c.mu.Lock()
		c.busy, c.note, c.sentOK = "", "", err == nil
		if err != nil {
			c.note = sentence(err.Error())
		}
		c.mu.Unlock()
		ok := uintptr(0)
		if err == nil {
			ok = 1
		}
		pPostMessage.Call(w, wmChatSent, ok, 0)
		if err == nil {
			chatPoll(false)
		}
	}()
}

func sentence(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// ---- files ----

func (c *chatWin) addFile(name string, data []byte, im image.Image) {
	f := &pendingFile{name: proto.CleanFileName(name), data: data}
	switch {
	case im != nil:
		w, h := fit(im.Bounds().Dx(), im.Bounds().Dy(), c.px(44), c.px(44))
		f.thumb = shrink(im, w, h)
	case proto.ImageKind(data[:min(len(data), 16)]) != "":
		f.thumb = decodeSmall(data, c.px(44), c.px(44))
	}
	c.mu.Lock()
	switch {
	case int64(len(data)) > c.shownMax():
		c.note = fmt.Sprintf("%s is too large (at most %d MB).", f.name, c.shownMax()>>20)
	case len(c.files) >= maxPending:
		c.note = fmt.Sprintf("Up to %d files at a time.", maxPending)
	default:
		c.files = append(c.files, f)
		c.note = ""
	}
	c.mu.Unlock()
	if c.wnd != 0 {
		pPostMessage.Call(c.wnd, wmSize, 0, 0) // makes room for it
	}
}

func (c *chatWin) shownMax() int64 {
	if c.pending != nil {
		return c.pending.MaxFile
	}
	return 0
}

// addPaths reads files from the disk, off the UI thread.
func (c *chatWin) addPaths(paths []string) {
	if c.shown.MaxFile <= 0 {
		return
	}
	limit := c.shown.MaxFile
	go func() {
		for _, p := range paths {
			name := filepath.Base(p)
			fi, err := os.Stat(p)
			var b []byte
			switch {
			case err != nil:
				c.say(name+" cannot be read.", "")
				continue
			case fi.IsDir():
				c.say(name+" is a folder. Put it in a .zip file to send it.", "")
				continue
			case fi.Size() == 0:
				c.say(name+" is empty.", "")
				continue
			case fi.Size() > limit:
				c.say(fmt.Sprintf("%s is too large (at most %d MB).", name, limit>>20), "")
				continue
			}
			if b, err = os.ReadFile(p); err != nil {
				c.say(name+" cannot be read.", "")
				continue
			}
			c.addFile(name, b, nil)
		}
	}()
}

func (c *chatWin) pickFile() {
	buf := make([]uint16, 32<<10)
	of := openFileName{Owner: c.wnd, File: &buf[0], MaxFile: uint32(len(buf)), Title: wstr("Send a file to support"),
		Flags: 0x00080000 | 0x200 | 0x1000 | 0x800 | 0x8 | 0x4} // explorer style, several files, must exist, keep the current folder
	of.Size = uint32(unsafe.Sizeof(of))
	r, _, _ := pOpenName.Call(uintptr(unsafe.Pointer(&of)))
	runtime.KeepAlive(buf)
	pSetFocus.Call(c.input)
	if r == 0 {
		return
	}
	var parts []string
	for i := 0; i < len(buf) && buf[i] != 0; {
		s := syscall.UTF16ToString(buf[i:])
		parts = append(parts, s)
		i += len(syscall.StringToUTF16(s))
	}
	if len(parts) > 1 { // the folder first, then the names
		for i := range parts[1:] {
			parts[i+1] = filepath.Join(parts[0], parts[i+1])
		}
		parts = parts[1:]
	}
	c.addPaths(parts)
}

func dropPaths(h uintptr) []string {
	n, _, _ := pDragQuery.Call(h, 0xFFFFFFFF, 0, 0)
	var out []string
	for i := uintptr(0); i < n && i < 20; i++ {
		l, _, _ := pDragQuery.Call(h, i, 0, 0)
		b := make([]uint16, l+1)
		pDragQuery.Call(h, i, uintptr(unsafe.Pointer(&b[0])), l+1)
		out = append(out, syscall.UTF16ToString(b))
	}
	return out
}

// pasteFile takes a picture or files from the clipboard. It returns false when there is only text.
func (c *chatWin) pasteFile() bool {
	if c.shown.MaxFile <= 0 {
		return false
	}
	has := func(f uintptr) bool { r, _, _ := pHasClip.Call(f); return r != 0 }
	if has(13) || !has(15) && !has(2) { // text wins: Office offers a picture of copied text as well
		return false
	}
	if r, _, _ := pOpenClip.Call(c.wnd); r == 0 {
		return false
	}
	defer pCloseClip.Call()
	if h, _, _ := pGetClip.Call(15); h != 0 { // CF_HDROP
		c.addPaths(dropPaths(h))
		return true
	}
	bmp, _, _ := pGetClip.Call(2) // CF_BITMAP
	if bmp == 0 {
		return false
	}
	var bm struct {
		Type, W, H, WB int32
		Planes, Bits   uint16
		Data           uintptr
	}
	pGetObject.Call(bmp, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	src, _, _ := fCompDC.Call(0)
	old, _, _ := fSelect.Call(src, bmp)
	im := grab(src, 0, 0, int(bm.W), int(bm.H))
	fSelect.Call(src, old)
	fDelDC.Call(src)
	if im == nil {
		return false
	}
	c.addPicture("Pasted picture", im)
	return true
}

// addPicture packs a picture and lets the person see it before it is sent.
func (c *chatWin) addPicture(name string, im *image.RGBA) {
	c.say("", "Preparing the picture…")
	limit := c.shown.MaxFile
	go func() {
		var b bytes.Buffer
		ext := ".png"
		if (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, im) != nil || int64(b.Len()) > min(limit, 8<<20) { // photos and very large desktops
			b.Reset()
			ext = ".jpg"
			_ = jpeg.Encode(&b, im, &jpeg.Options{Quality: 88})
		}
		c.say("", "")
		c.addFile(name+ext, b.Bytes(), im)
	}()
}

// grab copies a part of a device context into a picture.
func grab(src uintptr, x, y, w, h int) *image.RGBA {
	if w <= 0 || h <= 0 || w*h > 200_000_000 {
		return nil
	}
	dc, bmp, p := newDIB(w, h)
	if bmp == 0 {
		return nil
	}
	old, _, _ := fSelect.Call(dc, bmp)
	r, _, _ := fBitBlt.Call(dc, 0, 0, uintptr(w), uintptr(h), src, uintptr(x), uintptr(y), 0x40CC0020) // SRCCOPY | CAPTUREBLT
	pGdiFlush.Call()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(p.b); i += 4 {
		im.Pix[i], im.Pix[i+1], im.Pix[i+2], im.Pix[i+3] = p.b[i+2], p.b[i+1], p.b[i], 255
	}
	fSelect.Call(dc, old)
	fDelObj.Call(bmp)
	fDelDC.Call(dc)
	if r == 0 {
		return nil
	}
	return im
}

// newDIB makes a bitmap whose pixels this program can write directly.
func newDIB(w, h int) (dc, bmp uintptr, p pixels) {
	bi := bitmapInfo{Width: int32(w), Height: int32(-h), Planes: 1, Bits: 32}
	bi.Size = 40
	var bits unsafe.Pointer
	dc, _, _ = fCompDC.Call(0)
	bmp, _, _ = pCreateDIB.Call(dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		fDelDC.Call(dc)
		return 0, 0, pixels{}
	}
	return dc, bmp, pixels{unsafe.Slice((*byte)(bits), w*h*4), w, h}
}

// takeShot photographs all screens. The window has stepped aside a moment before (see the camera button).
func (c *chatWin) takeShot() {
	m := func(i uintptr) int { r, _, _ := pMetrics.Call(i); return int(int32(r)) }
	x, y, w, h := m(76), m(77), m(78), m(79) // the virtual screen
	dc, _, _ := pGetDC.Call(0)
	im := grab(dc, x, y, w, h)
	pReleaseDC.Call(0, dc)
	pShowWindow.Call(c.wnd, swShow)
	pSetForegroundWnd.Call(c.wnd)
	pSetFocus.Call(c.input)
	if im == nil {
		c.say("Windows did not allow a picture of the screen.", "")
		return
	}
	c.addPicture("Screen "+time.Now().Format("2006-01-02 15.04.05"), im)
}

func downloadsDir() string {
	id := syscall.GUID{Data1: 0x374DE290, Data2: 0x123F, Data3: 0x4565, Data4: [8]byte{0x91, 0x64, 0x39, 0xC4, 0x92, 0x5E, 0x46, 0x7B}}
	var p *uint16
	if r, _, _ := pKnownFolder.Call(uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&p))); r == 0 && p != nil {
		s := syscall.UTF16ToString(unsafe.Slice(p, 1024)[:wlen(p)])
		pTaskFree.Call(uintptr(unsafe.Pointer(p)))
		return s
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "Downloads")
}

func wlen(p *uint16) int {
	n := 0
	for n < 1023 && *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return n
}

// writeNew writes a file under a name that is still free and marks it as coming from another computer, so that Windows
// asks before it runs a program.
func writeNew(dir, name string, data []byte) (string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; i < 200; i++ {
		p := filepath.Join(dir, name)
		if i > 1 {
			p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if os.IsExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(p)
			return "", err
		}
		_ = os.WriteFile(p+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o600)
		return p, nil
	}
	return "", os.ErrExist
}

// openFile shows a picture in the PC's picture viewer, or saves a file in Downloads and shows it there. Helm never opens
// a file that is not a picture.
func (c *chatWin) openFile(m chatLine, save bool) {
	f := m.File
	c.say("", "Fetching "+f.Name+"…")
	go func() {
		b, err := chatGet(c.status(), "file/"+f.ID, f.Size)
		if err != nil {
			c.say(sentence(err.Error()), "")
			return
		}
		if kind := proto.ImageKind(b[:min(16, len(b))]); kind != "" && !save {
			dir := filepath.Join(os.TempDir(), "Helm chat", f.ID)
			p := filepath.Join(dir, pictureName(f.Name, kind))
			if err = os.MkdirAll(dir, 0o700); err == nil {
				err = os.WriteFile(p, b, 0o600)
			}
			if err == nil {
				pShellEx.Call(0, uintptr(unsafe.Pointer(wstr("open"))), uintptr(unsafe.Pointer(wstr(p))), 0, 0, swShow)
				c.say("", "")
				return
			}
		}
		p, err := writeNew(downloadsDir(), f.Name, b)
		if err != nil {
			c.say("The file could not be saved in Downloads.", "")
			return
		}
		c.say("Saved in Downloads: "+filepath.Base(p), "")
		cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"))
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + p + `"`} // a file name cannot contain quotes
		if cmd.Start() == nil {
			go cmd.Wait()
		}
	}()
}

func (c *chatWin) copyText(s string) {
	u, err := syscall.UTF16FromString(strings.ReplaceAll(s, "\n", "\r\n"))
	if err != nil {
		return
	}
	if r, _, _ := pOpenClip.Call(c.wnd); r == 0 {
		return
	}
	defer pCloseClip.Call()
	pEmptyClip.Call()
	h, _, _ := pGlobalAlloc.Call(2, uintptr(len(u)*2))
	if h == 0 {
		return
	}
	r1, _, _ := pGlobalLock.Call(h)
	if r1 == 0 {
		return
	}
	copy(unsafe.Slice(*(**uint16)(unsafe.Pointer(&r1)), len(u)), u)
	pGlobalUnlock.Call(h)
	pSetClip.Call(13, h)
}

// ---- drawing ----

type chatPainter struct {
	*chatWin
	dc uintptr
	p  pixels
}

func (c *chatPainter) text(s string, r image.Rectangle, font int, col rgba, flags uintptr) {
	u, err := syscall.UTF16FromString(s)
	if err != nil || len(u) < 2 {
		return
	}
	pr := fRect{int32(r.Min.X), int32(r.Min.Y), int32(r.Max.X), int32(r.Max.Y)}
	o, _, _ := fSelect.Call(c.dc, c.fonts[font])
	fTxtColor.Call(c.dc, colorRef(col))
	fDrawTxt.Call(c.dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&pr)), flags|0x800)
	fSelect.Call(c.dc, o)
	pGdiFlush.Call() // the text must be in the picture before the next shape
}

const (
	tLine   = 0x20 | 0x4 | 0x8000 // one line, centred up and down, … at the end
	tRight  = 2
	tCenter = 1
)

// name writes a file name on one line. A long one is shortened in the middle, so that its ending stays visible.
func (c *chatPainter) name(s string, r image.Rectangle, font int, col rgba) {
	if w, _ := c.measure(c.dc, s, font, 1<<20); w > r.Dx() {
		n := []rune(s)
		tail := min(len(n)/2, 9)
		for keep := len(n) - tail - 1; keep > 0; keep-- {
			s = strings.TrimRight(string(n[:keep]), " ") + "…" + string(n[len(n)-tail:])
			if w, _ = c.measure(c.dc, s, font, 1<<20); w <= r.Dx() {
				break
			}
		}
	}
	c.text(s, r, font, col, tLine)
}

func (c *chatWin) paint(hwnd uintptr) {
	var ps fPaint
	hdc, _, _ := fBeginP.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer fEndP.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	w, h := c.client()
	if w <= 0 || h <= 0 {
		return
	}
	dc, bmp, px := newDIB(w, h)
	if bmp == 0 {
		return
	}
	old, _, _ := fSelect.Call(dc, bmp)
	defer func() { fSelect.Call(dc, old); fDelObj.Call(bmp); fDelDC.Call(dc) }()
	fBkMode.Call(dc, 1)
	c.draw(&chatPainter{c, dc, px}, w, h)
	pGdiFlush.Call()
	fBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), dc, 0, 0, 0x00CC0020)
}

func (c *chatWin) draw(g *chatPainter, w, h int) {
	t := c.theme
	c.mu.Lock()
	files := append([]*pendingFile{}, c.files...)
	note, busy, pendErr, logo := c.note, c.busy, c.pendErr, c.logo
	thumbs := map[string]*image.RGBA{}
	for k, v := range c.thumbs {
		thumbs[k] = v
	}
	c.mu.Unlock()
	g.p.fill(image.Rect(0, 0, w, h), t.bg)

	// the conversation; the header and the box are drawn over what sticks out
	top := c.body.Min.Y - c.scroll
	if c.total < c.body.Dy() {
		top = c.body.Min.Y
	}
	for _, it := range c.items {
		mv := func(r image.Rectangle) image.Rectangle { return r.Add(image.Pt(0, top)) }
		if r := mv(it.metaR); r.Max.Y > c.body.Min.Y && r.Min.Y < c.body.Max.Y {
			switch {
			case it.note != "":
				g.text(it.note, r, cfSmall, t.muted, 0x10|tCenter)
			case it.typing != "":
				g.text(it.typing, r, cfSmall, t.accent, tLine)
			case it.day != "":
				g.text(it.day, r, cfSmall, t.muted, tLine|tCenter)
			case it.mine:
				g.text(it.meta, r, cfSmall, t.muted, tLine|tRight)
			case it.meta != "":
				g.text(it.meta, r, cfSmall, t.muted, tLine)
			}
		}
		b := mv(it.bubble)
		if it.day != "" || it.note != "" || it.typing != "" || b.Max.Y <= c.body.Min.Y || b.Min.Y >= c.body.Max.Y {
			continue
		}
		rad, tail := float64(c.px(14)), float64(c.px(4))
		k := corners{rad, rad, rad, tail}
		bg := t.panel
		if it.mine {
			k = corners{rad, rad, tail, rad}
			bg = t.mine
			g.p.round(b, k, bg)
		} else {
			g.p.round(b, k, t.line)
			in := b.Inset(1)
			g.p.round(in, corners{rad - 1, rad - 1, rad - 1, tail - 1}, bg)
		}
		if !it.pic.Empty() {
			r := mv(it.pic)
			pk := k
			if it.msg.Text != "" {
				pk[2], pk[3] = 0, 0
			}
			g.p.round(r, pk, t.hover)
			if im := thumbs[it.msg.File.ID]; im != nil {
				g.p.picture(im, centered(im.Rect, r), pk)
			} else {
				g.text("Loading…", r, cfSmall, t.muted, tLine|tCenter)
			}
		}
		if !it.file.Empty() {
			c.drawFile(g, mv(it.file), it.msg.File, bg)
		}
		if it.msg.Text != "" {
			g.text(it.msg.Text, mv(it.text), cfText, t.text, dtMessage)
		}
	}
	if len(c.shown.Messages) == 0 && c.have {
		m := image.Rect(c.px(40), c.body.Min.Y, w-c.px(40), c.body.Max.Y)
		mid := (m.Min.Y + m.Max.Y) / 2
		s := c.px(40)
		g.p.icon("helm", image.Rect(w/2-s/2, mid-c.px(70), w/2+s/2, mid-c.px(70)+s), t.accent)
		g.text("How can we help?", image.Rect(m.Min.X, mid-c.px(20), m.Max.X, mid+c.px(6)), cfTitle, t.text, tLine|tCenter)
		g.text("Write to the person who looks after this PC. You can also send a file or a picture of your screen.", image.Rect(m.Min.X, mid+c.px(12), m.Max.X, mid+c.px(80)), cfText, t.muted, 0x10|tCenter)
	}
	if bar := c.thumbBar(); !bar.Empty() {
		g.p.round(bar, allCorners(float64(bar.Dx())/2), mix(t.bg, t.muted, .55))
	}

	// header
	hd := image.Rect(0, 0, w, c.px(60))
	g.p.fill(image.Rect(0, 0, w, c.body.Min.Y), t.bg)
	g.p.fill(hd, t.bar)
	g.p.fill(image.Rect(0, hd.Max.Y-1, w, hd.Max.Y), t.line)
	x := c.px(16)
	if logo != nil {
		r := image.Rect(x, 0, x+logo.Rect.Dx(), hd.Max.Y)
		g.p.picture(logo, centered(logo.Rect, r), corners{})
		x = r.Max.X + c.px(12)
	} else {
		s := c.px(30)
		g.p.icon("helm", image.Rect(x, (hd.Max.Y-s)/2, x+s, (hd.Max.Y-s)/2+s), t.accent)
		x += s + c.px(12)
	}
	g.text(chatTitle(c.shown.Org), image.Rect(x, c.px(9), w-c.px(16), c.px(32)), cfTitle, t.text, tLine)
	dot, state := t.muted, "Connecting…"
	switch {
	case pendErr != "":
		dot, state = t.bad, sentence(pendErr)
	case c.have && !c.shown.Enabled:
		state = "Chat is turned off for this PC"
	case c.have && !c.shown.Online:
		dot, state = t.bad, "Not connected right now"
	case c.have && c.shown.typing() != "":
		dot, state = t.ok, c.shown.typing()
	case c.have:
		dot, state = t.ok, "Connected"
	}
	g.p.disc(float64(x+c.px(4)), float64(c.px(42)), float64(c.px(4)), dot)
	g.text(state, image.Rect(x+c.px(14), c.px(33), w-c.px(16), c.px(51)), cfSmall, t.muted, tLine)
	if festive(time.Now()) { // the string of lights, as on the card above the taskbar
		for i, lx := 0, c.px(10); lx < w; i, lx = i+1, lx+c.px(24) {
			l := festiveLights[i%len(festiveLights)]
			g.p.disc(float64(lx), float64(hd.Max.Y+c.px(3)), float64(c.px(6))/2, rgba{uint8(l[0]), uint8(l[1]), uint8(l[2]), 255})
		}
	}

	// everything below the conversation
	g.p.fill(image.Rect(0, c.body.Max.Y, w, h), t.bg)
	line, col := busy, t.muted
	if line == "" {
		line = note
		if note != "" && !strings.HasPrefix(note, "Saved") {
			col = t.bad
		}
	}
	g.text(line, image.Rect(c.px(18), c.body.Max.Y, w-c.px(18), c.body.Max.Y+c.px(20)), cfSmall, col, tLine)
	for _, f := range files {
		g.p.box(f.r, float64(c.px(10)), t.panel, t.line, max(1, c.px(1)))
		in := image.Rect(f.r.Min.X+c.px(6), f.r.Min.Y+c.px(6), f.r.Min.X+c.px(50), f.r.Max.Y-c.px(6))
		if f.thumb != nil {
			g.p.picture(f.thumb, centered(f.thumb.Rect, in), allCorners(float64(c.px(4))))
		} else {
			g.p.icon("file", in.Inset(c.px(9)), t.accent)
		}
		g.name(f.name, image.Rect(in.Max.X+c.px(6), f.r.Min.Y+c.px(8), f.x.Min.X, f.r.Min.Y+c.px(28)), cfSmall, t.text)
		g.text(sizeText(int64(len(f.data))), image.Rect(in.Max.X+c.px(6), f.r.Min.Y+c.px(28), f.r.Max.X-c.px(6), f.r.Max.Y-c.px(8)), cfSmall, t.muted, tLine)
		g.p.icon("close", f.x.Inset(c.px(1)), t.muted)
	}
	border := t.line
	if f, _, _ := user32t.NewProc("GetFocus").Call(); f == c.input {
		border = t.accent
	}
	g.p.box(c.compose, float64(c.px(14)), t.panel, border, max(1, c.px(1)))
}

func (c *chatWin) drawFile(g *chatPainter, r image.Rectangle, f *proto.ChatFile, bg rgba) {
	t := c.theme
	ic := image.Rect(r.Min.X+c.px(10), r.Min.Y+c.px(10), r.Min.X+c.px(48), r.Min.Y+c.px(48))
	g.p.round(ic, allCorners(float64(c.px(9))), mix(bg, t.accent, .22))
	if tag := fileTag(f.Name); tag != "" {
		g.text(tag, ic, cfSmall, t.text, tLine|tCenter)
	} else {
		g.p.icon("file", ic.Inset(c.px(8)), t.text)
	}
	g.name(f.Name, image.Rect(ic.Max.X+c.px(10), r.Min.Y+c.px(9), r.Max.X-c.px(40), r.Min.Y+c.px(30)), cfBold, t.text)
	g.text(sizeText(f.Size), image.Rect(ic.Max.X+c.px(10), r.Min.Y+c.px(29), r.Max.X-c.px(40), r.Min.Y+c.px(48)), cfSmall, t.muted, tLine)
	s := c.px(20)
	g.p.icon("save", image.Rect(r.Max.X-c.px(12)-s, r.Min.Y+(r.Dy()-s)/2, r.Max.X-c.px(12), r.Min.Y+(r.Dy()-s)/2+s), t.accent)
}

func centered(im, r image.Rectangle) image.Rectangle {
	p := image.Pt(r.Min.X+(r.Dx()-im.Dx())/2, r.Min.Y+(r.Dy()-im.Dy())/2)
	return image.Rectangle{Min: p, Max: p.Add(im.Size())}
}

// thumbBar is the handle of the scroll bar, or nothing when everything fits.
func (c *chatWin) thumbBar() image.Rectangle {
	if c.total <= c.body.Dy() || c.body.Dy() <= 0 {
		return image.Rectangle{}
	}
	room := c.body.Dy() - c.px(16)
	h := max(c.px(32), room*c.body.Dy()/c.total)
	y := c.body.Min.Y + c.px(12) + (room-h)*c.scroll/max(1, c.total-c.body.Dy())
	return image.Rect(c.body.Max.X-c.px(8), y, c.body.Max.X-c.px(3), y+h)
}

func (c *chatWin) drawButton(d *drawItem) {
	w, h := int(d.Rc.R-d.Rc.L), int(d.Rc.B-d.Rc.T)
	dc, bmp, p := newDIB(w, h)
	if bmp == 0 {
		return
	}
	old, _, _ := fSelect.Call(dc, bmp)
	t := c.theme
	p.fill(image.Rect(0, 0, w, h), t.panel)
	full := image.Rect(0, 0, w, h)
	name, ink := map[uint32]string{idSendBtn: "send", idClip: "clip", idCamera: "camera"}[d.ID], t.muted
	on := c.hover == d.Wnd || d.State&1 != 0
	switch {
	case d.ID == idSendBtn:
		ink = t.ink
		bg := t.accent
		if c.mu.Lock(); !c.canSend() || c.busy != "" {
			bg, ink = t.hover, t.muted
		} else if on {
			bg = mix(bg, t.text, .15)
		}
		c.mu.Unlock()
		p.disc(float64(w)/2, float64(h)/2, float64(w)/2-1, bg)
	case on:
		p.round(full.Inset(c.px(1)), allCorners(float64(c.px(9))), t.hover)
		ink = t.text
	}
	if d.State&0x10 != 0 && d.State&0x200 == 0 { // reached with the keyboard: show where we are
		in := full.Inset(c.px(1))
		p.round(in, allCorners(float64(in.Dx())/2), t.text)
		p.round(in.Inset(c.px(2)), allCorners(float64(in.Dx())/2), mix(t.panel, t.accent, .9))
		ink = t.ink
	}
	p.icon(name, full.Inset(c.px(8)), ink)
	fBitBlt.Call(d.Dc, uintptr(d.Rc.L), uintptr(d.Rc.T), uintptr(w), uintptr(h), dc, 0, 0, 0x00CC0020)
	fSelect.Call(dc, old)
	fDelObj.Call(bmp)
	fDelDC.Call(dc)
}

// ---- mouse and messages ----

// itemAt returns the message whose picture, file or bubble is at a point of the window.
func (c *chatWin) itemAt(x, y int) (it chatItem, onFile bool, ok bool) {
	pt := image.Pt(x, y)
	if !pt.In(c.body) {
		return
	}
	top := c.body.Min.Y
	if c.total >= c.body.Dy() {
		top -= c.scroll
	}
	pt.Y -= top
	for _, i := range c.items {
		if i.day == "" && pt.In(i.bubble) {
			return i, pt.In(i.pic) || pt.In(i.file), true
		}
	}
	return
}

func (c *chatWin) menuFor(it chatItem) {
	m, _, _ := pCreatePopupMenu.Call()
	defer pDestroyMenu.Call(m)
	add := func(id uintptr, s string) { pAppendMenu.Call(m, mfString, id, uintptr(unsafe.Pointer(wstr(s)))) }
	if it.msg.Text != "" {
		add(1, "Copy text")
	}
	if it.msg.File != nil {
		if it.msg.File.Image != "" {
			add(2, "Open picture")
		}
		add(3, "Save in Downloads")
	}
	var p point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
	cmd, _, _ := pTrackPopupMenu.Call(m, tpmReturnCmd|tpmRightButton, uintptr(p.X), uintptr(p.Y), 0, c.wnd, 0)
	switch cmd {
	case 1:
		c.copyText(it.msg.Text)
	case 2:
		c.openFile(it.msg, false)
	case 3:
		c.openFile(it.msg, true)
	}
}

func (c *chatWin) cursor(hand bool) {
	id := uintptr(32512)
	if hand {
		id = 32649
	}
	cur, _, _ := fLoadCur.Call(0, id)
	fSetCur.Call(cur)
}

func chatWndProc(hwnd, m, wp, lp uintptr) uintptr {
	c := &cw
	x, y := int(int16(lp)), int(int16(lp>>16))
	switch uint32(m) {
	case wmSize:
		if c.send != 0 {
			chatLayout()
		}
		return 0
	case wmEraseBg:
		return 1
	case wmPaint:
		c.paint(hwnd)
		return 0
	case wmMinMax:
		mm := *(**[10]int32)(unsafe.Pointer(&lp))
		mm[6], mm[7] = int32(c.px(340)), int32(c.px(420))
		return 0
	case wmDrawItem:
		c.drawButton(*(**drawItem)(unsafe.Pointer(&lp)))
		return 1
	case wmCtlEdit, wmCtlStatic: // a disabled box asks as if it were a label
		fTxtColor.Call(wp, colorRef(c.theme.text))
		gdi32f.NewProc("SetBkColor").Call(wp, colorRef(c.theme.panel))
		return c.brush
	case wmSettingChg:
		c.retheme()
		pSendMessage.Call(c.input, wmSetFont, c.fonts[cfText], 1)
		chatLayout()
		return 0
	case wmActivate:
		if uint16(wp) != 0 {
			pSetFocus.Call(c.input)
			go chatPoll(false) // now the messages have been seen
		}
		return 0
	case wmCommand:
		switch wp & 0xFFFF {
		case idSendBtn:
			chatSend()
		case idClip:
			c.pickFile()
		case idCamera:
			pShowWindow.Call(hwnd, swHide) // step aside, and give the desktop a moment to redraw
			pSetTimer.Call(hwnd, timerShot, 350, 0)
		case idInput:
			if wp>>16 == enChange {
				if l, _, _ := pSendMessage.Call(c.input, 0x000E, 0, 0); l > 0 && time.Since(c.told) > 3*time.Second { // WM_GETTEXTLENGTH
					c.told = time.Now()
					go chatTellTyping(cw.status())
				}
				n, _, _ := pSendMessage.Call(c.input, emGetLineCount, 0, 0)
				if l := max(1, min(5, int(n))); l != c.lines {
					c.lines = l
					chatLayout()
					pSendMessage.Call(c.input, 0x00B7, 0, 0) // EM_SCROLLCARET
				}
			}
		}
		return 0
	case wmTimer:
		switch wp {
		case timerChat:
			fg, _, _ := pGetForegroundWnd.Call()
			go chatPoll(fg != hwnd)
		case timerShot:
			pKillTimer.Call(hwnd, timerShot)
			c.takeShot()
		}
		return 0
	case wmChatState:
		chatApply()
		return 0
	case wmChatDraw:
		fInval.Call(hwnd, 0, 0)
		fInval.Call(c.send, 0, 0)
		return 0
	case wmChatSent:
		pEnableWindow.Call(c.input, 1)
		if wp == 1 {
			pSetWindowText.Call(c.input, uintptr(unsafe.Pointer(wstr(""))))
			c.lines = 1
		}
		chatLayout()
		pSetFocus.Call(c.input)
		return 0
	case wmWheel:
		c.scrollBy(-int(int16(wp>>16)) * c.px(72) / 120)
		return 0
	case wmMouseMove:
		if c.dragging {
			bar := c.thumbBar()
			room := max(1, c.body.Dy()-c.px(16)-bar.Dy())
			c.scroll = c.dragFrom + (y-c.drag)*(c.total-c.body.Dy())/room
			c.scrollBy(0)
			return 0
		}
		_, onFile, _ := c.itemAt(x, y)
		hand := onFile
		c.mu.Lock()
		for _, f := range c.files {
			hand = hand || image.Pt(x, y).In(f.r)
		}
		c.mu.Unlock()
		c.cursor(hand)
		return 0
	case wmLDown:
		if bar := c.thumbBar(); !bar.Empty() && x >= c.body.Max.X-c.px(14) && image.Pt(x, y).In(c.body) {
			if y < bar.Min.Y || y > bar.Max.Y { // beside the handle: go there
				c.scroll = (y - c.body.Min.Y) * c.total / c.body.Dy()
				c.scroll -= c.body.Dy() / 2
				c.scrollBy(0)
			}
			c.dragging, c.drag, c.dragFrom = true, y, c.scroll
			pSetCapture.Call(hwnd)
			return 0
		}
		pSetFocus.Call(c.input)
		return 0
	case wmLUp:
		if c.dragging {
			c.dragging = false
			pReleaseCapture.Call()
			return 0
		}
		c.mu.Lock()
		var open *pendingFile
		removed := false
		for i, f := range c.files {
			if c.busy == "" && image.Pt(x, y).In(f.x) {
				c.files = append(c.files[:i:i], c.files[i+1:]...)
				removed = true
				break
			} else if image.Pt(x, y).In(f.r) && f.thumb != nil {
				open = f
			}
		}
		c.mu.Unlock()
		if removed {
			chatLayout()
			return 0
		}
		if open != nil { // look at the picture before sending it
			kind := proto.ImageKind(open.data[:min(16, len(open.data))])
			dir := filepath.Join(os.TempDir(), "Helm chat")
			p := filepath.Join(dir, "Preview "+pictureName(open.name, kind))
			if kind != "" && os.MkdirAll(dir, 0o700) == nil && os.WriteFile(p, open.data, 0o600) == nil {
				pShellEx.Call(0, uintptr(unsafe.Pointer(wstr("open"))), uintptr(unsafe.Pointer(wstr(p))), 0, 0, swShow)
			}
			return 0
		}
		if it, onFile, ok := c.itemAt(x, y); ok && onFile {
			c.openFile(it.msg, false)
		}
		return 0
	case wmRUp:
		if it, _, ok := c.itemAt(x, y); ok {
			c.menuFor(it)
		}
		return 0
	case wmDropFiles:
		c.addPaths(dropPaths(wp))
		pDragFinish.Call(wp)
		return 0
	case wmClose:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pKillTimer.Call(hwnd, timerChat)
		c.wnd, c.input, c.send, c.clip, c.camera, c.tip, c.items = 0, 0, 0, 0, 0, 0, nil
		for i, f := range c.fonts {
			fDelObj.Call(f)
			c.fonts[i] = 0
		}
		c.mu.Lock()
		c.files, c.thumbs, c.pending = nil, map[string]*image.RGBA{}, nil
		c.mu.Unlock()
		_ = os.RemoveAll(filepath.Join(os.TempDir(), "Helm chat")) // pictures that were opened; one that is still in use stays
		if c.standalone {
			pPostQuitMessage.Call(0)
		}
		return 0 // otherwise the tray owns the message loop; do not quit it
	}
	r, _, _ := pDefWindowProc.Call(hwnd, m, wp, lp)
	return r
}

func keyDown(k uintptr) bool { r, _, _ := pGetKeyState.Call(k); return int16(r) < 0 }

// chatEditProc is the box to write in: Enter sends, Shift+Enter starts a new line, and pictures can be pasted.
func chatEditProc(hwnd, m, wp, lp uintptr) uintptr {
	c := &cw
	call := func() uintptr {
		r, _, _ := pCallWindowProc.Call(c.oldEdit, hwnd, m, wp, lp)
		return r
	}
	switch uint32(m) {
	case 0x0087: // WM_GETDLGCODE: all keys come here
		return call() | 4
	case wmKeyDown:
		switch {
		case wp == 0x0D && !keyDown(0x10):
			chatSend()
			return 0
		case wp == 0x09:
			next := []uintptr{c.clip, c.camera, c.send}
			i := 0
			if keyDown(0x10) {
				i = 2
			}
			if c.shown.MaxFile <= 0 {
				i = 2
			}
			pSetFocus.Call(next[i])
			return 0
		case wp == 0x21 || wp == 0x22: // page up, page down: the conversation
			d := c.body.Dy() * 8 / 10
			if wp == 0x21 {
				d = -d
			}
			c.scrollBy(d)
			return 0
		case wp == 'A' && keyDown(0x11) && !keyDown(0x12):
			pSendMessage.Call(hwnd, emSetSel, 0, ^uintptr(0))
			return 0
		}
	case wmChar:
		if wp == 1 || wp == 9 || (wp == 0x0D || wp == 0x0A) && !keyDown(0x10) {
			return 0
		}
	case wmPaste:
		if c.pasteFile() {
			return 0
		}
	case wmWheel:
		pSendMessage.Call(c.wnd, m, wp, lp)
		return 0
	case wmSetFocus, wmKillFocus:
		fInval.Call(c.wnd, 0, 0)
	case wmPaint: // the hint while the box is empty
		r := call()
		if n, _, _ := pGetTextLen.Call(hwnd); n == 0 {
			dc, _, _ := pGetDC.Call(hwnd)
			var rc fRect
			pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
			o, _, _ := fSelect.Call(dc, c.fonts[cfText])
			fBkMode.Call(dc, 1)
			fTxtColor.Call(dc, colorRef(c.theme.muted))
			rc.L += int32(c.px(2))
			u := syscall.StringToUTF16("Write a message")
			fDrawTxt.Call(dc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&rc)), 0x8020)
			fSelect.Call(dc, o)
			pReleaseDC.Call(hwnd, dc)
		}
		return r
	}
	return call()
}

// chatBtnProc lights a button up while the mouse is over it.
func chatBtnProc(hwnd, m, wp, lp uintptr) uintptr {
	c := &cw
	switch uint32(m) {
	case wmMouseMove:
		if c.hover != hwnd {
			c.hover = hwnd
			tm := struct {
				Size, Flags uint32
				Wnd         uintptr
				Time        uint32
			}{Flags: 2, Wnd: hwnd} // TME_LEAVE
			tm.Size = uint32(unsafe.Sizeof(tm))
			pTrackMouse.Call(uintptr(unsafe.Pointer(&tm)))
			fInval.Call(hwnd, 0, 0)
		}
	case wmMouseLeave:
		c.hover = 0
		fInval.Call(hwnd, 0, 0)
	case wmWheel:
		pSendMessage.Call(c.wnd, m, wp, lp)
		return 0
	}
	r, _, _ := pCallWindowProc.Call(c.oldBtn, hwnd, m, wp, lp)
	return r
}

// chatNotifyUser is only needed where the service runs outside the user's session; on Windows the tray handles it.
func (a *Agent) chatNotifyUser(string) {}

func (a *Agent) chatLauncher(bool) {}

// RunChat is `helm-agent chat`: open the chat from a command line or shortcut. The tray shows it; without a tray the
// window runs in this process until it is closed.
func RunChat(args []string) int {
	s, err := readTrayStatus()
	if err != nil {
		messageBox("Helm Agent", "The Helm agent is not running on this PC.")
		return 1
	}
	if w, _, _ := pFindWindow.Call(uintptr(unsafe.Pointer(wstr("HelmAgentTray"))), 0); w != 0 {
		var pid uint32
		pThreadProc.Call(w, uintptr(unsafe.Pointer(&pid)))
		pAllowFg.Call(uintptr(pid))
		if r, _, _ := pPostMessage.Call(w, wmChatShow, 0, 0); r != 0 {
			return 0
		}
	}
	runtime.LockOSThread()
	fSetDpi.Call()
	cw.st, cw.standalone = s, true
	showChatWindow()
	if cw.wnd == 0 {
		time.Sleep(time.Second) // the browser is starting
		return 0
	}
	messageLoop()
	return 0
}
