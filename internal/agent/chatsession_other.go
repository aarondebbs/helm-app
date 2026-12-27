//go:build !windows

package agent

import (
	_ "embed"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// On Linux and macOS the agent is a system service, so it has no desktop of its own. When the administrator writes, it
// finds the user who is signed in at the screen, shows a desktop notification and opens the chat window in that user's
// session. Closing the window is fine: the next message opens it again, and
// `helm-agent chat` opens it by hand.

// A desktopUser is the person at the screen and what is needed to run a command in their session.
type desktopUser struct {
	name, uid string
	env       []string // Linux: DISPLAY, XDG_RUNTIME_DIR and so on
}

var (
	chatProcMu sync.Mutex
	chatProc   *exec.Cmd
	chatDone   chan struct{} // closed when chatProc has ended
)

func which(names ...string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	return ""
}

func cmdOut(name string, args ...string) string {
	out, err := exec.Command(name, args...).Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// activeDesktopUser returns the user who is signed in at the screen, or false when nobody is.
func activeDesktopUser() (desktopUser, bool) {
	if runtime.GOOS == "darwin" {
		name := cmdOut("stat", "-f", "%Su", "/dev/console")
		if name == "" || name == "root" {
			return desktopUser{}, false
		}
		u, err := user.Lookup(name)
		if err != nil {
			return desktopUser{}, false
		}
		return desktopUser{name: name, uid: u.Uid}, true
	}
	if which("loginctl") == "" {
		return desktopUser{}, false
	}
	for _, line := range strings.Split(cmdOut("loginctl", "list-sessions", "--no-legend"), "\n") {
		f := strings.Fields(line)
		if len(f) < 1 {
			continue
		}
		props := map[string]string{}
		for _, kv := range strings.Split(cmdOut("loginctl", "show-session", f[0], "-p", "Active", "-p", "Type", "-p", "Name", "-p", "User", "-p", "Display", "-p", "Remote"), "\n") {
			if i := strings.Index(kv, "="); i > 0 {
				props[kv[:i]] = kv[i+1:]
			}
		}
		t := props["Type"]
		if props["Active"] != "yes" || props["Remote"] == "yes" || (t != "x11" && t != "wayland") || props["Name"] == "" || props["User"] == "" {
			continue
		}
		rt := "/run/user/" + props["User"]
		env := []string{"USER=" + props["Name"], "LOGNAME=" + props["Name"], "XDG_RUNTIME_DIR=" + rt, "DBUS_SESSION_BUS_ADDRESS=unix:path=" + rt + "/bus"}
		if t == "x11" {
			d := props["Display"]
			if d == "" {
				d = ":0"
			}
			env = append(env, "DISPLAY="+d)
		} else {
			env = append(env, "WAYLAND_DISPLAY=wayland-0", "DISPLAY=:0")
		}
		if lu, err := user.Lookup(props["Name"]); err == nil {
			env = append(env, "HOME="+lu.HomeDir)
		}
		env = append(env, sessionEnv("/proc", props["User"])...) // what the desktop itself uses wins
		return desktopUser{name: props["Name"], uid: props["User"], env: env}, true
	}
	return desktopUser{}, false
}

// sessionEnv reads how the programs of a user's desktop reach the screen. The defaults above are right for most desktops,
// but the number of the display and the place of its key differ between them.
func sessionEnv(proc, uid string) []string {
	want := []string{"DISPLAY", "WAYLAND_DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS", "XDG_CURRENT_DESKTOP", "XDG_SESSION_TYPE", "LANG"}
	ents, _ := os.ReadDir(proc)
	var best []string
	for _, e := range ents {
		if e.Name()[0] < '0' || e.Name()[0] > '9' {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); !ok || strconv.Itoa(int(st.Uid)) != uid {
			continue
		}
		b, err := os.ReadFile(filepath.Join(proc, e.Name(), "environ"))
		if err != nil {
			continue
		}
		var got []string
		screen := false
		for _, kv := range strings.Split(string(b), "\x00") {
			k, v, _ := strings.Cut(kv, "=")
			if v != "" && slices.Contains(want, k) {
				got = append(got, kv)
				screen = screen || k == "DISPLAY" || k == "WAYLAND_DISPLAY"
			}
			if k == "SSH_CONNECTION" { // a terminal from elsewhere, not the desktop
				screen = false
				break
			}
		}
		if screen && len(got) > len(best) {
			best = got
		}
	}
	return best
}

// inSession builds a command that runs as the desktop user inside their session.
func (u desktopUser) inSession(args ...string) *exec.Cmd {
	if os.Geteuid() != 0 { // started by the user themselves: no switching needed
		return exec.Command(args[0], args[1:]...)
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("launchctl", append([]string{"asuser", u.uid, "sudo", "-u", u.name}, args...)...)
	}
	sw := []string{"-u", u.name, "--", "env"}
	if p := which("runuser"); p != "" {
		return exec.Command(p, append(append(sw, u.env...), args...)...)
	}
	return exec.Command("sudo", append(append([]string{"-u", u.name, "env"}, u.env...), args...)...)
}

func cleanForShell(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '"' || r == '\\' || r < 32 {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 140 {
		s = string(r[:140]) + "…"
	}
	return s
}

// notify shows a desktop notification, if the system has a way to.
func (u desktopUser) notify(text string) {
	text = cleanForShell(text)
	if runtime.GOOS == "darwin" {
		_ = u.inSession("osascript", "-e", `display notification "`+text+`" with title "Message from support"`).Run()
		return
	}
	if which("notify-send") != "" {
		_ = u.inSession("notify-send", "-a", "Helm", "Message from support", text).Run()
	}
}

//go:embed chatwin_linux.py
var chatWinLinux string

const menuApp = "/Library/Application Support/Helm/HelmMenu.app"

// openChat shows the chat window in the session of the person at the screen: the window of Helm's menu-bar app on a Mac,
// a GTK window on Linux, and a page in a browser where neither can run. by says that the person asked for it.
func (u desktopUser) openChat(s TrayStatus, by bool) {
	url := chatURL(s)
	if url == "" {
		return
	}
	if runtime.GOOS == "darwin" && u.macChat(by) {
		return
	}
	chatProcMu.Lock()
	defer chatProcMu.Unlock()
	open := chatProc != nil && chatProc.ProcessState == nil && chatProc.Process != nil && chatProc.Process.Signal(syscall.Signal(0)) == nil
	if open && !by {
		return // a chat window from earlier is still open, and it looks for new messages by itself
	}
	if runtime.GOOS == "linux" && u.gtkChat(by) {
		return
	}
	if !open {
		u.openBrowser(url)
	}
}

// macChat leaves the chat to the menu-bar app. It opens its window by itself when a message comes in. An app from before
// 2.1.2 cannot do that, and it stays in place until the Helm package is installed again.
func (u desktopUser) macChat(by bool) bool {
	b, err := os.ReadFile(menuApp + "/Contents/Info.plist")
	if err != nil || !strings.Contains(string(b), "HelmNativeChat") || exec.Command("pgrep", "-x", "-u", u.uid, "HelmMenu").Run() != nil {
		return false
	}
	return !by || u.inSession(menuApp+"/Contents/MacOS/HelmMenu", "--show-chat").Run() == nil
}

// gtkChat starts the GTK window. A second start brings the first window to the front. It returns false when this
// computer has no Python with GTK 3.
func (u desktopUser) gtkChat(by bool) bool {
	const py = "/usr/bin/python3" // the system's own: only that one has the GTK bindings
	if _, err := os.Stat(py); err != nil {
		return false
	}
	quiet := "HELM_CHAT_QUIET=1"
	if by {
		quiet = "HELM_CHAT_QUIET="
	}
	c := u.inSession("env", "HELM_PUBLIC_DIR="+PublicDir(), quiet, py, "-I", "-X", "utf8", "-")
	c.Dir = "/"
	c.Stdin = strings.NewReader(chatWinLinux)
	if c.Start() != nil {
		return false
	}
	done := make(chan struct{})
	go func() { _ = c.Wait(); close(done) }()
	select {
	case <-done:
		return c.ProcessState.ExitCode() == 0 // 0: the window was open already and is in front now
	case <-time.After(4 * time.Second):
	}
	chatProc, chatDone = c, done
	return true
}

// openBrowser shows the chat page as an app-style window, using Chrome, Chromium, Edge or Brave when installed, and the
// default browser otherwise.
func (u desktopUser) openBrowser(url string) {
	var c *exec.Cmd
	profile := filepath.Join(os.TempDir(), "helm-chat-"+u.uid)
	flags := []string{"--app=" + url, "--window-size=400,560", "--user-data-dir=" + profile, "--no-first-run", "--disable-extensions"}
	if runtime.GOOS == "darwin" {
		for _, app := range []string{"Google Chrome", "Microsoft Edge", "Chromium", "Brave Browser"} {
			if _, err := os.Stat("/Applications/" + app + ".app"); err == nil {
				c = u.inSession(append([]string{"open", "-n", "-W", "-a", app, "--args"}, flags...)...)
				break
			}
		}
		if c == nil {
			c = u.inSession("open", url)
		}
	} else if b := which("google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"); b != "" {
		c = u.inSession(append([]string{b}, flags...)...)
	} else if which("xdg-open") != "" {
		c = u.inSession("xdg-open", url)
	} else {
		return
	}
	if c.Start() != nil {
		return
	}
	done := make(chan struct{})
	chatProc, chatDone = c, done
	go func() { _ = c.Wait(); close(done) }()
}

// chatNotifyUser runs when the administrator writes (see chatIncoming).
func (a *Agent) chatNotifyUser(text string) {
	u, ok := activeDesktopUser()
	if !ok {
		return
	}
	a.stMu.Lock()
	s := a.tray
	a.stMu.Unlock()
	u.notify(text)
	time.Sleep(300 * time.Millisecond)
	if s.AllowSupport {
		u.openChat(s, false)
	}
}

// RunChat is `helm-agent chat`: open the chat window by hand.
func RunChat(args []string) int {
	s, err := readTrayStatus()
	if err != nil || chatURL(s) == "" {
		os.Stderr.WriteString("The Helm agent is not running on this computer.\n")
		return 1
	}
	u := desktopUser{uid: "0"}
	if cu, err := user.Current(); err == nil {
		u = desktopUser{name: cu.Username, uid: cu.Uid}
		if os.Geteuid() == 0 {
			if d, ok := activeDesktopUser(); ok {
				u = d
			}
		}
	}
	u.openChat(s, true)
	chatProcMu.Lock()
	done := chatDone
	chatProcMu.Unlock()
	if done != nil { // keep running while the window is open
		<-done
	}
	return 0
}
