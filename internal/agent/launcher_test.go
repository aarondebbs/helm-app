//go:build !windows

package agent

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLauncher(t *testing.T) {
	d := t.TempDir()
	f := filepath.Join(d, launcherFile)
	writeLauncher(d, "/usr/local/bin/helm-agent", true)
	if b, _ := os.ReadFile(f); !strings.Contains(string(b), "\nExec=/usr/local/bin/helm-agent chat\n") {
		t.Fatalf("launcher: %q", b)
	}
	if _, err := os.Stat(filepath.Join(d, launcherIcon)); err != nil {
		t.Error("no icon")
	}
	writeLauncher(d, "/usr/local/bin/helm-agent", false)
	if _, err := os.Stat(f); err == nil {
		t.Error("the launcher stays although chat is off")
	}
}

func TestSessionEnv(t *testing.T) {
	d := t.TempDir()
	put := func(pid, env string) {
		_ = os.MkdirAll(filepath.Join(d, pid), 0o755)
		_ = os.WriteFile(filepath.Join(d, pid, "environ"), []byte(strings.ReplaceAll(env, " ", "\x00")), 0o600)
	}
	put("10", "HOME=/x LD_PRELOAD=/evil.so")
	put("11", "DISPLAY=:1 XAUTHORITY=/run/user/1000/key LD_PRELOAD=/evil.so LANG=de_DE.UTF-8")
	put("12", "DISPLAY=localhost:10.0 XAUTHORITY=/h/.X LANG=C XDG_SESSION_TYPE=tty SSH_CONNECTION=1.2.3.4")
	put("self", "DISPLAY=:9 XAUTHORITY=a LANG=b XDG_SESSION_TYPE=c")
	if got := strings.Join(sessionEnv(d, strconv.Itoa(os.Getuid())), " "); got != "DISPLAY=:1 XAUTHORITY=/run/user/1000/key LANG=de_DE.UTF-8" {
		t.Errorf("got %q", got)
	}
	if got := sessionEnv(d, "4242"); got != nil {
		t.Errorf("another user's session: %q", got)
	}
}
