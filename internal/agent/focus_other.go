//go:build !windows

package agent

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func (a *Agent) focusNow(ctx context.Context) (Focus, error) {
	switch {
	case realMac():
		return macFocus(ctx)
	case realUnix():
		return Focus{}, errors.New("Linux does not tell which app is in use")
	}
	return a.focus.get(ctx) // sample data
}

// macFocus asks macOS for the app in front. This needs no permission and no part of the Mac package.
func macFocus(ctx context.Context) (Focus, error) {
	u, ok := activeDesktopUser()
	if !ok || u.name == "loginwindow" {
		return Focus{Secure: true}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	c := u.inSession("/bin/sh", "-c", `/usr/bin/lsappinfo info -only name "$(/usr/bin/lsappinfo front)"`)
	out, err := exec.CommandContext(ctx, c.Path, c.Args[1:]...).Output()
	if err != nil {
		return Focus{}, errors.New("macOS did not say which app is in use")
	}
	return parseFront(string(out)), nil
}

// parseFront reads a line such as "LSDisplayName"="Safari".
func parseFront(out string) Focus {
	_, v, _ := strings.Cut(strings.TrimSpace(out), "=")
	v, quoted := strings.CutPrefix(strings.TrimSpace(v), `"`)
	if !quoted {
		return Focus{} // [ NULL ]: nothing is in front
	}
	name := oneLine(strings.TrimSuffix(v, `"`), 80)
	if name == "loginwindow" || name == "ScreenSaverEngine" {
		return Focus{Secure: true}
	}
	return Focus{App: name}
}

// consoleSessionID: only Windows numbers its sessions.
// consoleSessionID is a matter of Windows; tests stand in for it.
func consoleSessionID() (uint32, bool) {
	n, err := strconv.Atoi(os.Getenv("HELM_FAKE_CONSOLE"))
	return uint32(n), err == nil && !realUnix()
}
