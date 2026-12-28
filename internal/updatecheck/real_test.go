// Package updatecheck holds the tests that send real agents and servers good and broken updates.
package updatecheck

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"helm/internal/agent"
	"helm/internal/proto"
	"helm/internal/server"
)

// realUpdate installs the agent as the service it is on a PC and sends it good and broken updates. Only for throwaway
// machines (see the update-check workflow).
type realUpdate struct {
	t       *testing.T
	ts      *httptest.Server
	client  *http.Client
	csrf    string
	dataDir string

	key ed25519.PrivateKey
	dir string
	exe string
	id  string

	away atomic.Bool // the server is switched off, as far as agents can tell
}

// gate is the server as agents see it.
func (r *realUpdate) gate(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		p := q.URL.Path
		if r.away.Load() && (p == "/healthz" || strings.HasPrefix(p, "/ws/agent") || strings.HasPrefix(p, "/api/agent/") || strings.HasPrefix(p, "/dl/")) {
			if c, _, err := http.NewResponseController(w).Hijack(); err == nil {
				c.Close()
			}
			return
		}
		h.ServeHTTP(w, q)
	})
}

func (r *realUpdate) restartService() {
	if runtime.GOOS == "windows" { // the watcher of an update may start it first, which is fine
		_ = exec.Command("powershell", "-NoProfile", "-Command", "Restart-Service -Force "+agent.ServiceName).Run()
		return
	}
	run(r.t, "systemctl", "restart", "helm-agent")
}

func (r *realUpdate) serviceRuns() bool {
	if runtime.GOOS == "windows" {
		out, _ := exec.Command("sc.exe", "query", agent.ServiceName).Output()
		return strings.Contains(string(out), "RUNNING")
	}
	return exec.Command("systemctl", "is-active", "--quiet", "helm-agent").Run() == nil
}

// startsWithoutServer starts the service while the server is away: it has to run, show its icon with what it knew
// before, and connect by itself afterwards.
func (r *realUpdate) startsWithoutServer(version string) {
	r.t.Helper()
	r.away.Store(true)
	r.restartService()
	r.ts.CloseClientConnections()
	began := time.Now()
	var s agent.TrayStatus
	for {
		b, _ := os.ReadFile(filepath.Join(agent.PublicDir(), "status.json"))
		s = agent.TrayStatus{}
		if json.Unmarshal(b, &s) == nil && s.State == "offline" && s.Updated.After(began) {
			break
		}
		if time.Since(began) > time.Minute {
			r.t.Fatalf("status without the server: %+v\n%s", s, r.logs())
		}
		time.Sleep(200 * time.Millisecond)
	}
	if !s.ShowTray || !s.AllowSupport || !r.serviceRuns() {
		r.t.Fatalf("started without the server: running %v, %+v", r.serviceRuns(), s)
	}
	if runtime.GOOS == "windows" {
		out, _ := exec.Command("powershell", "-NoProfile", "-Command", `Get-CimInstance Win32_Process -Filter "Name='helm-agent.exe'" | ForEach-Object CommandLine`).Output()
		r.t.Logf("programs while the server is away:\n%s", out)
	}
	r.away.Store(false)
	r.wait(version, 2*time.Minute, "")
}

type job struct {
	Status string          `json:"status"`
	Err    string          `json:"err"`
	Data   json.RawMessage `json:"data"`
}

