package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"helm/internal/proto"
)

// An update of the agent keeps the previous program until the new one has reached the server. A new version that keeps
// stopping, or that cannot connect, is replaced by the previous one, so a bad release can not cut off a machine for good.
// On Windows the previous program also watches the new one from the outside (superviseUpdate), because an antivirus
// program may take the new file away, and then nothing of it is left to notice.

type updateMark struct {
	From   string    `json:"from"`
	To     string    `json:"to"`
	Exe    string    `json:"exe"`
	Starts int       `json:"starts"`
	Undone bool      `json:"undone,omitempty"`
	At     time.Time `json:"at,omitempty"` // when it was undone
	Failed int       `json:"failed,omitempty"`
	Why    string    `json:"why,omitempty"`
}

// guardWait is how long a new version may take to reach the server. It is a string so that a test build can shorten it.
var guardWait = "30m"

func guardConnect() time.Duration {
	if d, err := time.ParseDuration(guardWait); err == nil && d > 0 {
		return d
	}
	return 30 * time.Minute
}

const (
	guardStarts = 4              // this many starts without reaching the server put the previous version back
	guardSettle = time.Minute    // connected for this long counts as working
	retryUndone = 24 * time.Hour // an undone version is tried again after a day: perhaps only the network was down
	maxUndone   = 3              // but not for ever
	guardProbes = 12             // how often the previous version tries the server during guardConnect
)

func (a *Agent) markPath() string { return updateMarkPath(a.cfg.DataDir) }

func updateMarkPath(dir string) string { return filepath.Join(dir, "update-pending.json") }

func readUpdateMark(dir string) *updateMark {
	b, err := os.ReadFile(updateMarkPath(dir))
	if err != nil {
		return nil
	}
	var m updateMark
	if json.Unmarshal(b, &m) != nil || m.Exe == "" {
		_ = os.Remove(updateMarkPath(dir))
		return nil
	}
	return &m
}

func (m *updateMark) save(dir string) error {
	b, _ := json.Marshal(m)
	tmp := updateMarkPath(dir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return patiently(func() error { return os.Rename(tmp, updateMarkPath(dir)) })
}

func removeMark(dir string) error { return removeFile(updateMarkPath(dir)) }

func removeFile(path string) error {
	return patiently(func() error {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	})
}

// patiently tries again for two seconds on Windows, where a file cannot be replaced or removed while another process
// (the watcher, a virus scanner) happens to be reading it.
func patiently(fn func() error) error {
	err := fn()
	for i := 0; err != nil && runtime.GOOS == "windows" && i < 20; i++ {
		time.Sleep(100 * time.Millisecond)
		err = fn()
	}
	return err
}

// nextProgram and prevProgram name the files next to the installed program during an update.
func nextProgram(exe string) string { return besideProgram(exe, "new") }
func prevProgram(exe string) string { return besideProgram(exe, "prev") }

func besideProgram(exe, what string) string {
	if runtime.GOOS == "windows" { // it only runs files that end in .exe
		return strings.TrimSuffix(exe, ".exe") + "." + what + ".exe"
	}
	return exe + "." + what
}

// undo puts the previous program back. Outside Windows that is one step.
func (m *updateMark) undo(dir, why string) error {
	prev := prevProgram(m.Exe)
	if runtime.GOOS == "windows" { // a running program can be renamed there, but not replaced
		if _, err := os.Stat(prev); err != nil {
			return err
		}
		failed := asideName(m.Exe)
		moved := patiently(func() error { return os.Rename(m.Exe, failed) })
		if moved != nil && !errors.Is(moved, os.ErrNotExist) {
			return moved
		}
		if err := patiently(func() error { return os.Rename(prev, m.Exe) }); err != nil {
			if moved == nil {
				_ = os.Rename(failed, m.Exe)
			}
			return err
		}
	} else if err := os.Rename(prev, m.Exe); err != nil {
		return err
	}
	m.Undone, m.Why, m.At, m.Starts = true, why, time.Now(), 0
	m.Failed++
	return m.save(dir)
}

// GuardUpdate is called when the service starts. It returns true when the previous version was put back; the process must
// then exit, and systemd or launchd starts that one.
func GuardUpdate(dir, version string, l *log.Logger) bool {
	m := readUpdateMark(dir)
	if m == nil || m.Undone {
		return false
	}
	if m.To != version { // installed by hand or by a package since
		_ = removeMark(dir)
		_ = os.Remove(prevProgram(m.Exe))
		return false
	}
	m.Starts++
	if m.Starts >= guardStarts {
		if err := m.undo(dir, "it stopped each time before it reached the server"); err != nil {
			l.Printf("update to %s keeps failing and version %s could not be put back: %v", m.To, m.From, err)
			return false
		}
		l.Printf("update to %s kept failing; went back to %s", m.To, m.From)
		return true
	}
	if err := m.save(dir); err != nil {
		l.Printf("update: %v", err)
	}
	return false
}

// forgetStarts is called when the agent was told to stop, or has run for a while: then it did not stop because of a
// fault. Without it, a PC that is restarted a few times while the server is away would lose a good update.
func (a *Agent) forgetStarts() {
	a.markMu.Lock()
	defer a.markMu.Unlock()
	m := readUpdateMark(a.cfg.DataDir)
	if m == nil || m.Undone || m.To != a.cfg.Version || m.Starts == 0 {
		return
	}
	m.Starts = 0
	if err := m.save(a.cfg.DataDir); err != nil {
		a.log.Printf("update: %v", err)
	}
}

// previousConnects asks the previous version whether it would reach the server now ("helm-agent check"). When it would
// not either, the server or the network is away, which says nothing about the new version. A program that cannot tell
// counts as yes.
func previousConnects(ctx context.Context, prev string) bool {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, prev, "check")
	hideWindow(cmd)
	out, _ := cmd.Output() // its exit code also covers things that do not matter here
	return !strings.HasPrefix(string(out), "Helm agent ") || strings.Contains(string(out), identityAccepted)
}

