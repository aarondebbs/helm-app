package server

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

func (s *Server) handleServerWindowGet(w http.ResponseWriter, r *http.Request, sess *session) {
	p := s.db.settings().ServerUpdate
	if p.Days == nil {
		p.Days = []int{}
	}
	if p.Hours == 0 {
		p.Hours = 2
	}
	writeJSON(w, 200, map[string]any{"enabled": p.Enabled, "days": p.Days, "startHour": p.StartHour, "hours": p.Hours, "canApply": s.upd.pub != nil && canSelfUpdate()})
}

func (s *Server) handleServerWindowPut(w http.ResponseWriter, r *http.Request, sess *session) {
	if sess.Role == "viewer" {
		writeErr(w, 403, "not allowed")
		return
	}
	var p PatchSettings
	if !readJSON(w, r, &p) {
		return
	}
	if msg := p.clean(); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if p.Enabled && len(p.Days) == 0 {
		writeErr(w, 400, "pick at least one day")
		return
	}
	// Only the schedule is kept; the PC-patching options do not apply to the server.
	p = PatchSettings{Enabled: p.Enabled, Days: p.Days, StartHour: p.StartHour, Hours: p.Hours}
	s.db.update(func(d *dbData) { d.Settings.ServerUpdate = p })
	s.record(r, "server_update_window", "", fmt.Sprintf("enabled=%v days=%v start=%d hours=%d", p.Enabled, p.Days, p.StartHour, p.Hours))
	writeJSON(w, 200, p)
}

var (
	srvUpdMu    sync.Mutex
	srvUpdTried string // the version an automatic update was last attempted for, so a failing one is not retried every few minutes
)

// serverUpdateDue says which release the server should install now, or "" when none. It waits for the window, a newer
// release, and a quiet moment with no remote screen or terminal session open.
func (s *Server) serverUpdateDue(now time.Time) string {
	set := s.db.settings().ServerUpdate
	if !set.inWindow(now) || s.upd.pub == nil || !canSelfUpdate() || s.cfg.Version == "dev" {
		return ""
	}
	s.upd.mu.Lock()
	latest := s.upd.st.Latest
	s.upd.mu.Unlock()
	if latest == "" || !semverNewer(latest, s.cfg.Version) {
		return ""
	}
	undone := false
	s.db.view(func(d *dbData) { undone = d.BadUpdate != "" && sameVersion(d.BadUpdate, latest) })
	if undone { // it was tried here and did not work
		return ""
	}
	busy := screenMayGoOn()
	activeSessions.Range(func(_, _ any) bool { busy = true; return false })
	if busy {
		return ""
	}
	srvUpdMu.Lock()
	defer srvUpdMu.Unlock()
	if srvUpdTried == latest {
		return ""
	}
	return latest
}

// autoServerUpdate installs a newer release of this server inside the schedule.
func (s *Server) autoServerUpdate() {
	v := s.serverUpdateDue(time.Now())
	if v == "" {
		return
	}
	srvUpdMu.Lock()
	srvUpdTried = v
	srvUpdMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	got, err := s.applyServerUpdate(ctx, "")
	if err != nil {
		s.log.Printf("scheduled server update to %s failed: %v", v, err)
		s.audit.add(AuditEntry{IP: "server", Action: "server_update_failed", Detail: v + ": " + err.Error()})
		return
	}
	s.audit.add(AuditEntry{IP: "server", Action: "server_updated", Detail: got + " (scheduled)"})
}
