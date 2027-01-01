package main

import (
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"helm/internal/agent"
	"helm/internal/proto"
	"helm/internal/viewer/update"

	"golang.org/x/sys/windows/registry"
)

// How Helm Viewer keeps itself up to date.
//
// Installed in Program Files it may not change itself. The installer therefore adds a task that Windows runs as SYSTEM:
// it asks the Helm servers this computer's users have connected to, downloads a newer installer into the program's own folder
// (which only administrators can write to), checks its signature and runs it. Anyone may start the task, which a window does
// when it closes and knows of a newer version, but nobody can tell the task what to install.
//
// A copy that was started from any other folder replaces its own file when its window closes.

// updatePubKey is the hex release key, set at build time (see build.sh). Without it nothing is ever installed.
var updatePubKey = ""

const (
	taskName  = "Helm Viewer update"
	viewerKey = `Software\Helm Viewer`
)

func releaseKey() (ed25519.PublicKey, error) {
	b, err := hex.DecodeString(updatePubKey)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("this build has no release key and does not update itself")
	}
	return b, nil
}

func system32(name string) string {
	dir := os.Getenv("SystemRoot")
	if dir == "" {
		dir = `C:\Windows`
	}
	return filepath.Join(dir, "System32", name)
}

func quiet(name string, args ...string) *exec.Cmd {
	c := exec.Command(system32(name), args...)
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

// ---- the task ----

const taskXML = `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo>
    <Author>Helm</Author>
    <Description>Keeps Helm Viewer up to date. It installs only versions signed by Helm, and waits while a remote screen is open.</Description>
    <SecurityDescriptor>D:(A;;FA;;;BA)(A;;FA;;;SY)(A;;GRGX;;;AU)</SecurityDescriptor>
  </RegistrationInfo>
  <Triggers>
    <LogonTrigger><Enabled>true</Enabled><Delay>PT5M</Delay></LogonTrigger>
    <TimeTrigger>
      <Repetition><Interval>PT4H</Interval><StopAtDurationEnd>false</StopAtDurationEnd></Repetition>
      <StartBoundary>2027-01-01T00:20:00</StartBoundary><Enabled>true</Enabled><RandomDelay>PT30M</RandomDelay>
    </TimeTrigger>
  </Triggers>
  <Principals><Principal id="Author"><UserId>S-1-5-18</UserId><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <ExecutionTimeLimit>PT1H</ExecutionTimeLimit>
  </Settings>
  <Actions Context="Author"><Exec><Command>%s</Command><Arguments>--update</Arguments></Exec></Actions>
</Task>
`

// updateDir is where the task works. It lies in Program Files, so only administrators can change what is in it.
func updateDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if !installedCopy(exe) { // elsewhere anyone might change the files before SYSTEM runs them
		return "", errors.New("not in Program Files")
	}
	dir := filepath.Join(filepath.Dir(exe), "update")
	return dir, os.MkdirAll(dir, 0o755)
}

// addTask is run by the installer.
func addTask() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir, err := updateDir()
	if err != nil {
		return err
	}
	cmd := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(`"` + exe + `"`)
	u := utf16.Encode([]rune("\uFEFF" + fmt.Sprintf(taskXML, cmd)))
	b := make([]byte, 0, len(u)*2)
	for _, c := range u {
		b = append(b, byte(c), byte(c>>8))
	}
	p := filepath.Join(dir, "task.xml")
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return err
	}
	defer os.Remove(p)
	if out, err := quiet("schtasks.exe", "/create", "/tn", taskName, "/xml", p, "/f").CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func startTask() error { return quiet("schtasks.exe", "/run", "/tn", taskName).Run() }

// updateLog keeps the last words of the task in update\update.log.
func updateLog(dir, format string, v ...any) {
	p := filepath.Join(dir, "update.log")
	if fi, err := os.Stat(p); err == nil && fi.Size() > 256<<10 {
		_ = os.Remove(p)
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s  %s  %s\n", time.Now().Format("2006-01-02 15:04:05"), version, fmt.Sprintf(format, v...))
}

// runTask is what the task does. It leaves before the installer replaces the program it runs from.
func runTask() {
	dir, err := updateDir()
	if err != nil {
		return
	}
	if msg, err := updateInstalled(dir); err != nil {
		updateLog(dir, "error: %v", err)
	} else if msg != "" {
		updateLog(dir, "%s", msg)
	}
}

func updateInstalled(dir string) (string, error) {
	pub, err := releaseKey()
	if err != nil {
		return "", err
	}
	msi := filepath.Join(dir, update.Installer)
	_ = os.Remove(msi) // from the last time
	ctx := context.Background()
	var best *proto.UpdateInfo
	var from string
	var failed error
	for _, srv := range knownServers() {
		in, err := update.Check(ctx, srv, update.Installer, version)
		if err != nil {
			failed = err
		} else if in != nil && (best == nil || agent.NewerVersion(in.Version, best.Version)) {
			best, from = in, srv
		}
	}
	if best == nil {
		return "", failed
	}
	if !mayTry(best.Version) {
		return "", nil
	}
	if !windowsClosed(30 * time.Second) {
		return best.Version + " waits until no Helm Viewer window is open", nil
	}
	if err := update.Fetch(ctx, from, update.Installer, best, pub, msi); err != nil {
		return "", err
	}
	if !windowsClosed(0) { // opened during the download
		return best.Version + " waits until no Helm Viewer window is open", nil
	}
	countTry(best.Version)
	if err := quiet("msiexec.exe", "/i", msi, "/qn", "/norestart", "/l*", filepath.Join(dir, "install.log")).Start(); err != nil {
		return "", err
	}
	return "installing " + best.Version, nil
}

// An installer that fails is not started over and over: after three times it gets a day's rest.
func mayTry(v string) bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, viewerKey, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return true
	}
	defer k.Close()
	tried, _, _ := k.GetStringValue("TriedVersion")
	n, _, _ := k.GetIntegerValue("Tries")
	at, _, _ := k.GetIntegerValue("TriedAt")
	return tried != v || n%3 != 0 || time.Since(time.Unix(int64(at), 0)) > 24*time.Hour
}

