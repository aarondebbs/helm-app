package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

func p[T any](v T) *T { return &v }

func report(s *Server, id string, at time.Time, h proto.Health) {
	b, _ := json.Marshal(h)
	s.storeHealth(Job{ID: "j", DeviceID: id, Name: "health.check", Status: "ok", Finished: at, Data: b})
}

func disks(d ...proto.DiskHealth) proto.Health { return proto.Health{Disks: d} }

func TestJudgeDisk(t *testing.T) {
	for name, c := range map[string]struct {
		d     proto.DiskHealth
		grown uint64
		want  string
	}{
		"says nothing":          {proto.DiskHealth{}, 0, hwUnknown},
		"good":                  {proto.DiskHealth{Verdict: "ok", Realloc: p[uint64](0), Wear: p(12)}, 0, hwOK},
		"about to fail":         {proto.DiskHealth{Verdict: "failing"}, 0, hwFailing},
		"one replaced sector":   {proto.DiskHealth{Verdict: "ok", Realloc: p[uint64](1)}, 0, hwWarning},
		"old bad sectors":       {proto.DiskHealth{Verdict: "ok", Realloc: p[uint64](900)}, 0, hwWarning},
		"getting worse":         {proto.DiskHealth{Verdict: "ok", Realloc: p[uint64](24)}, 12, hwFailing},
		"many unreadable":       {proto.DiskHealth{Verdict: "ok", Pending: p[uint64](64)}, 0, hwFailing},
		"worn":                  {proto.DiskHealth{Verdict: "ok", Wear: p(93)}, 0, hwWarning},
		"no reserve":            {proto.DiskHealth{Verdict: "ok", Critical: nvmeSpareLow, Wear: p(99)}, 0, hwFailing},
		"only warm":             {proto.DiskHealth{Verdict: "ok", Critical: 2}, 0, hwOK},
		"system warns":          {proto.DiskHealth{Verdict: "warning"}, 0, hwWarning},
		"failing stays failing": {proto.DiskHealth{Verdict: "failing", Realloc: p[uint64](1), Wear: p(95)}, 0, hwFailing},
	} {
		got, why := judgeDisk(c.d, c.grown)
		if got != c.want || (got == hwFailing || got == hwWarning) != (len(why) > 0) {
			t.Errorf("%s: %s %q, want %s", name, got, why, c.want)
		}
	}
}

func TestDiskAlerts(t *testing.T) {
	s := newTestServer(t)
	got := phone(t, s)
	addSeenPC(s, "a", "RECEPTION-01", "1.2.3.4", time.Now())
	now := time.Now().UTC()
	d := proto.DiskHealth{ID: "S1", Serial: "S1", Model: "Old Disk", Size: 500107862016, Verdict: "ok", Realloc: p[uint64](0)}
	step := func(at time.Time, n uint64) []string {
		d.Realloc = p(n)
		report(s, "a", at, disks(d))
		s.evalAlerts()
		return got()
	}
	if m := step(now.Add(-72*time.Hour), 0); len(m) != 0 {
		t.Fatalf("good disk: %q", m)
	}
	m := step(now.Add(-48*time.Hour), 2)
	if len(m) != 1 || !strings.Contains(m[0], "early signs") || !strings.Contains(m[0], "500 GB") || !strings.Contains(m[0], "2 worn-out sectors") {
		t.Fatalf("early signs: %q", m)
	}
	if m := step(now.Add(-24*time.Hour), 3); len(m) != 0 {
		t.Fatalf("the same warning was sent twice: %q", m)
	}
	// quiet hours do not hold back a disk that is failing
	s.db.update(func(x *dbData) { x.Settings.Quiet = QuietHours{Enabled: true, From: "00:00", To: "23:59"} })
	if m = step(now, 30); len(m) != 1 || !strings.Contains(m[0], "is failing") || !strings.HasPrefix(m[0], "Helm Cloud: 🔴") {
		t.Fatalf("failing: %q", m)
	}
	open := 0
	s.db.view(func(x *dbData) {
		for _, a := range x.Alerts {
			if a.Resolved.IsZero() {
				open++
			}
		}
	})
	if open != 1 {
		t.Fatalf("%d open alerts, want 1", open)
	}
	// a new disk closes it, and a switched-off rule stays silent
	report(s, "a", now, disks(proto.DiskHealth{ID: "S2", Verdict: "ok"}))
	s.evalAlerts()
	s.db.view(func(x *dbData) {
		for _, a := range x.Alerts {
			if a.Resolved.IsZero() {
				t.Errorf("still open: %s", a.Title)
			}
		}
	})
	got()
	s.db.update(func(x *dbData) { x.Settings.Rules[RuleDiskHealth] = false })
	report(s, "a", now, disks(proto.DiskHealth{ID: "S3", Verdict: "failing"}))
	s.evalAlerts()
	if m := got(); len(m) != 0 {
		t.Fatalf("rule is off: %q", m)
	}
}

