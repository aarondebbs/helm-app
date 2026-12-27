//go:build !windows

package netscan

import "os/exec"

func hide(*exec.Cmd) {}

func pingPath() string {
	for _, p := range []string{"/sbin/ping", "/bin/ping", "/usr/bin/ping"} {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	return "ping"
}
