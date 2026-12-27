package server

import (
	"context"
	"io"
	"log"
	"net"
	"net/http/httptest"
	"os"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"helm/internal/agent"
	"helm/internal/netscan"
)

func openAlerts(s *Server) (out []Alert) {
	s.db.view(func(d *dbData) {
		for _, a := range d.Alerts {
			if a.Resolved.IsZero() {
				out = append(out, *a)
			}
		}
	})
	return out
}

func TestWatchedDeviceGoesDownAndComesBack(t *testing.T) {
	s := newTestServer(t)
	got := phone(t, s)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, ps, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(ps)
	s.db.update(func(d *dbData) {
		d.Watches = []*Watch{{ID: "w", Name: "Printer", Host: "127.0.0.1", Kind: "port", Port: port, Source: "server", EveryMin: 5, Severity: "critical", Enabled: true}}
	})
	round := func() Watch {
		s.checkWatches(func(*Watch, time.Time) bool { return true })
		s.evalAlerts()
		var w Watch
		s.db.view(func(d *dbData) { w = *d.Watches[0] })
		return w
	}
	if w := round(); w.State != "up" || w.Checked.IsZero() {
		t.Fatalf("%+v", w)
	}
	ln.Close()
	if w := round(); w.State != "up" || w.Fails != 1 || len(openAlerts(s)) != 0 {
		t.Fatalf("one lost answer is no outage: %+v", w)
	}
	if w := round(); w.State != "down" || len(openAlerts(s)) != 1 {
		t.Fatalf("%+v", w)
	}
	if m := got(); len(m) != 1 || !strings.Contains(m[0], "Printer does not answer") {
		t.Fatalf("%q", m)
	}
	// the PC that checks it goes away: not knowing is not the same as solved
	s.storeChecks("server", []netscan.Target{{ID: "w", Host: "127.0.0.1", Kind: "port", Port: port}}, nil, false)
	s.evalAlerts()
	if len(openAlerts(s)) != 1 {
		t.Fatal("closed an alert without knowing")
	}
	ln, err = net.Listen("tcp", "127.0.0.1:"+ps)
	if err != nil {
		t.Skip("the port was taken")
	}
	defer ln.Close()
	if w := round(); w.State != "up" || len(openAlerts(s)) != 0 {
		t.Fatalf("%+v", w)
	}
}

func TestWatchRunsWhenDue(t *testing.T) {
	s := newTestServer(t)
	now := time.Now().UTC()
	s.db.update(func(d *dbData) {
		for i, w := range []Watch{{Checked: now.Add(-2 * time.Minute)}, {Checked: now.Add(-6 * time.Minute)}, {Checked: now.Add(-40 * time.Second), Fails: 1, State: "up"}, {}} {
			w.ID, w.Name, w.Kind, w.Port, w.Host, w.Source, w.EveryMin, w.Enabled = strconv.Itoa(i), "x", "port", 1, "127.0.0.1", "server", 5, i != 9
			d.Watches = append(d.Watches, &w)
		}
	})
	s.runWatches()
	ran := ""
	s.db.view(func(d *dbData) {
		for _, w := range d.Watches {
			if w.Checked.After(now) {
				ran += w.ID
			}
		}
	})
	if ran != "123" {
		t.Fatalf("checked %q", ran)
	}
}

// ---- repair ----

func TestRepairStateMachine(t *testing.T) {
	now := time.Now().UTC()
	mk := func(state string, until time.Time) *Alert {
		return &Alert{ID: "1", Key: "custom:r1:a", Rule: RuleCustom, DeviceID: "a", Opened: now, Detail: "It stopped.", Repair: &AlertRepair{Script: "S", State: state, At: now, Until: until, Detail: "exit code 1"}}
	}
	d := &dbData{Alerts: []*Alert{mk("running", time.Time{})}}
	if len(d.settleRepairs(now)) != 0 {
		t.Error("told while the script runs")
	}
	d.Alerts = []*Alert{mk("waiting", now.Add(time.Minute))}
	if len(d.settleRepairs(now)) != 0 {
		t.Error("told before its time")
	}
	tell := d.settleRepairs(now.Add(2 * time.Minute))
	if len(tell) != 1 || !strings.Contains(tell[0].Detail, "still there") || !strings.Contains(tell[0].Detail, "It stopped.") || !d.Alerts[0].Told {
		t.Errorf("%+v", tell)
	}
	if len(d.settleRepairs(now.Add(3*time.Minute))) != 0 {
		t.Error("told twice")
	}
	d.Alerts = []*Alert{mk("failed", time.Time{})}
	if tell := d.settleRepairs(now); len(tell) != 1 || !strings.Contains(tell[0].Detail, "exit code 1") {
		t.Errorf("%+v", tell)
	}
	// the fourth repair in a day is no longer silent
	d.Scripts = map[string]*Script{"sc": {ID: "sc"}}
	d.AlertRules = []*AlertRule{{ID: "r1", Kind: "service", Repair: &RuleRepair{ScriptID: "sc", WaitMin: 5}}}
	c := cond{rule: RuleCustom, key: "custom:r1:a", devID: "a"}
	d.Alerts = nil
	for i := range 4 {
		if sc, _ := d.repairDue(c, now); (sc != nil) != (i < repairPerDay) {
			t.Errorf("repair %d: %v", i, sc != nil)
		}
		d.Alerts = append(d.Alerts, mk("helped", now))
	}
	if sc, _ := d.repairDue(c, now.Add(25*time.Hour)); sc == nil {
		t.Error("no repair the day after")
	}
}

