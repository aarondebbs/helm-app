//go:build linux || darwin

package agent

import (
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

func ptyIoctl(f *os.File, req uintptr, arg unsafe.Pointer) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, uintptr(arg)); e != 0 {
		return e
	}
	return nil
}

// ptyAvailable reports whether this system can give out pseudo-terminals.
func ptyAvailable() bool {
	_, err := os.Stat("/dev/ptmx")
	return err == nil
}

// startPTY starts cmd attached to a new pseudo-terminal of the given size and returns the master side: reading it
// gives the shell's output, writing it types into the shell.
func startPTY(cmd *exec.Cmd, cols, rows uint16) (*os.File, error) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return nil, err
	}
	fail := func(e error) (*os.File, error) { master.Close(); return nil, e }
	name, err := ptySlave(master)
	if err != nil {
		return fail(err)
	}
	slave, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		return fail(err)
	}
	defer slave.Close()
	if err := ptyResize(master, cols, rows); err != nil {
		return fail(err)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	return master, nil
}

// ptyResize tells the terminal its new size (the shell and full-screen programs redraw).
func ptyResize(master *os.File, cols, rows uint16) error {
	ws := struct{ Row, Col, X, Y uint16 }{Row: rows, Col: cols}
	return ptyIoctl(master, ioctlTIOCSWINSZ, unsafe.Pointer(&ws))
}

type unixTerm struct {
	*os.File
	cmd  *exec.Cmd
	once sync.Once
	gone atomic.Bool // the shell has ended; its number may belong to another program now
}

func (t *unixTerm) Resize(cols, rows uint16) error { return ptyResize(t.File, cols, rows) }
func (t *unixTerm) Wait() int {
	err := t.cmd.Wait()
	t.gone.Store(true)
	return exitCode(err)
}
func (t *unixTerm) Close() { t.once.Do(func() { _ = t.File.Close() }) }

// Kill hangs up on everything in the terminal's session, as closing a terminal window does, and ends the shell for sure.
func (t *unixTerm) Kill() {
	if t.gone.Load() {
		return
	}
	_ = syscall.Kill(-t.cmd.Process.Pid, syscall.SIGHUP)
	killTree(t.cmd.Process.Pid)
}

func startTerminal(_ string, cols, rows uint16) (ptyTerm, error) {
	sh := linuxShell()
	if realMac() {
		if _, err := os.Stat("/bin/zsh"); err == nil {
			sh = "/bin/zsh"
		}
	}
	cmd := exec.Command(sh, "-l")
	home := os.Getenv("HOME")
	if home == "" {
		if home = "/root"; realMac() {
			home = "/var/root"
		}
	}
	env := []string{"TERM=xterm-256color", "COLORTERM=truecolor", "HOME=" + home}
	if os.Getenv("LANG") == "" {
		lang := "LANG=C.UTF-8"
		if realMac() {
			lang = "LANG=en_US.UTF-8"
		}
		env = append(env, lang)
	}
	cmd.Env = append(os.Environ(), env...)
	cmd.Dir = home
	m, err := startPTY(cmd, cols, rows)
	if err != nil {
		return nil, err
	}
	return &unixTerm{File: m, cmd: cmd}, nil
}
