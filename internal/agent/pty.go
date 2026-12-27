package agent

import (
	"context"
	"encoding/json"
	"io"
	"time"

	"helm/internal/ws"
)

// A real terminal, so editors, full-screen programs, password prompts, tab completion, the arrow keys and Ctrl+C work as
// they do in a window on the PC itself: a pseudo-terminal on Linux and Macs, a pseudo-console (ConPTY) on Windows.

// ptyTerm is a running shell with its terminal. Reading gives the output, writing types into it.
type ptyTerm interface {
	io.ReadWriter
	Resize(cols, rows uint16) error
	Kill()     // ends the shell and what runs in it
	Wait() int // waits for the shell to end and returns its exit code
	Close()    // frees the terminal; the reader gets what was still on the way and then an end
}

// openPTYTerminal connects a browser to a terminal. The browser sends {t:"in",d}, {t:"resize",cols,rows} and {t:"kill"};
// the shell's output goes back as {t:"out",d}. It returns false when no real terminal could be started.
func (a *Agent) openPTYTerminal(ctx context.Context, c *ws.Conn, shell string) bool {
	term, err := startTerminal(shell, 120, 32)
	if err != nil {
		a.log.Printf("no real terminal: %v", err)
		return false
	}
	_ = sendJSON(c, map[string]any{"t": "mode", "pty": true})
	a.log.Printf("terminal session started (pty)")
	stop := context.AfterFunc(ctx, term.Kill)
	defer stop()
	exited := make(chan int, 1)
	go func() {
		code := term.Wait()
		term.Close()
		exited <- code
	}()
	go func() { // shell -> browser
		_, _ = io.Copy(&utf8Writer{c: c}, term)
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
			if len(m.D) <= 64<<10 {
				_, _ = io.WriteString(term, m.D)
			}
		case "resize":
			if m.Cols >= 10 && m.Cols <= 500 && m.Rows >= 3 && m.Rows <= 200 {
				_ = term.Resize(uint16(m.Cols), uint16(m.Rows))
			}
		case "kill":
			term.Kill()
		}
	}
	term.Kill()
	select {
	case code := <-exited:
		a.log.Printf("terminal session ended (exit %d)", code)
	case <-time.After(5 * time.Second):
	}
	return true
}
