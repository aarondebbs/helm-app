package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"helm/internal/proto"
	"helm/internal/ws"
)

// phone collects what would reach the owner's phone.
func phone(t *testing.T, s *Server) func() []string {
	t.Helper()
	var mu sync.Mutex
	var msgs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		msgs = append(msgs, m["text"].(string))
		mu.Unlock()
		w.Write([]byte(`{"ok":true}`))
	}))
	old := telegramBase
	telegramBase = srv.URL
	t.Cleanup(func() { s.wg.Wait(); telegramBase = old; srv.Close() })
	s.db.update(func(d *dbData) {
		d.Settings.Telegram.Enabled, d.Settings.Telegram.Token, d.Settings.Telegram.ChatID = true, "T", "7"
	})
	return func() []string {
		s.wg.Wait()
		mu.Lock()
		defer mu.Unlock()
		out := msgs
		msgs = nil
		return out
	}
}

func addSeenPC(s *Server, id, name, ip string, seen time.Time) {
	_ = s.st.update(func(d *data) error {
		d.Devices[id] = &Device{ID: id, Name: name, Approved: true, LastIP: ip, LastSeen: seen, CreatedAt: time.Now()}
		return nil
	})
}

func setSeen(s *Server, id string, at time.Time) {
	_ = s.st.update(func(d *data) error { d.Devices[id].LastSeen = at; return nil })
}

func TestManyOfflinePCsAreOneMessage(t *testing.T) {
	s := newTestServer(t)
	got := phone(t, s)
	gone := time.Now().Add(-time.Hour)
	for i := range 5 {
		addSeenPC(s, fmt.Sprint("d", i), fmt.Sprint("PC ", i), "1.2.3.4", gone)
	}
	s.evalAlerts()
	if m := got(); len(m) != 0 {
		t.Fatalf("sent before waiting for others: %q", m)
	}
	setSeen(s, "d4", time.Now()) // one is back before the message went out
	s.evalAlerts()
	s.flushHeld(time.Now().Add(groupWait + time.Second))
	m := got()
	if len(m) != 1 || !strings.Contains(m[0], "4 PCs went offline") || !strings.Contains(m[0], "PC 0, PC 1, PC 2, PC 3") || strings.Contains(m[0], "PC 4") {
		t.Fatalf("got %q", m)
	}
	for i := range 4 {
		setSeen(s, fmt.Sprint("d", i), time.Now())
	}
	s.evalAlerts()
	s.flushHeld(time.Now().Add(groupWait + time.Second))
	if m := got(); len(m) != 1 || !strings.Contains(m[0], "4 PCs are back online") {
		t.Fatalf("got %q", m)
	}
	// one or two keep their own message
	setSeen(s, "d1", gone)
	s.evalAlerts()
	s.flushHeld(time.Now().Add(groupWait + time.Second))
	if m := got(); len(m) != 1 || !strings.Contains(m[0], "PC 1 is offline") {
		t.Fatalf("got %q", m)
	}
}

func TestQuietHoursWindow(t *testing.T) {
	at := func(h, m int) time.Time { return time.Date(2026, 1, 5, h, m, 0, 0, time.Local) }
	night, day := QuietHours{true, "22:00", "07:00"}, QuietHours{true, "12:30", "14:00"}
	for _, c := range []struct {
		q    QuietHours
		t    time.Time
		want bool
	}{
		{night, at(21, 59), false}, {night, at(22, 0), true}, {night, at(0, 0), true}, {night, at(6, 59), true}, {night, at(7, 0), false},
		{day, at(12, 29), false}, {day, at(12, 30), true}, {day, at(13, 59), true}, {day, at(14, 0), false},
		{QuietHours{false, "00:00", "23:59"}, at(12, 0), false}, {QuietHours{true, "", ""}, at(12, 0), false},
	} {
		if got := c.q.at(c.t); got != c.want {
			t.Errorf("%+v at %s: %v", c.q, c.t.Format("15:04"), got)
		}
	}
}

