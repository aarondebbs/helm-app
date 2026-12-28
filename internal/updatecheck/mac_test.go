package updatecheck

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"helm/internal/agent"
	"helm/internal/proto"
)

const (
	macApp  = "/Library/Application Support/Helm/HelmMenu.app"
	macConf = "/Library/Application Support/Helm/agent.conf"
)

// pkg builds the Mac package of a version. broken makes a menu-bar app that stops at once.
func (r *realUpdate) pkg(version string, broken bool) string {
	r.t.Helper()
	out := filepath.Join(r.dir, version+".pkg")
	inst := "../../installer"
	if broken {
		inst = filepath.Join(r.dir, "broken", "installer")
		run(r.t, "ditto", "../../installer", inst)
		run(r.t, "ditto", "../../deploy", filepath.Join(r.dir, "broken", "deploy"))
		f := filepath.Join(inst, "macos", "HelmMenu.swift")
		b, _ := os.ReadFile(f)
		s := strings.Replace(string(b), "let app = NSApplication.shared", "exit(1)\nlet app = NSApplication.shared", 1)
		if s == string(b) {
			r.t.Fatal("could not break the app")
		}
		_ = os.WriteFile(f, []byte(s), 0o644)
	}
	run(r.t, inst+"/build-pkg.sh", version, r.build(version, ""), runtime.GOARCH, out)
	return out
}