// With a real agent: the script runs first, and only what it does not solve reaches the owner.
func TestRepairRunsBeforeTheOwnerIsTold(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses a Linux agent")
	}
	s := newTestServer(t)
	got := phone(t, s)
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	raw, _, err := s.st.CreateToken("t", time.Hour, 1)
	if err != nil {
		t.Fatal(err)
	}
	ag, err := agent.New(agent.Config{Server: ts.URL, EnrollToken: raw, DataDir: t.TempDir(), Version: "9.9.9", AllowInsecure: true}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go ag.Run(ctx)
	wait := func(what string, f func() bool) {
		t.Helper()
		for i := 0; !f(); i++ {
			if i > 300 {
				t.Fatal("waited too long: " + what)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	id := ""
	wait("agent", func() bool {
		for _, d := range s.st.devices() {
			id = d.ID
		}
		return id != "" && s.hub.online(id) != nil
	})
	_ = s.st.update(func(d *data) error {
		d.Devices[id].Approved, d.Devices[id].Onboarded, d.Devices[id].Modules = true, true, []string{"rmm"}
		return nil
	})
	a := s.hub.online(id)
	a.approved.Store(true)
	wait("stats", func() bool { st, _ := a.stats(); return st != nil && len(st.Disks) > 0 })
	mark := t.TempDir() + "/ran"
	set := func(limit float64, body string) {
		s.db.update(func(d *dbData) {
			d.Settings.Rules = map[string]bool{} // only the rule below
			d.Scripts = map[string]*Script{"sc": {ID: "sc", Name: "Clean up", Body: body, Shell: "sh", Timeout: 30}}
			d.AlertRules = []*AlertRule{{ID: "r1", Name: "Disk", Enabled: true, Kind: "metric", Metric: "disk_free", Op: "<", Value: limit, Severity: "warning", Telegram: true,
				Target: Target{All: true}, Repair: &RuleRepair{ScriptID: "sc", WaitMin: 5}}}
		})
	}
	mine := func() (out []Alert) {
		for _, x := range openAlerts(s) {
			if x.Rule == RuleCustom {
				out = append(out, x)
			}
		}
		return out
	}
	state := func(want string) func() bool {
		return func() bool { l := mine(); return len(l) > 0 && l[0].Repair != nil && l[0].Repair.State == want }
	}
	// it helps: not a word
	set(101, "echo x > "+mark)
	s.evalAlerts()
	wait("the script", state("waiting"))
	if _, err := os.Stat(mark); err != nil {
		t.Fatal("the script did not run on the PC")
	}
	set(0, "true")
	s.evalAlerts()
	if m := got(); len(mine()) != 0 || len(m) != 0 {
		t.Fatalf("open: %v, told: %q", mine(), m)
	}
	// it runs, but does not help
	set(101, "true")
	s.evalAlerts()
	wait("the second script", state("waiting"))
	if m := got(); len(m) != 0 {
		t.Fatalf("told too early: %q", m)
	}
	s.db.update(func(d *dbData) {
		for _, x := range d.Alerts {
			if x.Repair != nil {
				x.setRepair(x.Repair.State, x.Repair.Detail, time.Now().Add(-time.Second))
			}
		}
	})
	s.evalAlerts()
	m := got()
	if len(m) == 0 || !strings.Contains(m[0], "still there") || !strings.Contains(m[0], "Clean up") {
		t.Fatalf("%q", m)
	}
	set(0, "true")
	s.evalAlerts()
	got()
	// it fails: told at once
	set(101, "echo no luck >&2; exit 3")
	s.evalAlerts()
	wait("the third script", state("failed"))
	s.evalAlerts()
	if m := got(); len(m) == 0 || !strings.Contains(m[0], "did not work") {
		t.Fatalf("%q", m)
	}
}
