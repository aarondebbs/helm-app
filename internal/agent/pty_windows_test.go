package agent

import (
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

type screenText struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *screenText) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}
func (s *screenText) has(re *regexp.Regexp) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return re.MatchString(s.b.String())
}
func (s *screenText) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

// Both shells run on a real console: the window size is what we set, a prompt can read a password, and leaving the
// shell ends the session.
func TestRealTerminalWindows(t *testing.T) {
	if !ptyAvailable() {
		t.Skip("no pseudo-console on this Windows")
	}
	for _, sh := range []struct{ name, size, ask, answer string }{
		{"powershell", `"SIZE=" + [Console]::WindowWidth + "x" + [Console]::WindowHeight`, `$s = Read-Host -AsSecureString "Secret"; "LEN=" + $s.Length`, `LEN=5`},
		{"cmd", `mode con`, `set /p x=Name: `, ``},
	} {
		t.Run(sh.name, func(t *testing.T) {
			term, err := startTerminal(sh.name, 111, 31)
			if err != nil {
				t.Fatal(err)
			}
			var out screenText
			done := make(chan struct{})
			go func() {
				buf := make([]byte, 4096)
				for {
					n, err := term.Read(buf)
					out.Write(buf[:n])
					if err != nil {
						close(done)
						return
					}
				}
			}()
			wait := func(re string) {
				t.Helper()
				r := regexp.MustCompile(re)
				for end := time.Now().Add(40 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
					if out.has(r) {
						return
					}
				}
				term.Kill()
				t.Fatalf("no %q in:\n%q", re, out.String())
			}
			wait(`>`)
			if err := term.Resize(97, 28); err != nil {
				t.Fatal(err)
			}
			term.Write([]byte(sh.size + "\r"))
			if sh.name == "cmd" {
				wait(`97`)
			} else {
				wait(`SIZE=97x28`)
				term.Write([]byte(sh.ask + "\r"))
				wait(`Secret: `)
				term.Write([]byte("abcde\r"))
				wait(sh.answer)
				if strings.Contains(out.String(), "abcde") {
					t.Error("the password was shown")
				}
			}
			term.Write([]byte("exit 7\r"))
			code := make(chan int, 1)
			go func() { code <- term.Wait(); term.Close() }()
			select {
			case c := <-code:
				if c != 7 {
					t.Errorf("exit code %d, want 7", c)
				}
			case <-time.After(20 * time.Second):
				term.Kill()
				t.Fatal("the shell did not end")
			}
			select {
			case <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("the output did not end with the shell")
			}
		})
	}
}
