//go:build !windows

package agent

import (
	"os"
	"path/filepath"
	"strings"
)

const (
	launcherFile = "applications/helm-chat.desktop"
	launcherIcon = "icons/hicolor/192x192/apps/helm-chat.png"
)

// chatLauncher puts "Chat with support" among the programs of a Linux desktop, or takes it away when chat is turned off.
// Machines without a desktop are left alone. Macs have the menu-bar icon instead.
func (a *Agent) chatLauncher(on bool) {
	if !realLinux() || os.Geteuid() != 0 {
		return
	}
	desktop := false
	for _, d := range []string{"/usr/share/xsessions", "/usr/share/wayland-sessions"} {
		l, _ := os.ReadDir(d)
		desktop = desktop || len(l) > 0
	}
	writeLauncher("/usr/share", a.cfg.ExePath, on && desktop)
}

func writeLauncher(share, exe string, on bool) {
	entry, icon := filepath.Join(share, launcherFile), filepath.Join(share, launcherIcon)
	if !on || exe == "" || strings.ContainsAny(exe, "\"\\$`%\n ") {
		_ = os.Remove(entry)
		_ = os.Remove(icon)
		return
	}
	text := "[Desktop Entry]\nType=Application\nName=Chat with support\nComment=Write to the person who looks after this computer\nExec=" + exe +
		" chat\nIcon=helm-chat\nCategories=Network;\nStartupWMClass=helm-chat\n"
	if b, err := os.ReadFile(entry); err == nil && string(b) == text {
		return
	}
	if os.MkdirAll(filepath.Dir(icon), 0o755) == nil {
		_ = os.WriteFile(icon, appIcon, 0o644)
	}
	if os.MkdirAll(filepath.Dir(entry), 0o755) == nil {
		_ = os.WriteFile(entry, []byte(text), 0o644)
	}
}