// watchUpdate puts the previous version back when this one has not reached the server in time, although the previous one
// would. exit ends the process.
func (a *Agent) watchUpdate(ctx context.Context, wait time.Duration, exit func()) {
	m := readUpdateMark(a.cfg.DataDir)
	if m == nil || m.Undone || m.To != a.cfg.Version {
		return
	}
	// Counted in small steps: the hours a laptop spends asleep must not use up the time.
	const steps = 60
	told := false
	for n := 1; n <= steps; n++ {
		select {
		case <-ctx.Done():
			return
		case <-a.reached:
			return
		case <-time.After(wait / steps):
		}
		if n == steps/guardProbes {
			a.forgetStarts()
		}
		if n%(steps/guardProbes) == 0 && !previousConnects(ctx, prevProgram(m.Exe)) {
			if n = 0; !told {
				told = true
				a.log.Printf("update to %s: version %s cannot reach the server now either; waiting for the server", m.To, m.From)
			}
		}
	}
	select { // it may have got through during the last try
	case <-ctx.Done():
		return
	case <-a.reached:
		return
	default:
	}
	if err := m.undo(a.cfg.DataDir, "it did not reach the server"); err != nil {
		a.log.Printf("update to %s did not reach the server and version %s could not be put back: %v", m.To, m.From, err)
		return
	}
	a.log.Printf("update to %s did not reach the server; going back to %s", m.To, m.From)
	exit()
}

// confirmUpdate is called when the server has accepted the connection: this version works.
func (a *Agent) confirmUpdate() {
	a.reachedOnce.Do(func() {
		close(a.reached)
		a.markMu.Lock()
		defer a.markMu.Unlock()
		m := readUpdateMark(a.cfg.DataDir)
		if m == nil || m.Undone || m.To != a.cfg.Version {
			return
		}
		if err := removeMark(a.cfg.DataDir); err != nil {
			a.log.Printf("update to %s works, but that could not be noted: %v", m.To, err)
			return
		}
		_ = os.Remove(prevProgram(m.Exe)) // on Windows it may still be running; CleanupOldBinary removes it later
		a.log.Printf("update to %s works", m.To)
	})
}

// mayInstall says whether a version may be installed on its own; one that was undone here has to wait. byHand is an
// administrator pressing the update button, who may always try again.
func (a *Agent) mayInstall(version string, byHand bool) error {
	m := readUpdateMark(a.cfg.DataDir)
	if m == nil || !m.Undone || m.To != version || byHand {
		return nil
	}
	if m.Failed >= maxUndone {
		return fmt.Errorf("version %s was undone %d times on this machine (%s); use Update agent now to try it again", version, m.Failed, m.Why)
	}
	if time.Since(m.At) < retryUndone {
		return fmt.Errorf("version %s was undone on this machine (%s); it is tried again a day later", version, m.Why)
	}
	return nil
}

// undone is what the server is told about an update that was taken back here.
func (a *Agent) undone() *proto.UndoneUpdate {
	m := readUpdateMark(a.cfg.DataDir)
	if m == nil || !m.Undone {
		return nil
	}
	return &proto.UndoneUpdate{Version: m.To, Why: m.Why, At: m.At}
}

// asideName is an unused name for a program file that is on its way out.
func asideName(exe string) string {
	return fmt.Sprintf("%s.old-%d", exe, time.Now().UnixNano())
}