// offerPkg puts a package on the server the way an import from GitHub does.
func (r *realUpdate) offerPkg(version, file string) {
	r.t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		r.t.Fatal(err)
	}
	h := sha256.Sum256(b)
	name, sum := "Helm-Agent-macos-"+runtime.GOARCH+".pkg", hex.EncodeToString(h[:])
	sig, _ := json.Marshal(map[string]string{"name": name, "kind": "dist", "sha256": sum,
		"sig": base64.StdEncoding.EncodeToString(ed25519.Sign(r.key, proto.SignedMessage(version, "dist", name, sum)))})
	dir := filepath.Join(r.dataDir, "dist")
	_ = os.MkdirAll(dir, 0o755)
	for n, d := range map[string][]byte{name: b, name + ".sig": sig, name + ".version": []byte(version)} {
		if err := os.WriteFile(filepath.Join(dir, n), d, 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
}

func macMenuPid() string {
	out, _ := exec.Command("pgrep", "-x", "HelmMenu").Output()
	return strings.TrimSpace(string(out))
}

// macState says what launchd and the system know about the menu-bar app.
func macState() string {
	out, _ := exec.Command("sh", "-c", `stat -f 'at the screen: %Su' /dev/console; ps -axo user,pid,etime,comm | grep -iE 'helm|/Dock$'
for u in $(ps -axo uid=,comm= | awk '/\/Dock$/ {print $1}' | sort -u); do launchctl print gui/$u/com.helm.menu 2>&1 | grep -E 'state|pid|runs|exit|Could not' ; done
ls -t /Users/*/Library/Logs/DiagnosticReports/HelmMenu* /Library/Logs/DiagnosticReports/HelmMenu* 2>/dev/null | head -3
ls -l "/Library/Application Support/Helm" "/Library/Application Support/Helm/HelmMenu.app/Contents/MacOS"
log show --last 3m --predicate 'process == "launchd" AND eventMessage CONTAINS "com.helm.menu"' 2>/dev/null | tail -15`).CombinedOutput()
	return string(out)
}

func (r *realUpdate) waitApp(version string, d time.Duration) {
	r.t.Helper()
	start := time.Now()
	for time.Since(start) < d {
		_, prev := os.Stat(macApp + ".prev")
		if ds := r.devices(); len(ds) == 1 && ds[0].Hello.App == version && os.IsNotExist(prev) && macMenuPid() != "" {
			r.t.Logf("app %s after %s", version, time.Since(start).Round(time.Second))
			return
		}
		time.Sleep(time.Second)
	}
	r.t.Fatalf("the app is not on %s: %+v, pid %q\n%s", version, r.devices(), macMenuPid(), r.logs()+macState())
}

// The package is opened once, as at a client. From then on the agent and the menu-bar app update without it.
func TestRealMacApp(t *testing.T) {
	if os.Getenv("HELM_REAL_UPDATE") == "" || runtime.GOOS != "darwin" {
		t.Skip("installs a service on a Mac; only on throwaway machines")
	}
	r := start(t)
	r.exe = "/usr/local/bin/helm-agent"
	st, b := r.do("POST", "/api/tokens", map[string]any{"label": "real", "hours": 1, "maxUses": 1})
	var tk struct{ Token string }
	if _ = json.Unmarshal(b, &tk); st != 200 {
		t.Fatalf("token: %d %s", st, b)
	}
	first := r.pkg("1.0.0", false)
	// configure is what the install script runs, so this Mac was set up with the script first
	run(t, r.build("1.0.0", ""), "configure", "--server", r.ts.URL, "--token", tk.Token)
	f, err := os.OpenFile(macConf, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("INSECURE=1\n")
	f.Close()
	run(t, "installer", "-pkg", first, "-target", "/")
	r.enrolled()
	r.waitApp("1.0.0", time.Minute)
	pid := macMenuPid()

	// newest puts the agent on a published version. It may have found that by itself while the package was being built.
	newest := func(version string) {
		t.Helper()
		if ds := r.devices(); len(ds) == 1 && ds[0].Hello.Version != version {
			r.cmd(r.id, "agent.update", nil)
		}
		r.wait(version, 4*time.Minute, "")
	}

	// the agent comes first; its package reaches the server later, as it does when GitHub has no Mac free
	r.publish("1.1.0", "")
	r.update()
	r.wait("1.1.0", 4*time.Minute, "")
	time.Sleep(15 * time.Second)
	r.waitApp("1.0.0", 10*time.Second)
	if macMenuPid() != pid {
		t.Error("the app was restarted for nothing")
	}
	r.offerPkg("1.1.0", r.pkg("1.1.0", false))
	r.waitApp("1.1.0", 2*time.Minute)
	if macMenuPid() == pid {
		t.Error("the old app still runs")
	}
	t.Log(run(t, "codesign", "-dvv", "-r-", macApp))
	t.Log(run(t, "ls", "-lR", macApp))

	// an app that does not stay open is taken back, and the agent stays
	r.publish("1.2.0", "")
	r.offerPkg("1.2.0", r.pkg("1.2.0", true))
	newest("1.2.0")
	for end := time.Now().Add(3 * time.Minute); ; time.Sleep(time.Second) {
		if b, _ := os.ReadFile(filepath.Join(agent.DefaultDataDir(), "app-update.json")); len(b) > 0 {
			t.Logf("noted: %s", b)
			break
		}
		if time.Now().After(end) {
			t.Fatal("the broken app was not noticed\n" + r.logs())
		}
	}
	r.waitApp("1.1.0", time.Minute)

	// a package that someone changed on the server is refused
	good := r.pkg("1.3.0", false)
	r.offerPkg("1.3.0", good)
	changed := filepath.Join(r.dataDir, "dist", "Helm-Agent-macos-"+runtime.GOARCH+".pkg")
	orig, _ := os.ReadFile(changed)
	_ = os.WriteFile(changed, append(orig, 'x'), 0o644)
	r.publish("1.3.0", "")
	newest("1.3.0")
	time.Sleep(20 * time.Second)
	r.waitApp("1.1.0", 10*time.Second)
	if !strings.Contains(r.logs(), "checksum") {
		t.Error("no word about the changed package\n" + r.logs())
	}
	r.offerPkg("1.3.0", good)
	r.waitApp("1.3.0", 2*time.Minute)

	if j := r.cmd(r.id, "agent.uninstall", nil); j.Status != "ok" {
		t.Errorf("uninstall: %+v", j)
	}
	time.Sleep(10 * time.Second)
	for _, p := range []string{macApp, r.exe, "/Library/LaunchAgents/com.helm.menu.plist"} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s is still there", p)
		}
	}
	if p := macMenuPid(); p != "" {
		t.Errorf("the app still runs: %s", p)
	}
}
