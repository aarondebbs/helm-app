package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unsafe"

	"helm/internal/proto"
	"helm/internal/viewer/update"
	"helm/internal/ws"

	"golang.org/x/sys/windows/registry"
)

// The real installer, task and program, with two versions that viewer-check.yml makes. Needs an administrator, and
// leaves the computer without Helm Viewer.
func TestUpdatesItself(t *testing.T) {
	rel := os.Getenv("VIEWER_RELEASES")
	if rel == "" {
		t.Skip("VIEWER_RELEASES is not set")
	}
	shots := t.TempDir()
	snap := func(name string) { shoot(t, name) }
	const inst = `C:\Program Files\Helm Viewer`
	exe := filepath.Join(inst, "Helm-Viewer.exe")
	bytesOf := func(p string) string { b, _ := os.ReadFile(p); return string(b) }
	old, fresh := bytesOf(filepath.Join(rel, "9.9.8", update.Portable)), bytesOf(filepath.Join(rel, "9.9.9", update.Portable))
	msiexec := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("msiexec", args...).CombinedOutput(); err != nil {
			t.Fatalf("msiexec %v: %v %s", args, err, out)
		}
	}
	msilog := func() string { // UTF-16
		return strings.ReplaceAll(bytesOf(filepath.Join(inst, "update", "install.log")), "\x00", "")
	}
	log := func() string { return bytesOf(filepath.Join(inst, "update", "update.log")) }
	until := func(what string, d time.Duration, ok func() bool) {
		t.Helper()
		start := time.Now()
		for !ok() {
			if time.Since(start) > d {
				snap("failed")
				task, _ := exec.Command("schtasks", "/query", "/tn", taskName, "/v", "/fo", "list").CombinedOutput()
				t.Fatalf("%s: not within %v\nupdate.log:\n%s\ninstall.log:\n%s\n%s", what, d, log(), msilog(), task)
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Logf("%s: after %v", what, time.Since(start).Round(time.Second))
	}
	window := func() uintptr {
		h, _, _ := pFindWin.Call(uintptr(unsafe.Pointer(u16("HelmViewerWindow"))), 0)
		return h
	}
	noWindow := func() bool { return window() == 0 && !otherViewers() }
	pressButton := func() { // in the middle, a little below the middle
		var r rect
		pGetClient.Call(window(), uintptr(unsafe.Pointer(&r)))
		for y := r.B / 2; y < r.B-20 && window() != 0; y += 12 {
			lp := uintptr(uint32(r.R/2) | uint32(y)<<16)
			pPostMessage.Call(window(), wmLDown, 1, lp)
			time.Sleep(50 * time.Millisecond)
		}
	}

	// a server that offers 9.9.9
	var man struct {
		Files []struct{ Name, SHA256, Sig string }
	}
	if err := json.Unmarshal([]byte(bytesOf(filepath.Join(rel, "9.9.9", "helm-release.json"))), &man); err != nil {
		t.Fatal(err)
	}
	var spoil atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch file := r.URL.Query().Get("file"); {
		case r.URL.Path == "/ws/viewer":
			if c, err := ws.Upgrade(w, r, nil); err == nil {
				for err == nil {
					_, _, err = c.ReadMessage()
				}
			}
		case r.URL.Path == "/api/viewer/update" && r.URL.Query().Get("cur") == "9.9.8":
			for _, f := range man.Files {
				if f.Name == file {
					_ = json.NewEncoder(w).Encode(proto.UpdateInfo{Version: "9.9.9", SHA256: f.SHA256, Sig: f.Sig})
				}
			}
		case strings.HasPrefix(r.URL.Path, "/dl/"):
			b := bytesOf(filepath.Join(rel, "9.9.9", filepath.Base(r.URL.Path)))
			if spoil.Load() {
				b = b[:len(b)-1] + "x"
			}
			_, _ = w.Write([]byte(b))
		default:
			w.WriteHeader(204)
		}
	}))
	defer srv.Close()
	_ = registry.DeleteKey(registry.CURRENT_USER, viewerKey)

	// over the last version without an updater, as on everyone's computer
	before := filepath.Join(rel, "2.1.15", update.Installer)
	if _, err := os.Stat(before); err != nil {
		t.Fatal(err)
	}
	msiexec("/i", before, "/qn")
	msiexec("/i", filepath.Join(rel, "9.9.8", update.Installer), "/qn", "/l*v", filepath.Join(shots, "install-1.log"))
	if bytesOf(exe) != old {
		t.Fatal("9.9.8 is not installed")
	}
	// an update that fails at the very end leaves the version that was there
	if exec.Command("msiexec", "/i", filepath.Join(rel, "broken", update.Installer), "/qn").Run() == nil {
		t.Error("the broken installer did not fail")
	}
	if bytesOf(exe) != old {
		t.Fatal("a failed update did not leave the old version")
	}
	out, err := exec.Command("schtasks", "/query", "/tn", taskName, "/xml").CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Fatal("the installer did not add the task")
	}
	// the icon in the Start menu and in the list of apps, drawn by Windows
	ps := `Add-Type -AssemblyName System.Drawing
$l=(New-Object -ComObject WScript.Shell).CreateShortcut("$env:ProgramData\Microsoft\Windows\Start Menu\Programs\Helm Viewer.lnk"); "start menu: " + $l.IconLocation
$a=(Get-ChildItem HKLM:\SOFTWARE\Classes\Installer\Products | Get-ItemProperty | Where-Object ProductName -eq 'Helm Viewer').ProductIcon; "apps: " + $a
foreach ($p in @($l.IconLocation.Split(',')[0], $a, '` + exe + `')) { if (-not (Test-Path $p)) { throw "no $p" } }
(New-Object Drawing.Icon($a,32,32)).ToBitmap().Save('` + filepath.Join(shots, "icon-apps.png") + `')
[Drawing.Icon]::ExtractAssociatedIcon('` + exe + `').ToBitmap().Save('` + filepath.Join(shots, "icon-exe.png") + `')`
	for _, n := range []string{"icon-apps", "icon-exe"} {
		defer func() { printShot(filepath.Join(shots, n+".png"), n) }()
	}
	out, err = exec.Command("powershell", "-NoProfile", "-Command", "$ErrorActionPreference='Stop'\n"+ps).CombinedOutput()
	t.Logf("%s", out)
	if err != nil {
		t.Error("the icon is missing")
	}

	// 1. opened before there was ever a session: no server to ask
	start := func(args ...string) {
		t.Helper()
		if err := exec.Command(exe, args...).Start(); err != nil {
			t.Fatal(err)
		}
		until("the window", 20*time.Second, func() bool { return window() != 0 })
		time.Sleep(2 * time.Second)
	}
	closeIt := func() {
		t.Helper()
		pPostMessage.Call(window(), wmClose, 0, 0)
		until("the window is closed", 20*time.Second, noWindow)
	}
	start()
	snap("home-first")
	closeIt()

	// 2. a session is open: the task waits. The session also tells which server to ask.
	start("helm://viewer?server=" + url.QueryEscape(srv.URL) + "&ticket=x&name=PC")
	if s := serverOf(registry.CURRENT_USER, viewerKey); s != srv.URL {
		t.Errorf("remembered %q", s)
	}
	if err := startTask(); err != nil {
		t.Fatal(err)
	}
	until("the task waits for the window", time.Minute, func() bool { return strings.Contains(log(), "waits until") })
	if bytesOf(exe) != old {
		t.Fatal("updated under an open window")
	}

	// 3. a file that is not the signed one. Closing the window starts the task by itself.
	spoil.Store(true)
	closeIt()
	until("the changed file is refused", time.Minute, func() bool { return strings.Contains(log(), "checksum") })
	if bytesOf(exe) != old {
		t.Fatal("installed a changed file")
	}
	if _, err := os.Stat(filepath.Join(inst, "update", update.Installer)); err == nil {
		t.Error("the changed file was kept")
	}
	spoil.Store(false)

	// 4. Update now in the window
	start()
	snap("home-update")
	pressButton()
	until("the new version", 75*time.Second, func() bool { return bytesOf(exe) == fresh })
	until("the installer is done", time.Minute, func() bool {
		return strings.Contains(msilog(), "completed successfully")
	})
	if exec.Command("schtasks", "/query", "/tn", taskName).Run() != nil {
		t.Error("the task is gone after the update")
	}
	start()
	snap("home-current")
	closeIt()
	t.Logf("update.log:\n%s", log())

	// 5. someone who is not an administrator may start the task, and cannot change what it runs
	user := `$ErrorActionPreference='Stop'; $p=ConvertTo-SecureString 'Vw-9x!Test-31' -AsPlainText -Force
New-LocalUser plain -Password $p | Out-Null; Add-LocalGroupMember Users plain -ErrorAction SilentlyContinue
$c=New-Object Management.Automation.PSCredential('plain',$p)
$r=Start-Process schtasks.exe -ArgumentList '/run','/tn','"` + taskName + `"' -Credential $c -WorkingDirectory C:\ -Wait -PassThru; if ($r.ExitCode) { throw "run: $($r.ExitCode)" }
$r=Start-Process schtasks.exe -ArgumentList '/delete','/tn','"` + taskName + `"','/f' -Credential $c -WorkingDirectory C:\ -Wait -PassThru; if (-not $r.ExitCode) { throw 'a plain user deleted the task' }
$r=Start-Process cmd.exe -ArgumentList '/c','echo x > "` + inst + `\update\x.txt"' -Credential $c -WorkingDirectory C:\ -Wait -PassThru; if (Test-Path '` + inst + `\update\x.txt') { throw 'a plain user can write there' }`
	if out, err := exec.Command("powershell", "-NoProfile", "-Command", user).CombinedOutput(); err != nil {
		t.Errorf("plain user: %s", out)
	}

	// 6. a portable copy replaces itself and opens again
	dir := t.TempDir()
	own := filepath.Join(dir, "Helm-Viewer.exe")
	if err := os.WriteFile(own, []byte(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(own).Start(); err != nil {
		t.Fatal(err)
	}
	until("the portable window", 20*time.Second, func() bool { return window() != 0 })
	time.Sleep(2 * time.Second)
	first := window()
	busy, err := os.Open(own) // as a virus scanner would
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(5*time.Second, func() { busy.Close() })
	pressButton()
	until("the portable copy is new", time.Minute, func() bool { return bytesOf(own) == fresh })
	until("it opens again", 30*time.Second, func() bool { return window() != 0 && window() != first })
	time.Sleep(2 * time.Second)
	snap("portable-after")
	closeIt()
	if _, err := os.Stat(own + ".old"); err == nil {
		t.Error("the old portable copy is still there")
	}

	// 7. uninstalled: nothing is left
	msiexec("/x", filepath.Join(rel, "9.9.9", update.Installer), "/qn")
	if exec.Command("schtasks", "/query", "/tn", taskName).Run() == nil {
		t.Error("the task is still there")
	}
	if _, err := os.Stat(inst); err == nil {
		t.Error("the folder is still there")
	}
}