func TestOldBadSectorsAreNotGrowth(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	h := addBadCount(nil, 400, now.Add(-90*day))
	if growth(h, now) != 0 {
		t.Fatal("the first report is the starting point")
	}
	h = addBadCount(h, 400, now.Add(-80*day))
	h = addBadCount(h, 450, now.Add(-60*day))
	h = addBadCount(h, 455, now.Add(-2*day))
	if len(h) != 3 || growth(h, now) != 5 {
		t.Fatalf("%v: growth %d, want 5", h, growth(h, now))
	}
}

func TestBatteryAlert(t *testing.T) {
	s := newTestServer(t)
	got := phone(t, s)
	addSeenPC(s, "a", "LAPTOP-7", "1.2.3.4", time.Now())
	step := func(pct int) int {
		report(s, "a", time.Now().UTC(), proto.Health{Batteries: []proto.BatteryHealth{{ID: "b", Capacity: &pct}}})
		s.evalAlerts()
		got()
		n := 0
		s.db.view(func(x *dbData) {
			for _, a := range x.Alerts {
				if a.Resolved.IsZero() && a.Rule == RuleBattery {
					n++
				}
			}
		})
		return n
	}
	for i, c := range []struct{ pct, open int }{{70, 0}, {69, 1}, {71, 1}, {73, 0}, {71, 0}} {
		if n := step(c.pct); n != c.open {
			t.Fatalf("step %d, %d%%: %d open, want %d", i, c.pct, n, c.open)
		}
	}
	s.db.update(func(x *dbData) { x.Settings.BatteryPct = batteryNever; x.normalize() })
	if n := step(10); n != 0 {
		t.Fatal("alerts although it is set to never")
	}
	if v := s.settingsView(); v.BatteryPct != 0 {
		t.Fatalf("shown as %d, want 0 (never)", v.BatteryPct)
	}
}

func TestPersonIsToldOnlyWhenThePlanSaysSo(t *testing.T) {
	s := newTestServer(t)
	set := defaultPlanSettings()
	set.PC.SupportText = "ext 4400"
	add := func(id string, tell bool) {
		own := set
		own.PC.TellFailing = tell
		_ = s.st.update(func(d *data) error {
			d.Devices[id] = &Device{ID: id, Name: id, Approved: true, PlanID: "everything", Override: []string{secPC}, Own: &own}
			return nil
		})
	}
	add("quiet", false)
	add("told", true)
	if m := s.personMessage("quiet"); m != nil {
		t.Errorf("told although the plan does not say so: %s", m)
	}
	var m struct{ Title, Text string }
	if err := json.Unmarshal(s.personMessage("told"), &m); err != nil || !strings.Contains(m.Text, "contact ext 4400.") || len(m.Title) > 80 {
		t.Errorf("%+v %v", m, err)
	}
	set.PC.SupportText = strings.Repeat("x", 200)
	add("long", true)
	if err := json.Unmarshal(s.personMessage("long"), &m); err != nil || len(m.Text) > 500 {
		t.Errorf("the agent takes 500 characters, this has %d", len(m.Text))
	}
}
