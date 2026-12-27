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
	"strings"
	"time"
)

// On Linux and macOS an update of the agent keeps the previous program until the new one has reached the server. A new
// version that keeps stopping, or that cannot connect, is replaced by the previous one, so a bad release can not cut off
// a machine for good. (Windows keeps its own copy, see applyUpdate in plat_windows.go.)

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

const (
	guardStarts  = 4                // this many starts without reaching the server put the previous version back
	guardConnect = 30 * time.Minute // and so does this long without reaching it
	guardSettle  = time.Minute      // connected for this long counts as working
	retryUndone  = 24 * time.Hour   // an undone version is tried again after a day: perhaps only the network was down
	maxUndone    = 3                // but not for ever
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
	return os.Rename(tmp, updateMarkPath(dir))
}

// undo puts the previous program back in one step.
func (m *updateMark) undo(dir, why string) error {
	if err := os.Rename(m.Exe+".prev", m.Exe); err != nil {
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
		_ = os.Remove(updateMarkPath(dir))
		_ = os.Remove(m.Exe + ".prev")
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

// watchUpdate puts the previous version back when this one has not reached the server in time. exit ends the process.
func (a *Agent) watchUpdate(ctx context.Context, wait time.Duration, exit func()) {
	m := readUpdateMark(a.cfg.DataDir)
	if m == nil || m.Undone || m.To != a.cfg.Version {
		return
	}
	select {
	case <-ctx.Done():
		return
	case <-a.reached:
		return
	case <-time.After(wait):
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
		m := readUpdateMark(a.cfg.DataDir)
		if m == nil || m.Undone || m.To != a.cfg.Version {
			return
		}
		_ = os.Remove(a.markPath())
		_ = os.Remove(m.Exe + ".prev")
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

// installAgent puts the program next to the running one, runs it once, keeps the running one as <exe>.prev and swaps
// them in one step. There is no moment without a program at exe.
func (a *Agent) installAgent(ctx context.Context, exe, newExe, version string) error {
	b, err := os.ReadFile(newExe)
	if err != nil {
		return err
	}
	next, prev := exe+".new", exe+".prev"
	if err := writeProgram(next, b); err != nil {
		_ = os.Remove(next)
		return err
	}
	if err := selfCheck(ctx, next, version); err != nil { // here, not in the data folder, which may not allow running programs
		_ = os.Remove(next)
		return err
	}
	if err := os.Remove(prev); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = os.Remove(next)
		return err
	}
	if err := os.Link(exe, prev); err != nil { // a file system without hard links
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
	if err := os.Rename(next, exe); err != nil {
		_ = os.Remove(next)
		_ = os.Remove(a.markPath())
		return err
	}
	return nil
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
