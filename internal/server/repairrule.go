package server

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"helm/internal/proto"
)

// Repair when an alert fires. A rule of the owner's can name a script. When the rule raises an alert, the script runs on
// that PC first, and a message is only sent when the problem is still there afterwards.

// RuleRepair is the repair part of a rule.
type RuleRepair struct {
	ScriptID string `json:"scriptId"`
	WaitMin  int    `json:"waitMin"` // how long the problem may take to clear after the script
}

// AlertRepair is how the repair of one alert went.
type AlertRepair struct {
	Script string    `json:"script"`
	State  string    `json:"state"` // running | waiting | helped | failed
	At     time.Time `json:"at"`
	Until  time.Time `json:"until,omitzero"`
	Detail string    `json:"detail,omitempty"`
}

// setRepair replaces the repair part of an alert. It is never changed in place, because copies of the alert are read
// without the lock.
func (a *Alert) setRepair(state, detail string, until time.Time) {
	r := *a.Repair
	r.State, r.Detail, r.Until = state, detail, until
	a.Repair = &r
}

const (
	repairWait    = 5
	repairPerDay  = 3 // more often than this on one PC, the owner hears about it even when the script helps
	repairMaxWait = 120
)

// pending reports whether the owner need not be told yet.
func (r *AlertRepair) pending() bool {
	return r != nil && (r.State == "running" || r.State == "waiting")
}

// repairDue decides, inside the database lock, whether a new alert starts with a repair.
func (d *dbData) repairDue(c cond, now time.Time) (*Script, *RuleRepair) {
	if c.rule != RuleCustom || c.devID == "" {
		return nil, nil
	}
	id := ruleIDOfKey(c.key)
	for _, r := range d.AlertRules {
		if r.ID != id || r.Repair == nil || r.Kind == "offline" {
			continue
		}
		sc := d.Scripts[r.Repair.ScriptID]
		if sc == nil {
			return nil, nil
		}
		n := 0
		for _, a := range d.Alerts {
			if a.Key == c.key && a.Repair != nil && now.Sub(a.Repair.At) < 24*time.Hour {
				n++
			}
		}
		if n >= repairPerDay {
			return nil, nil
		}
		return sc, r.Repair
	}
	return nil, nil
}

// editAlert changes an alert that is still open.
func (s *Server) editAlert(id string, fn func(a *Alert)) {
	s.db.update(func(d *dbData) {
		for _, a := range d.Alerts {
			if a.ID == id && a.Resolved.IsZero() {
				fn(a)
			}
		}
	})
}

// runRepair runs the script on the PC and then gives the problem time to clear.
func (s *Server) runRepair(a Alert, sc Script, wait int) {
	defer s.wg.Done()
	fail := func(why string) {
		s.editAlert(a.ID, func(x *Alert) { x.setRepair("failed", clip(why, 300), time.Time{}) })
	}
	dev, ok := s.st.device(a.DeviceID)
	if !ok {
		fail("the PC was removed")
		return
	}
	if why := wrongSystem(dev, sc.OS); why != "" {
		fail("the script is not written for this kind of PC")
		return
	}
	args, _ := json.Marshal(proto.ExecArgs{Script: sc.Body, Shell: cleanShell(sc.Shell), Timeout: sc.Timeout})
	spec := runSpec{Kind: "script", Title: sc.Name + " (repair)", Trigger: "alert", Cmd: "exec", Args: args, OS: sc.OS}
	run := s.newRun(spec, []Device{dev})
	s.audit.add(AuditEntry{IP: "server", Action: "repair_started", Device: dev.ID, Detail: sc.Name + ", because: " + a.Title})
	done := make(chan struct{})
	go func() { s.execRun(run, []Device{dev}, spec, "repair"); close(done) }()
	select {
	case <-done:
	case <-s.stop:
		return
	}
	res := RunResult{Status: "error", Err: "no result"}
	s.db.view(func(d *dbData) {
		for _, r := range d.Runs {
			if r.ID == run.ID && len(r.Results) == 1 {
				res = r.Results[0]
			}
		}
	})
	if res.Status != "ok" {
		fail("the script did not work: " + strings.TrimSpace(res.Err+" "+firstLine(res.Output, 150)))
		return
	}
	// the list of services is only read every few minutes: read it again now, but keep the old one until then
	if v, ok := svcCache.Load(dev.ID); ok {
		svcCache.Store(dev.ID, svcSnap{states: v.(svcSnap).states})
	}
	now := time.Now().UTC()
	s.editAlert(a.ID, func(x *Alert) {
		x.setRepair("waiting", "", now.Add(time.Duration(wait)*time.Minute))
	})
}

// settleRepairs looks at open alerts whose repair has had its time. It runs inside the database lock and returns the
// alerts the owner must hear about now.
func (d *dbData) settleRepairs(now time.Time) []Alert {
	var tell []Alert
	for _, a := range d.Alerts {
		if !a.Resolved.IsZero() || a.Repair == nil {
			continue
		}
		if a.Repair.State == "waiting" && now.After(a.Repair.Until) {
			a.setRepair("failed", "the script ran, but the problem is still there", time.Time{})
		}
		if a.Repair.State == "failed" && !a.Told {
			a.Told = true
			c := *a
			c.Detail = strings.TrimSpace(a.Detail + " " + a.Repair.note())
			tell = append(tell, c)
		}
	}
	return tell
}

func (r *AlertRepair) note() string {
	return fmt.Sprintf("Helm tried to repair it with \"%s\": %s.", r.Script, strings.TrimSuffix(r.Detail, "."))
}