func start(t *testing.T) *realUpdate {
	const user, password = "admin", "Correct-Horse-9-Battery"
	r := &realUpdate{t: t, dir: t.TempDir(), dataDir: t.TempDir()}
	_, r.key, _ = ed25519.GenerateKey(rand.Reader)
	srv, err := server.New(server.Config{DataDir: r.dataDir, Dev: true, Version: "9.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	secret := server.NewTOTPSecret()
	if _, err := srv.Store().SetAdmin(user, password, secret); err != nil {
		t.Fatal(err)
	}
	r.ts = httptest.NewServer(r.gate(srv.Handler()))
	t.Cleanup(func() { r.ts.CloseClientConnections(); r.ts.Close(); srv.Close() })
	jar, _ := cookiejar.New(nil)
	r.client = &http.Client{Jar: jar, Timeout: time.Minute}
	st, b := r.do("POST", "/api/login", map[string]string{"user": user, "password": password, "code": server.TOTPNow(secret, time.Now())})
	var in struct{ Csrf string }
	if _ = json.Unmarshal(b, &in); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	r.csrf = in.Csrf
	return r
}

func (r *realUpdate) do(method, path string, body any) (int, []byte) {
	r.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, r.ts.URL+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", r.csrf)
	resp, err := r.client.Do(req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

func (r *realUpdate) cmd(id, name string, args any) job {
	r.t.Helper()
	st, b := r.do("POST", "/api/devices/"+id+"/cmd", map[string]any{"name": name, "args": args, "wait": 30})
	var j job
	if _ = json.Unmarshal(b, &j); st != 200 {
		r.t.Fatalf("%s: %d %s", name, st, b)
	}
	return j
}

func run(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return string(out)
}

// build makes an agent; mode names a way to be broken, empty for a real one.
func (r *realUpdate) build(version, mode string) string {
	r.t.Helper()
	out := filepath.Join(r.dir, "agent-"+version+".exe")
	pkg, ld := "helm/cmd/helm-agent", "-X main.version="+version+" -X main.updatePubKey="+hex.EncodeToString(r.key.Public().(ed25519.PublicKey))+" -X helm/internal/agent.guardWait=150s -X helm/internal/agent.macAppEvery=5s"
	if mode != "" {
		pkg, ld = "./badagent", "-X main.version="+version+" -X main.mode="+mode
	}
	cmd := exec.Command("go", "build", "-ldflags", ld, "-o", out, pkg)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("build: %v\n%s", err, b)
	}
	return out
}

func (r *realUpdate) publish(version, mode string) {
	r.t.Helper()
	b, err := os.ReadFile(r.build(version, mode))
	if err != nil {
		r.t.Fatal(err)
	}
	h := sha256.Sum256(b)
	sum := hex.EncodeToString(h[:])
	name := "helm-agent-" + version + ".exe"
	meta, _ := json.Marshal(map[string]string{"version": version, "file": name, "sha256": sum,
		"sig": base64.StdEncoding.EncodeToString(ed25519.Sign(r.key, proto.SignedMessage(version, runtime.GOOS, runtime.GOARCH, sum)))})
	dir := filepath.Join(r.dataDir, "releases", runtime.GOOS+"-"+runtime.GOARCH)
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, name), b, 0o644)
	if err := os.WriteFile(filepath.Join(dir, "latest.json"), meta, 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r *realUpdate) install() {
	t := r.t
	st, b := r.do("POST", "/api/tokens", map[string]any{"label": "real", "hours": 1, "maxUses": 1})
	var tk struct{ Token string }
	if _ = json.Unmarshal(b, &tk); st != 200 {
		t.Fatalf("token: %d %s", st, b)
	}
	first, _ := os.ReadFile(r.build("1.0.0", ""))
	if runtime.GOOS == "windows" {
		r.exe = filepath.Join(os.Getenv("ProgramFiles"), "Helm", "helm-agent.exe")
	} else {
		r.exe = "/usr/local/bin/helm-agent"
	}
	_ = os.MkdirAll(filepath.Dir(r.exe), 0o755)
	if err := os.WriteFile(r.exe, first, 0o755); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		for _, v := range [][]string{{"Server", "REG_SZ", r.ts.URL}, {"EnrollToken", "REG_SZ", tk.Token}, {"AllowInsecure", "REG_DWORD", "1"}} {
			run(t, "reg", "add", `HKLM\SOFTWARE\Helm\Agent`, "/v", v[0], "/t", v[1], "/d", v[2], "/f", "/reg:64")
		}
		run(t, "sc.exe", "create", agent.ServiceName, "binPath=", `"`+r.exe+`" service`, "start=", "auto")
		run(t, "sc.exe", "failure", agent.ServiceName, "reset=", "86400", "actions=", "restart/5000/restart/15000/restart/60000") // as build-msi.sh does
		t.Cleanup(func() {
			_ = exec.Command("sc.exe", "stop", agent.ServiceName).Run()
			_ = exec.Command("sc.exe", "delete", agent.ServiceName).Run()
		})
		run(t, "sc.exe", "start", agent.ServiceName)
	} else {
		run(t, r.exe, "configure", "--server", r.ts.URL, "--token", tk.Token)
		f, err := os.OpenFile("/etc/helm-agent/agent.conf", os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString("INSECURE=1\n")
		f.Close()
		unit, err := os.ReadFile("../../deploy/linux/helm-agent.service")
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile("/etc/systemd/system/helm-agent.service", unit, 0o644)
		run(t, "systemctl", "daemon-reload")
		run(t, "systemctl", "start", "helm-agent")
		t.Cleanup(func() { _ = exec.Command("systemctl", "stop", "helm-agent").Run() })
	}
	r.enrolled()
}

// enrolled waits for the agent's first call and approves it.
func (r *realUpdate) enrolled() {
	t := r.t
	for end := time.Now().Add(time.Minute); r.id == "" && time.Now().Before(end); time.Sleep(time.Second) {
		for _, d := range r.devices() {
			r.id = d.ID
		}
	}
	if r.id == "" {
		t.Fatal("the agent never came\n" + r.logs())
	}
	if st, b := r.do("POST", "/api/devices/"+r.id+"/approve", nil); st != 200 {
		t.Fatalf("approve: %d %s", st, b)
	}
	r.wait("1.0.0", time.Minute, "")
}

type realDevice struct {
	ID     string      `json:"id"`
	Online bool        `json:"online"`
	Hello  proto.Hello `json:"hello"`
}

func (r *realUpdate) devices() (ds []realDevice) {
	_, b := r.do("GET", "/api/devices", nil)
	_ = json.Unmarshal(b, &ds)
	return ds
}

func (r *realUpdate) logs() string {
	out := ""
	for _, n := range []string{"agent.log", "update.log", "update-pending.json"} {
		b, _ := os.ReadFile(filepath.Join(agent.DefaultDataDir(), n))
		out += "--- " + n + "\n" + string(b)
	}
	l, _ := filepath.Glob(filepath.Join(filepath.Dir(r.exe), "helm-agent*"))
	return out + fmt.Sprintln(l)
}

// wait until the PC is online on that version, with the update settled. back: the version it has to come back from.
func (r *realUpdate) wait(version string, d time.Duration, back string) proto.Hello {
	r.t.Helper()
	start := time.Now()
	for time.Since(start) < d {
		for _, x := range r.devices() {
			_, err := os.Stat(filepath.Join(agent.DefaultDataDir(), "update-pending.json"))
			if x.Online && x.Hello.Version == version && (back != "" && x.Hello.Undone != nil && x.Hello.Undone.Version == back || back == "" && os.IsNotExist(err)) {
				r.t.Logf("on %s after %s, undone: %+v", version, time.Since(start).Round(time.Second), x.Hello.Undone)
				return x.Hello
			}
		}
		time.Sleep(time.Second)
	}
	r.t.Fatalf("not on %s after %s: %+v\n%s", version, d, r.devices(), r.logs())
	return proto.Hello{}
}

func (r *realUpdate) update() {
	r.t.Helper()
	if j := r.cmd(r.id, "agent.update", nil); j.Status != "ok" || !strings.Contains(string(j.Data), "installed") {
		r.t.Fatalf("agent.update: %+v %s\n%s", j, j.Data, r.logs())
	}
}

func TestRealUpdate(t *testing.T) {
	if os.Getenv("HELM_REAL_UPDATE") == "" {
		t.Skip("installs a service; only on throwaway machines")
	}
	r := start(t)
	r.install()

	r.publish("1.1.0", "")
	r.update()
	r.wait("1.1.0", 3*time.Minute, "")

	r.startsWithoutServer("1.1.0")

	// the server goes away in the middle of an update, for longer than a version gets to connect, and the PC is
	// restarted a few times meanwhile: the new version stays
	r.publish("1.1.1", "")
	r.update()
	r.away.Store(true)
	r.ts.CloseClientConnections()
	for i := 0; i < 5; i++ {
		time.Sleep(8 * time.Second)
		r.restartService()
	}
	time.Sleep(4 * time.Minute)
	if v := strings.TrimSpace(run(t, r.exe, "version")); v != "1.1.1" || !r.serviceRuns() {
		t.Fatalf("version %s, running %v while the server is away\n%s", v, r.serviceRuns(), r.logs())
	}
	r.away.Store(false)
	r.wait("1.1.1", 4*time.Minute, "")
	r.publish("1.1.2", "") // the broken ones below have to come back to this one
	r.update()
	r.wait("1.1.2", 3*time.Minute, "")

	broken := func(version, mode, why string) {
		t.Helper()
		r.publish(version, mode)
		r.update()
		h := r.wait("1.1.2", 6*time.Minute, version)
		if h.Undone.Version != version || !strings.Contains(h.Undone.Why, why) {
			t.Fatalf("undone: %+v, want %s %q\n%s", h.Undone, version, why, r.logs())
		}
	}
	broken("1.2.0", "crash", "")
	if runtime.GOOS == "windows" { // where the previous version watches from outside
		broken("1.3.0", "dead", "does not run")
		broken("1.4.0", "mute", "did not reach")

		// an antivirus program takes the new file away while it is on trial
		r.publish("1.5.0", "")
		r.update()
		for end := time.Now().Add(time.Minute); ; time.Sleep(200 * time.Millisecond) {
			if d := r.devices(); len(d) == 1 && d[0].Online && d[0].Hello.Version == "1.5.0" {
				break
			}
			if time.Now().After(end) {
				t.Fatal("1.5.0 did not start\n" + r.logs())
			}
		}
		// not in the test's own folder: the tray icon may still run from it when that is removed
		if err := os.Rename(r.exe, filepath.Join(os.TempDir(), "quarantine.exe")); err != nil {
			t.Fatal(err)
		}
		run(t, "taskkill", "/F", "/FI", "SERVICES eq "+agent.ServiceName)
		if h := r.wait("1.1.2", 5*time.Minute, "1.5.0"); h.Undone.Version != "1.5.0" || !strings.Contains(h.Undone.Why, "removed") {
			t.Fatalf("undone: %+v\n%s", h.Undone, r.logs())
		}
	}

	// after all that, a good version still goes through, and nothing is left lying around
	r.publish("1.6.0", "")
	r.update()
	r.wait("1.6.0", 3*time.Minute, "")
	if j := r.cmd(r.id, "ping", nil); j.Status != "ok" {
		t.Fatalf("ping: %+v", j)
	}
	if l, _ := filepath.Glob(filepath.Join(filepath.Dir(r.exe), "helm-agent*")); runtime.GOOS != "windows" && len(l) != 1 {
		t.Errorf("left behind: %v", l)
	} else if len(l) > 3 {
		t.Errorf("left behind: %v", l)
	}
	t.Log(r.logs())
}

// The server on the Pi: a version that passes the self-check but does not stay up is replaced by the one before, with
// nothing but a service manager that starts the program again.
func TestRealServerUpdateIsUndone(t *testing.T) {
	if testing.Short() || runtime.GOOS != "linux" {
		t.Skip("builds and runs the real server")
	}
	dir := t.TempDir()
	exe, data := filepath.Join(dir, "helm-server"), filepath.Join(dir, "data")
	build := func(out, version string) {
		run(t, "go", "build", "-ldflags", "-X main.version="+version, "-o", out, "helm/cmd/helm-server")
	}
	build(exe+".prev", "2.0.0")
	build(exe, "2.1.0")
	_ = os.MkdirAll(data, 0o700)
	mark, _ := json.Marshal(map[string]any{"from": "2.0.0", "to": "2.1.0", "exe": exe})
	_ = os.WriteFile(filepath.Join(data, "update-pending.json"), mark, 0o600)
	version := func() string { return strings.TrimSpace(run(t, exe, "version")) }
	for i := 1; i <= 3; i++ {
		if version() != "2.1.0" {
			t.Fatalf("start %d: %s", i, version())
		}
		// an address that is not of this machine: the program stops at once, as one with a fault would
		if out, err := exec.Command(exe, "serve", "-data", data, "-listen", "192.0.2.1:1").CombinedOutput(); err == nil {
			t.Fatalf("start %d went well\n%s", i, out)
		}
	}
	if version() != "2.0.0" {
		t.Fatal("the version before was not put back")
	}
	cmd := exec.Command(exe, "serve", "-data", data, "-listen", "127.0.0.1:0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(3 * time.Second)
	_ = cmd.Process.Signal(os.Interrupt)
	_ = cmd.Wait()
	b, _ := os.ReadFile(filepath.Join(data, "db.json"))
	if !strings.Contains(string(b), `"badUpdate":"2.1.0"`) || !strings.Contains(string(b), "was undone") {
		t.Errorf("the owner is not told: %s", b)
	}
}
