package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"helm/internal/ws"
)

var (
	versionDLL = syscall.NewLazyDLL("version.dll")

	procForegroundWindow = user32.NewProc("GetForegroundWindow")
	procWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procWindowClass      = user32.NewProc("GetClassNameW")
	procFindWindowEx     = user32.NewProc("FindWindowExW")
	procImageName        = kernel32.NewProc("QueryFullProcessImageNameW")
	procVersionSize      = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procVersionInfo      = versionDLL.NewProc("GetFileVersionInfoW")
	procVersionValue     = versionDLL.NewProc("VerQueryValueW")
)

func (a *Agent) focusNow(ctx context.Context) (Focus, error) { return a.focus.get(ctx) }

// runFocusHelper reports the app in use to the service. Windows answers only for the desktop the thread is attached to, so it
// follows the desktop that receives input.
func runFocusHelper(c *ws.Conn) {
	runtime.LockOSThread()
	var at uintptr
	name := ""
	tellFocus(c, func() (Focus, bool) {
		h, desk := inputDesktop()
		if h == 0 {
			return Focus{}, false
		}
		if at != 0 && desk == name {
			procCloseDesktop.Call(h)
		} else if r, _, _ := procSetThreadDesktop.Call(h); r == 0 {
			procCloseDesktop.Call(h)
			return Focus{}, false
		} else {
			if at != 0 {
				procCloseDesktop.Call(at)
			}
			at, name = h, desk
		}
		return activeApp(name), true
	})
}

// activeApp looks up the app whose window is active on the desktop named desk.
func activeApp(desk string) Focus {
	if desk != "" && !strings.EqualFold(desk, "Default") {
		return Focus{Secure: true} // Winlogon: sign-in, lock screen, or a question about administrator rights
	}
	w, _, _ := procForegroundWindow.Call()
	if w == 0 {
		return Focus{}
	}
	var buf [256]uint16
	n, _, _ := procWindowClass.Call(w, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	switch syscall.UTF16ToString(buf[:n]) {
	case "Progman", "WorkerW":
		return Focus{App: "Desktop"}
	case "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
		return Focus{App: "Taskbar"}
	}
	exe := windowProgram(w)
	if strings.EqualFold(filepath.Base(exe), "ApplicationFrameHost.exe") { // the frame around a Store app
		class, _ := syscall.UTF16PtrFromString("Windows.UI.Core.CoreWindow")
		if in, _, _ := procFindWindowEx.Call(w, 0, uintptr(unsafe.Pointer(class)), 0); in != 0 {
			exe = windowProgram(in)
		}
	}
	if strings.EqualFold(filepath.Base(exe), "LockApp.exe") {
		return Focus{Secure: true}
	}
	if exe == "" {
		return Focus{App: "Unknown app"}
	}
	return Focus{App: appName(exe)}
}

// windowProgram is the path of the program a window belongs to, or "".
func windowProgram(w uintptr) string {
	var pid uint32
	procWindowThreadPID.Call(w, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	const queryLimited = 0x1000
	h, err := syscall.OpenProcess(queryLimited, false, pid)
	if err != nil {
		return ""
	}
	defer syscall.CloseHandle(h)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if r, _, _ := procImageName.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}

var appNames struct {
	sync.Mutex
	m map[string]string // by path; "" while it is being read
}

// appName is what a program calls itself, for example "Microsoft Excel" for EXCEL.EXE. The name comes from the file, which
// may be on a slow network drive, so after a moment the file's own name is used until the answer is there.
func appName(exe string) string {
	base := filepath.Base(exe)
	if e := filepath.Ext(base); strings.EqualFold(e, ".exe") {
		base = strings.TrimSuffix(base, e)
	}
	appNames.Lock()
	name, known := appNames.m[exe]
	if !known {
		if appNames.m == nil || len(appNames.m) > 500 {
			appNames.m = map[string]string{}
		}
		appNames.m[exe] = ""
	}
	appNames.Unlock()
	if name != "" {
		return name
	}
	if known {
		return base
	}
	done := make(chan string, 1)
	go func() {
		n := oneLine(fileDescription(exe), 80)
		if n == "" {
			n = base
		}
		appNames.Lock()
		appNames.m[exe] = n
		appNames.Unlock()
		done <- n
	}()
	select {
	case n := <-done:
		return n
	case <-time.After(60 * time.Millisecond):
		return base
	}
}

// fileDescription reads the description in a program's version information.
func fileDescription(path string) string {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	size, _, _ := procVersionSize.Call(uintptr(unsafe.Pointer(p)), 0)
	if size == 0 || size > 1<<20 {
		return ""
	}
	data := make([]byte, size)
	if r, _, _ := procVersionInfo.Call(uintptr(unsafe.Pointer(p)), 0, size, uintptr(unsafe.Pointer(&data[0]))); r == 0 {
		return ""
	}
	value := func(key string) (unsafe.Pointer, uint32) {
		k, _ := syscall.UTF16PtrFromString(key)
		var at unsafe.Pointer // into data
		var n uint32
		if r, _, _ := procVersionValue.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(k)), uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&n))); r == 0 {
			return nil, 0
		}
		return at, n
	}
	langs := []string{"040904b0", "040904e4", "000004b0"}
	if at, n := value(`\VarFileInfo\Translation`); at != nil && n >= 4 {
		t := unsafe.Slice((*uint16)(at), 2)
		langs = append([]string{fmt.Sprintf("%04x%04x", t[0], t[1])}, langs...)
	}
	for _, l := range langs {
		if at, n := value(`\StringFileInfo\` + l + `\FileDescription`); at != nil && n > 1 {
			if s := strings.TrimSpace(syscall.UTF16ToString(unsafe.Slice((*uint16)(at), n))); s != "" {
				return s
			}
		}
	}
	return ""
}
