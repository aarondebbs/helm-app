//go:build linux

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"

	"helm/internal/ws"
)

// A real pseudo-terminal for the Linux terminal, so editors, top, sudo prompts, tab completion, the arrow keys and
// Ctrl+C all work like they do in ssh. These ioctl numbers are the same on amd64 and arm64.
const (
	ioctlTIOCGPTN   = 0x80045430
	ioctlTIOCSPTLCK = 0x40045431
	ioctlTIOCSWINSZ = 0x5414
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
	var unlock int32
	if err := ptyIoctl(master, ioctlTIOCSPTLCK, unsafe.Pointer(&unlock)); err != nil {
		return fail(err)
	}
	var n uint32
	if err := ptyIoctl(master, ioctlTIOCGPTN, unsafe.Pointer(&n)); err != nil {
		return fail(err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", n), os.O_RDWR|syscall.O_NOCTTY, 0)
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

// openPTYTerminal is the Linux terminal: a login shell on a real pseudo-terminal, so interactive programs work.
// The browser sends {t:"in",d}, {t:"resize",cols,rows} and {t:"kill"}; the shell's output goes back as {t:"out",d}.
func (a *Agent) openPTYTerminal(ctx context.Context, c *ws.Conn) error {
	cmd := exec.CommandContext(ctx, linuxShell(), "-l")
	home := os.Getenv("HOME")
	if home == "" {
		home = "/root"
	}
	env := []string{"TERM=xterm-256color", "COLORTERM=truecolor", "HOME=" + home}
	if os.Getenv("LANG") == "" {
		env = append(env, "LANG=C.UTF-8")
	}
	cmd.Env = append(os.Environ(), env...)
	cmd.Dir = home
	master, err := startPTY(cmd, 120, 32)
	if err != nil {
		_ = sendJSON(c, map[string]string{"t": "error", "msg": "cannot start shell: " + err.Error()})
		return nil
	}
	defer master.Close()
	a.log.Printf("terminal session started (pty)")
	exited := make(chan int, 1)
	go func() {
		err := cmd.Wait()
		exited <- exitCode(err)
		_ = master.Close() // ends the read below
	}()
	go func() { // shell -> browser
		w := &utf8Writer{c: c}
		_, _ = io.Copy(w, master)
		c.Close(ws.CloseNormal, "shell exited")
	}()
	for {
		op, msg, err := c.ReadMessage()
		if err != nil {
			break
		}
		if op != ws.OpText {
			continue
		}
		var m struct {
			T    string `json:"t"`
			D    string `json:"d"`
			Cols int    `json:"cols"`
			Rows int    `json:"rows"`
		}
		if json.Unmarshal(msg, &m) != nil {
			continue
		}
		switch m.T {
		case "in":
			if len(m.D) > 64<<10 {
				continue
			}
			if _, err := io.WriteString(master, m.D); err != nil {
				goto done
			}
		case "resize":
			if m.Cols >= 10 && m.Cols <= 500 && m.Rows >= 3 && m.Rows <= 200 {
				_ = ptyResize(master, uint16(m.Cols), uint16(m.Rows))
			}
		case "kill":
			killTree(cmd.Process.Pid)
		}
	}
done:
	killTree(cmd.Process.Pid)
	select {
	case code := <-exited:
		a.log.Printf("terminal session ended (exit %d)", code)
	case <-time.After(5 * time.Second):
	}
	return nil
}
