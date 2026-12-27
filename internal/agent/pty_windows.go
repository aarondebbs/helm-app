package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// The pseudo-console exists since Windows 10 1809 and Server 2019. On older systems the line-based terminal is used.
var (
	pCreatePseudoConsole = kernel32.NewProc("CreatePseudoConsole")
	pResizePseudoConsole = kernel32.NewProc("ResizePseudoConsole")
	pClosePseudoConsole  = kernel32.NewProc("ClosePseudoConsole")
	pInitAttrList        = kernel32.NewProc("InitializeProcThreadAttributeList")
	pUpdateAttr          = kernel32.NewProc("UpdateProcThreadAttribute")
	pDeleteAttrList      = kernel32.NewProc("DeleteProcThreadAttributeList")
)

const (
	attrPseudoConsole   = 0x00020016
	extendedStartupInfo = 0x00080000
	unicodeEnvironment  = 0x00000400
)

type startupInfoEx struct {
	syscall.StartupInfo
	attrs unsafe.Pointer
}

func ptyAvailable() bool { return pCreatePseudoConsole.Find() == nil }

type conTerm struct {
	in, out *os.File
	proc    syscall.Handle
	pid     int
	gone    atomic.Bool // the shell has ended; its number may belong to another program now
	mu      sync.Mutex
	pc      uintptr // 0 once closed
}

func packCoord(cols, rows uint16) uintptr { return uintptr(cols) | uintptr(rows)<<16 }

func hresult(name string, r uintptr) error {
	if int32(r) < 0 {
		return fmt.Errorf("%s: 0x%08x", name, uint32(r))
	}
	return nil
}

func startTerminal(shell string, cols, rows uint16) (ptyTerm, error) {
	line := `"` + powershellPath() + `" -NoLogo -NoProfile`
	if shell == "cmd" {
		line = `"` + filepath.Join(sysDir(), "cmd.exe") + `"`
	}
	return startConsole(line, cols, rows)
}

// startConsole runs a command line in a new pseudo-console.
func startConsole(line string, cols, rows uint16) (*conTerm, error) {
	if !ptyAvailable() {
		return nil, errors.New("this Windows has no pseudo-console (needs Windows 10 version 1809 or newer)")
	}
	var inR, inW, outR, outW syscall.Handle
	if err := syscall.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return nil, err
	}
	if err := syscall.CreatePipe(&outR, &outW, nil, 0); err != nil {
		syscall.CloseHandle(inR)
		syscall.CloseHandle(inW)
		return nil, err
	}
	t := &conTerm{in: os.NewFile(uintptr(inW), "console-in"), out: os.NewFile(uintptr(outR), "console-out")}
	fail := func(err error) (*conTerm, error) {
		t.closeConsole()
		t.in.Close()
		t.out.Close()
		return nil, err
	}
	r, _, _ := pCreatePseudoConsole.Call(packCoord(cols, rows), uintptr(inR), uintptr(outW), 0, uintptr(unsafe.Pointer(&t.pc)))
	syscall.CloseHandle(inR) // the console has its own
	syscall.CloseHandle(outW)
	if err := hresult("CreatePseudoConsole", r); err != nil {
		t.pc = 0
		return fail(err)
	}
	var size uintptr
	pInitAttrList.Call(0, 1, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return fail(errors.New("InitializeProcThreadAttributeList failed"))
	}
	buf := make([]uintptr, size/unsafe.Sizeof(uintptr(0))+1)
	list := unsafe.Pointer(&buf[0])
	if ok, _, e := pInitAttrList.Call(uintptr(list), 1, 0, uintptr(unsafe.Pointer(&size))); ok == 0 {
		return fail(fmt.Errorf("InitializeProcThreadAttributeList: %w", e))
	}
	defer pDeleteAttrList.Call(uintptr(list))
	if ok, _, e := pUpdateAttr.Call(uintptr(list), 0, attrPseudoConsole, t.pc, unsafe.Sizeof(t.pc), 0, 0); ok == 0 {
		return fail(fmt.Errorf("UpdateProcThreadAttribute: %w", e))
	}
	var si startupInfoEx
	si.Cb = uint32(unsafe.Sizeof(si))
	si.Flags = syscall.STARTF_USESTDHANDLES // empty ones, so the shell does not write to where the service's output goes
	si.attrs = list
	cl, err := syscall.UTF16PtrFromString(line)
	if err != nil {
		return fail(err)
	}
	dir, _ := syscall.UTF16PtrFromString(sysDir())
	var pi syscall.ProcessInformation
	if err := syscall.CreateProcess(nil, cl, nil, nil, false, extendedStartupInfo|unicodeEnvironment, nil, dir, &si.StartupInfo, &pi); err != nil {
		return fail(fmt.Errorf("cannot start the shell: %w", err))
	}
	syscall.CloseHandle(pi.Thread)
	t.proc, t.pid = pi.Process, int(pi.ProcessId)
	return t, nil
}

func (t *conTerm) Read(b []byte) (int, error)  { return t.out.Read(b) }
func (t *conTerm) Write(b []byte) (int, error) { return t.in.Write(b) }

func (t *conTerm) Resize(cols, rows uint16) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.pc == 0 {
		return errors.New("closed")
	}
	r, _, _ := pResizePseudoConsole.Call(t.pc, packCoord(cols, rows))
	return hresult("ResizePseudoConsole", r)
}

func (t *conTerm) Kill() {
	if !t.gone.Load() {
		killTree(t.pid)
	}
}

func (t *conTerm) Wait() int {
	_, _ = syscall.WaitForSingleObject(t.proc, syscall.INFINITE)
	t.gone.Store(true)
	var code uint32
	_ = syscall.GetExitCodeProcess(t.proc, &code)
	return int(int32(code))
}

func (t *conTerm) closeConsole() {
	t.mu.Lock()
	pc := t.pc
	t.pc = 0
	t.mu.Unlock()
	if pc != 0 {
		pClosePseudoConsole.Call(pc) // also ends programs still attached; returns once the reader took the last output
	}
}

// Close ends the console. Its side of the output pipe closes with it, so the reader sees an end.
func (t *conTerm) Close() {
	t.closeConsole()
	_ = t.in.Close()
	_ = syscall.CloseHandle(t.proc)
}
