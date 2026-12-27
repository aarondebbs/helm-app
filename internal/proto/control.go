package proto

import (
	"path"
	"regexp"
	"strings"
)

// USB and app control: what a plan does with USB drives, and the programs it does not let run.

// What happens to a USB drive that has not been approved.
const (
	USBAllow = "allow"
	USBRead  = "read"  // files can be opened and copied off the drive, nothing can be written to it
	USBBlock = "block" // the drive does not open at all
)

// ControlPolicy is what the agent enforces. It keeps the policy on disk, so it holds without the server too.
type ControlPolicy struct {
	USB     string   `json:"usb"`
	Drives  []string `json:"drives,omitempty"`  // approved drives (DriveID); they always work
	Unlock  int64    `json:"unlock,omitempty"`  // unix seconds: until then every USB drive works
	Apps    []string `json:"apps,omitempty"`    // programs that are closed as soon as they open
	Contact string   `json:"contact,omitempty"` // whom the person at the PC can ask
}

// USBDrive is one USB drive that is plugged in.
type USBDrive struct {
	ID    string `json:"id"` // DriveID
	Name  string `json:"name"`
	State string `json:"state"` // allow | read | block, as it is now
	// NoSerial: the maker gave it no serial number, so approving it approves every drive of that model.
	NoSerial bool `json:"noSerial,omitempty"`
	// System: this PC runs from it. It is never blocked.
	System bool `json:"system,omitempty"`
}

// DriveID identifies a USB drive the same way on every system: maker, model and serial number.
func DriveID(vendor, product, serial string) string {
	clean := func(s string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z':
				return r - 32
			case r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
				return r
			}
			return -1
		}, s)
	}
	v, p, n := clean(vendor), clean(product), clean(serial)
	if len(n) > 80 {
		n = n[:80]
	}
	return v + ":" + p + ":" + n
}

var reDriveID = regexp.MustCompile(`^[0-9A-F]{4}:[0-9A-F]{4}:[A-Z0-9._-]{0,80}$`)

// ValidDriveID reports whether s is a DriveID.
func ValidDriveID(s string) bool { return reDriveID.MatchString(s) }

// AppKey is the form in which program names are compared: no folder, no .exe or .app, lower case. Windows
// programs carry their original name with .mui behind it when their texts are kept apart.
func AppKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = path.Base(strings.ReplaceAll(s, `\`, "/"))
	for _, ext := range []string{".mui", ".exe", ".app"} {
		s = strings.TrimSuffix(s, ext)
	}
	return strings.TrimSpace(s)
}

// neverBlock are programs a PC, or Helm itself, cannot do without. They are refused in the console and, whatever
// the server says, left alone by the agent.
var neverBlock = func() map[string]bool {
	m := map[string]bool{}
	for _, s := range strings.Fields(`
		helm-agent helm-server helm-viewer helm helmmenu helm-menu
		system registry idle smss csrss wininit winlogon services lsass lsaiso svchost explorer dwm fontdrvhost sihost ctfmon
		taskhostw runtimebroker logonui userinit spoolsv conhost dllhost rundll32 msiexec trustedinstaller tiworker
		searchhost startmenuexperiencehost shellexperiencehost applicationframehost wudfhost audiodg consent memcompression
		wmiprvse msmpeng nissrv securityhealthservice taskmgr
		init systemd systemd-journald systemd-logind systemd-udevd systemd-resolved systemd-networkd networkmanager
		dbus-daemon dbus-broker polkitd sshd login agetty sudo su sh bash dash zsh fish python python3 gnome-shell gdm gdm3 gdm-x-session
		gdm-wayland-session gnome-session-binary plasmashell kwin_x11 kwin_wayland sddm lightdm xorg xwayland cron crond
		clamd freshclam clamonacc
		launchd kernel_task windowserver loginwindow finder dock systemuiserver controlcenter opendirectoryd mds coreaudiod
		configd securityd trustd tccd cfprefsd usereventagent notifyd syslogd logd distnoted diskarbitrationd`) {
		m[s] = true
	}
	return m
}()

// NeverBlock reports whether a program may not be blocked because the PC needs it.
func NeverBlock(name string) bool {
	k := AppKey(name)
	return neverBlock[k] || strings.HasPrefix(k, "helm-")
}
