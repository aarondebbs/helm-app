//go:build !windows

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"

	"helm/internal/proto"
)

// On a Mac, the update of the agent covers only this program. The menu-bar app next to it holds the chat window and
// HelmIO, which captures the screen. Once a new agent has proved itself it brings that app to its own version: it takes
// the app out of the signed package of the same version. Because it follows the agent, the app also follows the test PC
// and the Release button. The app before is kept until the new one runs, and comes back when it does not.

// macAppEvery is how often the agent compares the versions. It is a string so that a test build can shorten it.
var macAppEvery = "10m"

const (
	macAppSteady = 15 * time.Second // the new app has to run this long
	macAppStart  = time.Minute      // and has this long to get there
	chatPause    = 10 * time.Minute // someone who wrote in the chat this recently may still have it open
)

var rePlistVersion = regexp.MustCompile(`<key>CFBundleShortVersionString</key>\s*<string>([0-9A-Za-z.+-]{1,40})</string>`)

// appVersion reads the version of an app bundle; "" when it is not there or not readable.
func appVersion(app string) string {
	b, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return ""
	}
	if m := rePlistVersion.FindSubmatch(b); m != nil {
		return string(m[1])
	}
	return ""
}

// macAppVersion is what the server is told; "" on other systems and on a Mac without the app.
func macAppVersion() string {
	if !realMac() {
		return ""
	}
	return appVersion(menuApp)
}

// appSwap replaces an app bundle and goes back when the new one does not run.
type appSwap struct {
	app     string
	check   func(app string) error // looks at the new app before it is put in place
	restart func() error           // starts the app that is in place, for everyone who is signed in
	pids    func() string          // the running copies; "" when there is none
	steady  time.Duration
	limit   time.Duration
}

func (s appSwap) prev() string { return s.app + ".prev" }

// repair finishes what a power cut or a restart interrupted. It returns true when an app on trial is in place.
func (s appSwap) repair() bool {
	if _, err := os.Stat(s.prev()); err != nil {
		return false
	}
	if _, err := os.Stat(s.app); errors.Is(err, fs.ErrNotExist) {
		_ = os.Rename(s.prev(), s.app)
		return false
	}
	return true
}

// install puts next, a complete bundle on the same volume, in the place of the app.
func (s appSwap) install(next string) error {
	if err := s.check(next); err != nil {
		return err
	}
	if err := os.RemoveAll(s.prev()); err != nil {
		return err
	}
	if err := os.Rename(s.app, s.prev()); err != nil {
		return err
	}
	if err := os.Rename(next, s.app); err != nil {
		return errors.Join(err, os.Rename(s.prev(), s.app))
	}
	return nil
}

// prove starts the app and watches it. When it does not stay up, the app before is put back and started.
func (s appSwap) prove(ctx context.Context) error {
	why := s.restart()
	if why == nil {
		why = s.watch(ctx)
	}
	if why == nil {
		return os.RemoveAll(s.prev())
	}
	if ctx.Err() != nil {
		return ctx.Err() // the agent is stopping; repair sees to it at the next start
	}
	bad := s.app + ".failed"
	_ = os.RemoveAll(bad)
	if err := os.Rename(s.app, bad); err != nil {
		return errors.Join(why, err)
	}
	if err := os.Rename(s.prev(), s.app); err != nil {
		return errors.Join(why, err, os.Rename(bad, s.app))
	}
	_ = os.RemoveAll(bad)
	_ = s.restart()
	return why
}

func (s appSwap) watch(ctx context.Context) error {
	last, since := "", time.Now()
	for end := time.Now().Add(s.limit); time.Now().Before(end); {
		if now := s.pids(); now != last {
			last, since = now, time.Now()
		} else if now != "" && time.Since(since) >= s.steady {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(s.steady / 30):
		}
	}
	return errors.New("the new app does not stay open")
}

// appMark remembers a version of the app that did not work here (app-update.json).
type appMark struct {
	Version string    `json:"version"`
	Failed  int       `json:"failed"`
	At      time.Time `json:"at"`
	Why     string    `json:"why"`
}

func (a *Agent) appMarkPath() string { return filepath.Join(a.cfg.DataDir, "app-update.json") }

