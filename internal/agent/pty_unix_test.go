//go:build linux || darwin

package agent

import (
	"bytes"
	"os/exec"
	"testing"
	"time"
)

// A shell on the pseudo-terminal must see a real terminal: tty reports a device, stty reports the size we set, and
// output comes back with the terminal's own echo.
func TestRealTerminalUnix(t *testing.T) {
	if !ptyAvailable() {
		t.Skip("no /dev/ptmx here")
	}
	cmd := exec.Command("sh", "-c", `tty; stty size; printf 'ready\n'; read x; echo "got:$x"`)
	m, err := startPTY(cmd, 100, 30)
	if err != nil {
		t.Skipf("cannot allocate a pty in this sandbox: %v", err)
	}
	defer m.Close()
	var out bytes.Buffer
	done := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := m.Read(buf)
			out.Write(buf[:n])
			if err != nil {
				close(done)
				return
			}
		}
	}()
	time.Sleep(400 * time.Millisecond)
	if err := ptyResize(m, 90, 25); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Write([]byte("hello\n"))
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("shell did not finish")
	}
	_ = cmd.Wait()
	s := out.String()
	for _, want := range []string{"/dev/", "30 100", "ready", "got:hello"} {
		if !bytes.Contains([]byte(s), []byte(want)) {
			t.Errorf("output missing %q:\n%s", want, s)
		}
	}
}