func countTry(v string) {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, viewerKey, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return
	}
	defer k.Close()
	n := uint64(0)
	if tried, _, _ := k.GetStringValue("TriedVersion"); tried == v {
		n, _, _ = k.GetIntegerValue("Tries")
	}
	_ = k.SetStringValue("TriedVersion", v)
	_ = k.SetDWordValue("Tries", uint32(n+1))
	_ = k.SetQWordValue("TriedAt", uint64(time.Now().Unix()))
}

// windowsClosed waits until no other Helm Viewer runs on this computer, for anyone signed in to it.
func windowsClosed(wait time.Duration) bool {
	for end := time.Now().Add(wait); ; time.Sleep(time.Second) {
		if !otherViewers() {
			return true
		}
		if !time.Now().Before(end) {
			return false
		}
	}
}

func otherViewers() bool {
	snap, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(snap)
	e := syscall.ProcessEntry32{Size: uint32(unsafe.Sizeof(syscall.ProcessEntry32{}))}
	for err = syscall.Process32First(snap, &e); err == nil; err = syscall.Process32Next(snap, &e) {
		if int(e.ProcessID) != os.Getpid() && strings.EqualFold(syscall.UTF16ToString(e.ExeFile[:]), "Helm-Viewer.exe") {
			return true
		}
	}
	return false
}

// ---- which server ----

// rememberServer keeps the server of a session that worked; updates come from it.
func rememberServer(addr string) {
	if addr = update.Origin(addr); addr == "" {
		return
	}
	if k, _, err := registry.CreateKey(registry.CURRENT_USER, viewerKey, registry.SET_VALUE); err == nil {
		_ = k.SetStringValue("Server", addr)
		k.Close()
	}
}

func serverOf(root registry.Key, path string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	s, _, _ := k.GetStringValue("Server")
	return update.Origin(s)
}

// knownServers are those of everyone who is signed in to this computer.
func knownServers() []string {
	var out []string
	seen := map[string]bool{"": true}
	users, _ := registry.USERS.ReadSubKeyNames(-1)
	for _, u := range users {
		if s := serverOf(registry.USERS, u+`\`+viewerKey); !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---- a window ----

var (
	portable bool
	home     bool // opened from the Start menu, without a PC
	// what the search for a newer version has come to
	updState   atomic.Int32
	newVersion atomic.Pointer[proto.UpdateInfo]
	newFrom    atomic.Value // string: the server that has it
	restart    bool         // open again after the portable copy has replaced itself
)

const (
	updNone       = iota // nobody has looked yet
	updChecking          // looking
	updCurrent           // this is the newest
	updAvailable         // newVersion is there
	updFailed            // the server could not be reached
	updNoServer          // no PC has been opened yet, so there is no server to ask
	updNotStarted        // Windows did not start the task
)

// look asks the server for a newer version and tells the window.
func look(server string) {
	if _, err := releaseKey(); err != nil {
		return
	}
	if server == "" {
		updState.Store(updNoServer)
	} else {
		updState.Store(updChecking)
		file := update.Installer
		if portable {
			file = update.Portable
		}
		in, err := update.Check(context.Background(), server, file, version)
		switch {
		case err != nil:
			updState.Store(updFailed)
		case in == nil:
			updState.Store(updCurrent)
		default:
			newFrom.Store(server)
			newVersion.Store(in)
			updState.Store(updAvailable)
		}
	}
	pPostMessage.Call(hwnd, msgUpdate, 0, 0)
}

// afterClose installs what the window found, now that it is gone.
func afterClose() {
	in := newVersion.Load()
	if in == nil {
		return
	}
	if !portable {
		_ = startTask()
		return
	}
	from, _ := newFrom.Load().(string)
	exe, err := os.Executable()
	if err == nil {
		err = replaceSelf(exe, from, in)
	}
	if restart {
		if err != nil {
			box("The update did not work: "+err.Error(), "Helm Viewer", 0x10)
			return
		}
		_ = exec.Command(exe).Start()
	}
}

// replaceSelf puts the new version in the place of a portable copy. Windows lets a running program be renamed, not overwritten.
func replaceSelf(exe, from string, in *proto.UpdateInfo) error {
	pub, err := releaseKey()
	if err != nil {
		return err
	}
	fresh, old := exe+".new", exe+".old"
	if err := update.Fetch(context.Background(), from, update.Portable, in, pub, fresh); err != nil {
		return err
	}
	_ = os.Remove(old)
	if err := rename(exe, old); err != nil {
		_ = os.Remove(fresh)
		return err
	}
	if err := rename(fresh, exe); err != nil {
		_ = rename(old, exe)
		return err
	}
	return nil
}

// rename tries for a while: a virus scanner or a backup may just be reading the file.
func rename(from, to string) (err error) {
	for range 40 {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}
