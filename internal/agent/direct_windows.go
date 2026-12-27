package agent

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const directRule = "Helm remote screen (direct)"

var directMu sync.Mutex

// allowDirect lets viewers on this network reach the agent while a remote screen looks for or uses a direct way: only
// this program, only its few ports, only from private and Tailscale addresses. The result takes it back.
func (a *Agent) allowDirect(lo, hi uint16) func() {
	exe, err := os.Executable()
	if err != nil {
		return func() {}
	}
	if long, err := filepath.EvalSymlinks(exe); err == nil {
		exe = long // the firewall does not take a short name such as C:\PROGRA~1
	}
	netsh := func(args ...string) error {
		cmd := exec.Command(filepath.Join(os.Getenv("SystemRoot"), "System32", "netsh.exe"), append([]string{"advfirewall", "firewall"}, args...)...)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := cmd.CombinedOutput()
		if err != nil {
			why, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(why))
		}
		return err
	}
	remove := func() {
		directMu.Lock()
		defer directMu.Unlock()
		_ = netsh("delete", "rule", "name="+directRule)
	}
	remove() // one that a crash left behind
	directMu.Lock()
	defer directMu.Unlock()
	if err := netsh("add", "rule", "name="+directRule, "dir=in", "action=allow", "profile=any", "protocol=UDP", "program="+exe,
		fmt.Sprintf("localport=%d-%d", lo, hi), "remoteip=LocalSubnet,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,100.64.0.0/10"); err != nil {
		a.log.Printf("direct route: Windows Firewall: %v", err)
	}
	return remove
}