// installAgent puts the program next to the running one, runs it once, keeps the running one as prevProgram and swaps
// them. Outside Windows there is no moment without a program at exe.
func (a *Agent) installAgent(ctx context.Context, exe, newExe, version string) error {
	b, err := os.ReadFile(newExe)
	if err != nil {
		return err
	}
	next, prev := nextProgram(exe), prevProgram(exe)
	if err := writeProgram(next, b); err != nil {
		_ = os.Remove(next)
		return err
	}
	if err := selfCheck(ctx, next, version); err != nil { // here, not in the data folder, which may not allow running programs
		_ = os.Remove(next)
		return err
	}
	if err := os.Remove(prev); err != nil && !errors.Is(err, os.ErrNotExist) {
		if os.Rename(prev, asideName(exe)) != nil { // on Windows one that still runs can be moved away
			_ = os.Remove(next)
			return err
		}
	}
	lerr := errors.ErrUnsupported // Windows needs a file of its own: a linked one counts as running, too
	if runtime.GOOS != "windows" {
		lerr = os.Link(exe, prev)
	}
	if lerr != nil {
		old, rerr := os.ReadFile(exe)
		if rerr == nil {
			rerr = writeProgram(prev, old)
		}
		if rerr != nil {
			_ = os.Remove(next)
			return rerr
		}
	}
	m := &updateMark{From: a.cfg.Version, To: version, Exe: exe}
	if old := readUpdateMark(a.cfg.DataDir); old != nil && old.Undone && old.To == version {
		m.Failed = old.Failed
	}
	if err := m.save(a.cfg.DataDir); err != nil {
		_ = os.Remove(next)
		return err
	}
	if err := swapProgram(next, exe); err != nil {
		_ = os.Remove(next)
		_ = removeMark(a.cfg.DataDir)
		return err
	}
	return nil
}

func swapProgram(next, exe string) error {
	if runtime.GOOS != "windows" {
		return os.Rename(next, exe)
	}
	old := asideName(exe)
	if err := os.Rename(exe, old); err != nil {
		return err
	}
	if err := patiently(func() error { return os.Rename(next, exe) }); err != nil {
		_ = os.Rename(old, exe)
		return err
	}
	return nil
}

// service is the installed agent as seen from outside.
type service interface {
	Running() bool
	Start() error
	Stop() error
}

// superviseUpdate restarts the agent on its new version and stays until that version has reached the server. When it does
// not run, or does not get there in time, the previous version is put back. It runs in the previous program.
func superviseUpdate(ctx context.Context, dir string, sv service, every, down, limit time.Duration, l *log.Logger) {
	first := readUpdateMark(dir)
	if first == nil || first.Undone {
		return
	}
	if err := sv.Stop(); err != nil {
		l.Printf("stop: %v", err)
	}
	if err := sv.Start(); err != nil {
		l.Printf("start: %v", err)
	}
	why := ""
	gone := 0
	told := false
	var waited, off, probed time.Duration // counted in steps, so that sleep does not use up the time
	for why == "" {
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
		if _, err := os.Stat(updateMarkPath(dir)); errors.Is(err, os.ErrNotExist) {
			if gone++; gone >= 2 { // twice, because the file is replaced now and then
				l.Printf("version %s works", first.To)
				return
			}
			continue
		}
		gone = 0
		if m := readUpdateMark(dir); m != nil && (m.Undone || m.To != first.To) {
			l.Printf("version %s was already taken back or replaced", first.To)
			if m.Undone && !sv.Running() { // sooner than the service manager would
				if err := sv.Start(); err != nil {
					l.Printf("start: %v", err)
				}
			}
			return
		}
		waited += every
		probed += every
		if sv.Running() {
			off = 0
		} else if off += every; off >= down {
			why = "it does not run on this PC"
			if _, err := os.Stat(first.Exe); err != nil {
				why = "its program file was removed, perhaps by an antivirus program"
			}
		} else if err := sv.Start(); err != nil {
			l.Printf("start: %v", err)
		}
		if why == "" && (probed >= limit/guardProbes || waited >= limit) {
			probed = 0
			if !previousConnects(ctx, prevProgram(first.Exe)) {
				if waited = 0; !told {
					told = true
					l.Printf("version %s cannot reach the server now either; waiting for the server", first.From)
				}
			}
		}
		if waited >= limit {
			why = "it did not reach the server"
		}
	}
	if err := sv.Stop(); err != nil {
		l.Printf("stop: %v", err)
	}
	m := readUpdateMark(dir) // it may have settled while the service was stopping
	if _, err := os.Stat(updateMarkPath(dir)); err == nil && m == nil {
		m = first
	}
	if m != nil && !m.Undone {
		if err := m.undo(dir, why); err != nil {
			l.Printf("version %s could not be put back: %v", m.From, err)
		} else {
			l.Printf("%s: %s; went back to %s", m.To, why, m.From)
		}
	}
	for i := 0; i < 10; i++ {
		if err := sv.Start(); err == nil || sv.Running() {
			return
		} else {
			l.Printf("start: %v", err)
		}
		time.Sleep(every)
	}
}

// selfCheck runs a downloaded program once: it must start on this machine and report the announced version.
func selfCheck(ctx context.Context, path, version string) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return fmt.Errorf("the new version failed its self-check, nothing was changed: %w", err)
	}
	if got := strings.TrimSpace(string(out)); got != version {
		return fmt.Errorf("the new version failed its self-check, nothing was changed: it reports %q", firstLines(got, 40))
	}
	return nil
}

func writeProgram(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	serr := f.Sync()
	return errors.Join(werr, serr, f.Close(), os.Chmod(path, 0o755))
}
