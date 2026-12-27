package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// A server update must never leave the owner with a server that does not come back. The new program is run once before
// it is put in place, the old one is kept, and until the new one has shown that it works, the next start-ups are counted:
// when it keeps failing, the old program is put back.

// updateMark is update-pending.json in the data folder. It exists from the moment the program was swapped until the new
// one has proved itself, or until the old one has read that the update was undone.
type updateMark struct {
	From     string `json:"from"`
	To       string `json:"to"`
	Exe      string `json:"exe"`
	Starts   int    `json:"starts"`             // how often the new program was started without being confirmed
	Reverted bool   `json:"reverted,omitempty"` // the old program was put back
	Why      string `json:"why,omitempty"`
}

const (
	guardStarts  = 3                // the third start without a good one before it puts the old program back
	guardSettle  = 45 * time.Second // the new program has to answer for this long
	guardTimeout = 5 * time.Minute  // it has to answer at all within this
)

func markPath(dir string) string { return filepath.Join(dir, "update-pending.json") }

func readMark(dir string) *updateMark {
	b, err := os.ReadFile(markPath(dir))
	if err != nil {
		return nil
	}
	var m updateMark
	if json.Unmarshal(b, &m) != nil || m.Exe == "" {
		_ = os.Remove(markPath(dir))
		return nil
	}
	return &m
}

func (m *updateMark) save(dir string) error {
	b, _ := json.Marshal(m)
	return writeSynced(markPath(dir), b, 0o600)
}

// revert puts the previous program back. The one that failed is kept as <exe>.failed.
func (m *updateMark) revert(dir, why string) error {
	prev := m.Exe + ".prev"
	if _, err := os.Stat(prev); err != nil {
		return err
	}
	failed := m.Exe + ".failed"
	_ = os.Remove(failed)
	if err := os.Rename(m.Exe, failed); err != nil {
		return err
	}
	if err := os.Rename(prev, m.Exe); err != nil {
		_ = os.Rename(failed, m.Exe)
		return err
	}
	m.Reverted, m.Why = true, why
	return m.save(dir)
}

// Guard is called first thing when the server starts. After an update it counts the start, and returns true when the
// previous program was put back and the process must exit so that the service manager starts that one.
func Guard(dir, version string, l *log.Logger) (restart bool) {
	m := readMark(dir)
	if m == nil || m.Reverted {
		return false
	}
	if !sameVersion(m.To, version) { // someone installed another version by hand since
		_ = os.Remove(markPath(dir))
		return false
	}
	m.Starts++
	if m.Starts >= guardStarts {
		if err := m.revert(dir, "it stopped each time it was started"); err != nil {
			l.Printf("update to %s keeps failing and the previous version could not be put back: %v", m.To, err)
			return false
		}
		l.Printf("update to %s kept failing; went back to %s", m.To, m.From)
		return true
	}
	if err := m.save(dir); err != nil {
		l.Printf("updates: %v", err)
	}
	return false
}

// WatchUpdate confirms an update once the server has answered on its own address for a while. When it does not answer in
// time the previous program is put back and exit is called.
func WatchUpdate(ctx context.Context, dir, version, listen string, l *log.Logger, exit func()) {
	m := readMark(dir)
	if m == nil || m.Reverted || !sameVersion(m.To, version) {
		return
	}
	if watchHealthy(ctx, listen, guardSettle, guardTimeout, 5*time.Second) {
		_ = os.Remove(markPath(dir))
		l.Printf("update to %s confirmed", m.To)
		return
	}
	if ctx.Err() != nil {
		return
	}
	if err := m.revert(dir, "it did not answer within "+guardTimeout.String()); err != nil {
		l.Printf("update to %s does not answer and the previous version could not be put back: %v", m.To, err)
		return
	}
	l.Printf("update to %s did not answer; going back to %s", m.To, m.From)
	exit()
}

// watchHealthy reports whether the server at addr answers without a miss for settle, within limit.
func watchHealthy(ctx context.Context, addr string, settle, limit, every time.Duration) bool {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return true // nothing to ask; do not undo an update over it
	}
	if ip := net.ParseIP(host); host == "" || ip != nil && ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	c := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	end := time.Now().Add(limit)
	var since time.Time
	for {
		ok := false
		// any answer from Helm will do: a full disk makes /healthz say 503, and an older version would not cure that
		if resp, err := c.Get("http://" + net.JoinHostPort(host, port) + "/healthz"); err == nil {
			resp.Body.Close()
			ok = resp.StatusCode == 200 || resp.StatusCode == http.StatusServiceUnavailable
		}
		now := time.Now()
		switch {
		case !ok:
			since = time.Time{}
			if now.After(end) {
				return false
			}
		case since.IsZero():
			since = now
		}
		if !since.IsZero() && now.Sub(since) >= settle {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(every):
		}
	}
}

func sameVersion(a, b string) bool {
	return strings.TrimPrefix(strings.TrimSpace(a), "v") == strings.TrimPrefix(strings.TrimSpace(b), "v")
}

// readUndone tells the owner about an update that was undone, and keeps the schedule from installing it again.
func (s *Server) readUndone() {
	m := readMark(s.cfg.DataDir)
	if m == nil || !m.Reverted {
		return
	}
	s.db.update(func(d *dbData) {
		d.BadUpdate = strings.TrimPrefix(m.To, "v")
		d.addNotice("warning", "The update to "+m.To+" was undone", fmt.Sprintf("Version %s did not work on this server: %s. Helm went back to %s by itself and is running normally. The schedule will not try %s again; you can still install it by hand under Settings, Updates.", m.To, m.Why, m.From, m.To))
	})
	s.db.flush()
	s.audit.add(AuditEntry{Action: "server_update_undone", Detail: m.To + ": " + m.Why})
	_ = os.Remove(markPath(s.cfg.DataDir))
}

// tryBinary runs the downloaded program once, so one that cannot run on this machine is never installed.
func tryBinary(path string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "version").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// installBinary checks data by running it, keeps the running program as <exe>.prev and puts data in its place. There is
// no moment at which exe is missing, except on Windows, which does not allow replacing a running program in one step.
func installBinary(exe string, data []byte, version string, try func(string) (string, error)) error {
	next := exe + ".new"
	if runtime.GOOS == "windows" {
		next += ".exe"
	}
	if err := writeSynced(next, data, 0o755); err != nil {
		return err
	}
	_ = os.Chmod(next, 0o755) // whatever the service's umask made of it
	got, err := try(next)
	if err == nil && !sameVersion(got, version) {
		err = fmt.Errorf("it reports version %q", clip(got, 40))
	}
	if err != nil {
		_ = os.Remove(next)
		return fmt.Errorf("the new version does not run on this machine, nothing was changed: %w", err)
	}
	prev := exe + ".prev"
	if err := os.Remove(prev); err != nil && !errors.Is(err, os.ErrNotExist) {
		_ = os.Remove(next)
		return err
	}
	if runtime.GOOS != "windows" && os.Link(exe, prev) == nil {
		if err := os.Rename(next, exe); err != nil {
			_ = os.Remove(next)
			return err
		}
		return nil
	}
	if err := os.Rename(exe, prev); err != nil {
		_ = os.Remove(next)
		return err
	}
	if err := os.Rename(next, exe); err != nil {
		_ = os.Rename(prev, exe)
		_ = os.Remove(next)
		return err
	}
	return nil
}