func TestQuietHoursHoldAllButCritical(t *testing.T) {
	s := newTestServer(t)
	got := phone(t, s)
	now := time.Now()
	s.db.update(func(d *dbData) {
		d.Settings.Quiet = QuietHours{true, now.Add(-time.Hour).Format("15:04"), now.Add(time.Hour).Format("15:04")}
	})
	s.deliver("warning", "Helm Cloud: 🟠 disk low on A\n5% free")
	s.deliver("info", "Helm Cloud: 🔵 B needs a restart")
	s.deliver("critical", "Helm Cloud: 🔴 C is on fire")
	if m := got(); len(m) != 1 || !strings.Contains(m[0], "on fire") {
		t.Fatalf("got %q", m)
	}
	s.flushHeld(now)
	if m := got(); len(m) != 0 {
		t.Fatalf("sent during the quiet hours: %q", m)
	}
	s.flushHeld(now.Add(2 * time.Hour))
	m := got()
	if len(m) != 1 || !strings.Contains(m[0], "2 messages from the quiet hours") || !strings.Contains(m[0], "disk low on A") || !strings.Contains(m[0], "B needs a restart") {
		t.Fatalf("got %q", m)
	}
	s.flushHeld(now.Add(3 * time.Hour))
	if m := got(); len(m) != 0 {
		t.Fatalf("sent again: %q", m)
	}
}

func TestMaintenanceSilencesOnePC(t *testing.T) {
	s := newTestServer(t)
	got := phone(t, s)
	addSeenPC(s, "a", "Anna", "1.1.1.1", time.Now().Add(-time.Hour))
	addSeenPC(s, "b", "Ben", "2.2.2.2", time.Now().Add(-time.Hour))
	s.db.update(func(d *dbData) { d.Maint = map[string]*Maintenance{"a": {Until: time.Now().Add(time.Hour)}} })
	open := func() string {
		var n []string
		s.db.view(func(d *dbData) {
			for _, a := range d.Alerts {
				if a.Resolved.IsZero() {
					n = append(n, a.DeviceName)
				}
			}
		})
		return strings.Join(n, " ")
	}
	s.evalAlerts()
	s.flushHeld(time.Now().Add(groupWait + time.Second))
	if o, m := open(), got(); o != "Ben" || len(m) != 1 || !strings.Contains(m[0], "Ben is offline") {
		t.Fatalf("open %q, sent %q", o, m)
	}
	s.db.update(func(d *dbData) { d.Maint["a"].Until = time.Now().Add(-time.Second) })
	s.evalAlerts()
	if o := open(); o != "Ben Anna" {
		t.Fatalf("after maintenance the alert must come: %q", o)
	}
	s.db.view(func(d *dbData) {
		if len(d.Maint) != 0 {
			t.Error("an ended period was kept")
		}
	})
	if !silenced(map[string]bool{"a": true}, RuleDiskLow, "a") || silenced(map[string]bool{"a": true}, RuleSupport, "a") {
		t.Error("a person asking for help must come through, a full disk not")
	}
}

