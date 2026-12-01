package server

import (
	"testing"
	"time"
)

func TestServerUpdateDueOnlyInWindow(t *testing.T) {
	s := newTestServer(t)
	s.cfg.Version = "1.0.0"
	s.upd.pub = []byte("k")
	if !canSelfUpdate() {
		t.Skip("in-place updates are not supported here")
	}
	s.upd.st.Latest = "1.1.0"
	at := time.Date(2026, 12, 6, 3, 30, 0, 0, time.Local) // a Sunday
	if s.serverUpdateDue(at) != "" {
		t.Fatal("must not update while the schedule is off")
	}
	s.db.update(func(d *dbData) {
		d.Settings.ServerUpdate = PatchSettings{Enabled: true, Days: []int{0}, StartHour: 3, Hours: 2}
	})
	if got := s.serverUpdateDue(at); got != "1.1.0" {
		t.Fatalf("due = %q, want 1.1.0", got)
	}
	if s.serverUpdateDue(at.Add(-24*time.Hour)) != "" {
		t.Fatal("must not update on a day outside the schedule")
	}
	s.upd.st.Latest = "1.0.0"
	if s.serverUpdateDue(at) != "" {
		t.Fatal("must not update when already on the latest")
	}
	s.upd.st.Latest = "1.1.0"
	activeSessions.Store("d1/screen", struct{}{})
	if s.serverUpdateDue(at) != "" {
		t.Fatal("must wait while a remote session is open")
	}
	activeSessions.Delete("d1/screen")
}