func (a *Agent) readAppMark() (m appMark) {
	b, err := os.ReadFile(a.appMarkPath())
	if err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (a *Agent) noteAppFailure(why error) {
	m := a.readAppMark()
	if m.Version != a.cfg.Version {
		m = appMark{Version: a.cfg.Version}
	}
	m.Failed, m.At, m.Why = m.Failed+1, time.Now(), why.Error()
	b, _ := json.Marshal(m)
	if err := os.WriteFile(a.appMarkPath(), b, 0o600); err != nil {
		a.log.Printf("Mac app: %v", err)
	}
}

// mayInstallApp follows the same rules as an agent that was undone (see mayInstall).
func (m appMark) mayInstallApp(version string) bool {
	return m.Version != version || m.Failed < maxUndone && time.Since(m.At) >= retryUndone
}

func (a *Agent) macAppLoop(ctx context.Context) {
	if !realMac() || len(a.cfg.UpdatePubKey) == 0 {
		return
	}
	_ = os.Chmod(filepath.Dir(menuApp), 0o755) // older installs made it for root only, which keeps the app from starting
	every, err := time.ParseDuration(macAppEvery)
	if err != nil {
		every = 10 * time.Minute
	}
	select { // first this version of the agent has to prove itself
	case <-ctx.Done():
		return
	case <-a.reached:
	}
	for {
		done, err := a.syncMacApp(ctx, false)
		if err != nil {
			a.log.Printf("Mac app: %v", err)
		}
		if done {
			a.log.Printf("Mac app: now version %s", a.cfg.Version)
			a.sendFrame(proto.Frame{T: proto.THello, Data: mustJSON(a.collectHello())}) // the console shows the new version
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// chatBusy is true when the person at the Mac may be in the middle of a message, which a restart of the app would lose.
func (a *Agent) chatBusy() bool {
	a.chatMu.Lock()
	defer a.chatMu.Unlock()
	last := a.chatLast
	if a.chatTold.After(last) {
		last = a.chatTold
	}
	return time.Since(last) < chatPause
}

// syncMacApp brings the menu-bar app to the version of the agent. It returns true when it did.
func (a *Agent) syncMacApp(ctx context.Context, byHand bool) (bool, error) {
	select {
	case <-a.reached:
	default: // this version of the agent is still on trial itself; macAppLoop follows when it has worked for a while
		return false, nil
	}
	s := appSwap{app: menuApp, check: func(app string) error { return checkMacApp(ctx, app, a.cfg.Version) },
		restart: restartMacApp, pids: macAppPids, steady: macAppSteady, limit: macAppStart}
	if !a.updMu.TryLock() {
		return false, nil // the agent itself is being updated
	}
	defer a.updMu.Unlock()
	onTrial := s.repair()
	have := appVersion(menuApp)
	if have == "" { // installed without the app, with the script
		return false, nil
	}
	if onTrial && have == a.cfg.Version {
		if len(macAppUsers()) == 0 {
			return false, nil
		}
		return a.proveMacApp(ctx, s)
	}
	if !newerVersion(a.cfg.Version, have) || !byHand && !a.readAppMark().mayInstallApp(a.cfg.Version) {
		return false, nil
	}
	// Without anyone signed in there is no app running, so nothing would show whether the new one works.
	if len(macAppUsers()) == 0 || a.screenInUse() || !byHand && a.chatBusy() {
		return false, nil
	}
	info, name, err := a.macAppOffer(ctx)
	if err != nil || info == nil {
		return false, err
	}
	dir, err := a.tmpDir()
	if err != nil {
		return false, err
	}
	work, err := os.MkdirTemp(dir, "macapp-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(work)
	pkg := filepath.Join(work, name)
	sum, err := a.download(ctx, a.cfg.Server+info.URL, pkg)
	if err != nil {
		return false, err
	}
	if err := VerifyRelease(a.cfg.UpdatePubKey, *info, "dist", name, sum); err != nil {
		return false, err
	}
	next := menuApp + ".new"
	defer os.RemoveAll(next)
	if err := unpackMacApp(ctx, pkg, filepath.Join(work, "x"), next); err != nil {
		return false, err
	}
	if a.screenInUse() { // opened during the download
		return false, nil
	}
	if err := s.install(next); err != nil {
		a.noteAppFailure(err)
		return false, err
	}
	return a.proveMacApp(ctx, s)
}

func (a *Agent) proveMacApp(ctx context.Context, s appSwap) (bool, error) {
	err := s.prove(ctx)
	if ctx.Err() != nil {
		return false, nil
	}
	if err != nil {
		a.noteAppFailure(err)
		return false, fmt.Errorf("version %s was taken back: %w", a.cfg.Version, err)
	}
	_ = os.Remove(a.appMarkPath())
	return true, nil
}

// macAppOffer asks the server for the package with the app of this agent's version. The package can reach the server later
// than the agent did; then the answer is empty, and the next round asks again.
func (a *Agent) macAppOffer(ctx context.Context) (*proto.UpdateInfo, string, error) {
	name := "Helm-Agent-macos-" + runtime.GOARCH + ".pkg"
	if a.cr == nil {
		return nil, name, nil
	}
	q := url.Values{"arch": {runtime.GOARCH}, "version": {a.cfg.Version}}
	req, _ := http.NewRequestWithContext(ctx, "GET", a.cfg.Server+"/api/agent/macapp?"+q.Encode(), nil)
	req.Header = a.authHeader()
	cl := a.httpClient()
	cl.Timeout = 30 * time.Second
	resp, err := cl.Do(req)
	if err != nil {
		return nil, name, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200:
	case http.StatusNoContent, http.StatusNotFound: // not there yet, or a server from before 2.1.14
		return nil, name, nil
	default:
		return nil, name, fmt.Errorf("update server answered HTTP %d", resp.StatusCode)
	}
	var info proto.UpdateInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&info); err != nil {
		return nil, name, err
	}
	if info.Version != a.cfg.Version || info.URL != "/dl/"+name {
		return nil, name, errors.New("unexpected answer about the Mac app")
	}
	return &info, name, nil
}

func macRun(ctx context.Context, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(name), err, firstLines(strings.TrimSpace(string(out)), 200))
	}
	return nil
}

// unpackMacApp takes the app out of a package and puts it at next. Nothing in the package is run.
func unpackMacApp(ctx context.Context, pkg, dir, next string) error {
	if err := macRun(ctx, "/usr/sbin/pkgutil", "--expand-full", pkg, dir); err != nil {
		return err
	}
	if err := os.RemoveAll(next); err != nil {
		return err
	}
	if err := macRun(ctx, "/usr/bin/ditto", filepath.Join(dir, "Payload", menuApp), next); err != nil {
		return err
	}
	if err := macRun(ctx, "/usr/sbin/chown", "-R", "root:wheel", next); err != nil {
		return err
	}
	return macRun(ctx, "/bin/chmod", "-R", "u=rwX,go=rX", next)
}

// checkMacApp looks at a new app before it replaces the one in use.
func checkMacApp(ctx context.Context, app, version string) error {
	if v := appVersion(app); v != version {
		return fmt.Errorf("the package holds an app of version %q, not %s", v, version)
	}
	if err := macRun(ctx, "/usr/bin/codesign", "--verify", "--strict", app); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(app, "Contents", "MacOS", "HelmMenu")); err != nil {
		return err
	}
	// HelmIO ends by itself when nobody talks to it, so this shows that it starts on this Mac.
	return macRun(ctx, filepath.Join(app, "Contents", "MacOS", "HelmIO"))
}

// macAppUsers are the ids of the people who are signed in at the screen; with fast user switching there can be several.
func macAppUsers() (uids []string) {
	for _, l := range strings.Split(cmdOut("/bin/ps", "-axo", "uid=,comm="), "\n") {
		uid, comm, _ := strings.Cut(strings.TrimSpace(l), " ")
		if strings.HasSuffix(comm, "/Dock.app/Contents/MacOS/Dock") && uid != "0" && !slices.Contains(uids, uid) {
			uids = append(uids, uid)
		}
	}
	return uids
}

func macAppPids() string {
	return strings.Join(strings.Fields(cmdOut("/usr/bin/pgrep", "-f", "^"+menuApp+"/Contents/MacOS/HelmMenu")), " ")
}

func restartMacApp() error {
	var errs []error
	for _, uid := range macAppUsers() {
		job := "gui/" + uid + "/com.helm.menu"
		if exec.Command("/bin/launchctl", "kickstart", "-k", job).Run() == nil {
			continue
		}
		// not loaded for this person yet, or switched off
		if err := macRun(context.Background(), "/bin/launchctl", "bootstrap", "gui/"+uid, "/Library/LaunchAgents/com.helm.menu.plist"); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) < len(macAppUsers()) {
		return nil
	}
	return errors.Join(errs...)
}