func TestOutsideAlarm(t *testing.T) {
	webhookAllowLoopback = true
	defer func() { webhookAllowLoopback = false }()
	hits, status := 0, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++; w.WriteHeader(status) }))
	defer srv.Close()
	s := newTestServer(t)
	s.alarmTick()
	if hits != 0 {
		t.Fatal("checked in while switched off")
	}
	s.db.update(func(d *dbData) { d.Settings.OutsideAlarm = OutsideAlarm{true, srv.URL + "/ping/secret"} })
	s.alarmTick()
	if v := s.alarmView(); hits != 1 || v.LastOK.IsZero() || v.Err != "" {
		t.Fatalf("hits %d, %+v", hits, v)
	}
	status = 404
	s.alarmTick()
	if v := s.alarmView(); !strings.Contains(v.Err, "404") {
		t.Fatalf("%+v", v)
	}
	if c := s.alarmConditions(s.db.settings(), time.Now()); len(c) != 0 {
		t.Error("one failure is no alert")
	}
	if c := s.alarmConditions(s.db.settings(), time.Now().Add(time.Hour)); len(c) != 1 {
		t.Error("an hour of failures is")
	}
	srv.Close()
	s.alarmTick()
	if v := s.alarmView(); v.Err == "" || strings.Contains(v.Err, "secret") {
		t.Errorf("the link must not be shown in errors: %q", v.Err)
	}
	// Helm itself is broken: it must stop checking in, so that the alarm goes off
	s.cfg.Listen = "127.0.0.1:1"
	hits = 0
	s.alarmTick()
	if v := s.alarmView(); !strings.Contains(v.Err, "own web server") {
		t.Errorf("%+v", v)
	}
	webhookAllowLoopback = false
	if err := checkIn(context.Background(), srv.URL); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("this machine itself must not be reachable: %v", err)
	}
}

func TestWhyAway(t *testing.T) {
	s := newTestServer(t)
	gone := time.Now().Add(-20 * time.Minute).UTC()
	addSeenPC(s, "a", "Anna", "1.1.1.1", gone)
	why := func() *awayView { d, _ := s.st.device("a"); return s.whyAway(d, map[string]*Agent{}) }
	set := func(r AwayRec) { s.db.update(func(d *dbData) { d.Away = map[string]*AwayRec{"a": &r} }) }
	expect := func(what, part string) {
		t.Helper()
		if v := why(); !strings.Contains(v.Now, part) {
			t.Errorf("%s: %q", what, v.Now)
		}
	}
	expect("nothing known", "without a goodbye")
	set(AwayRec{Left: gone, How: "stopped"})
	expect("goodbye", "orderly way")
	set(AwayRec{Left: gone.Add(-48 * time.Hour), How: "stopped"})
	expect("a goodbye from another time", "without a goodbye")
	set(AwayRec{Left: gone, How: "stopped", Power: "shutdown", PowerAt: gone.Add(-10 * time.Second)})
	expect("shut down from here", "shut down from Helm")
	set(AwayRec{Left: gone, How: "lost", Denied: time.Now(), DeniedIP: "9.9.9.9"})
	expect("wrong identity", "refuses its Helm identity")
	set(AwayRec{Left: gone, How: "lost"})
	addSeenPC(s, "b", "Ben", "1.1.1.1", gone.Add(40*time.Second))
	expect("both gone", "1 other PC on the same connection")
	setSeen(s, "b", gone.Add(-5*time.Hour))
	expect("the other left long before", "without a goodbye")

	// the agent's own report
	s.storeAway("a", json.RawMessage(fmt.Sprintf(`{"from":%d,"to":%d,"reason":"dns","detail":"no such\u0007 host"}`, gone.Unix(), time.Now().Unix())))
	if v := why(); !strings.Contains(v.Last, "DNS") || v.Note != "no such  host" || !v.From.Equal(gone.Truncate(time.Second)) {
		t.Errorf("%+v", v)
	}
	s.storeAway("a", json.RawMessage(`{"from":0,"to":0,"reason":"<script>"}`))
	if v := why(); !strings.Contains(v.Last, "DNS") {
		t.Errorf("an unknown reason was stored: %+v", v)
	}
	s.storeAway("a", json.RawMessage(fmt.Sprintf(`{"to":%d,"reason":"restart"}`, time.Now().Unix())))
	if v := why(); !strings.Contains(v.Last, "switched off") || !v.From.Equal(gone) {
		t.Errorf("a restart takes the time the server saw: %+v", v)
	}
	s.noteLeft("a", &ws.CloseError{Code: ws.CloseGoingAway})
	setSeen(s, "a", time.Now())
	expect("a goodbye just now", "orderly way")
	_ = proto.AwayDNS
}
