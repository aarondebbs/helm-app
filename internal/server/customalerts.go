package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Custom alert rules: the administrator builds rules of their own on top of the built-in ones. A rule has a kind
// (a measurement over a threshold, a PC offline for its own length of time, a program present or missing, or a service
// that is not running), the PCs it covers (everything, a group or a tag), a severity, and where to send it (the console
// list always; Telegram and e-mail, and a webhook, when chosen).

const RuleCustom = "custom"

// AlertRule is one rule the administrator wrote.
type AlertRule struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Enabled  bool      `json:"enabled"`
	Kind     string    `json:"kind"`               // metric | offline | software | service
	Metric   string    `json:"metric,omitempty"`   // metric: cpu | mem | disk_free | uptime_days
	Op       string    `json:"op,omitempty"`       // metric: > or <
	Value    float64   `json:"value,omitempty"`    // metric: threshold (percent, or days)
	ForMin   int       `json:"forMin,omitempty"`   // metric: how long it must hold before alerting
	Minutes  int       `json:"minutes,omitempty"`  // offline: minutes without contact
	Software string    `json:"software,omitempty"` // software: part of the program name
	Present  bool      `json:"present,omitempty"`  // software: alert when present (true) or missing (false)
	Service  string    `json:"service,omitempty"`  // service: the service name
	Target   Target    `json:"target"`
	Severity string    `json:"severity"`          // info | warning | critical
	Telegram bool      `json:"telegram"`          // also send to Telegram and e-mail when configured
	Webhook  string    `json:"webhook,omitempty"` // POST a JSON message here
	Created  time.Time `json:"created"`

	Repair *RuleRepair `json:"repair,omitempty"` // a script that tries to solve it first
}

var metricNames = map[string]string{"cpu": "CPU use", "mem": "Memory use", "disk_free": "Free disk space", "uptime_days": "Days since restart"}

// validateRule trims the rule and returns a message when it cannot be used.
func validateRule(r *AlertRule) string {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || len(r.Name) > 80 {
		return "give the rule a name (up to 80 characters)"
	}
	switch r.Severity {
	case "info", "warning", "critical":
	default:
		r.Severity = "warning"
	}
	if !validTarget(r.Target) {
		return "choose which PCs the rule covers"
	}
	switch r.Kind {
	case "metric":
		if _, ok := metricNames[r.Metric]; !ok {
			return "choose what to measure"
		}
		if r.Op != ">" && r.Op != "<" {
			return "choose above or below"
		}
		if r.Value < 0 || r.Value > 100000 || (r.Metric != "uptime_days" && r.Value > 100) {
			return "the limit is out of range"
		}
		if r.ForMin < 0 || r.ForMin > 1440 {
			return "how long it must hold must be 0 to 1440 minutes"
		}
	case "offline":
		if r.Minutes < 1 || r.Minutes > 100000 {
			return "enter the minutes without contact (at least 1)"
		}
	case "software":
		r.Software = strings.TrimSpace(r.Software)
		if len(r.Software) < 2 || len(r.Software) > 80 {
			return "enter part of the program name (at least 2 characters)"
		}
	case "service":
		r.Service = strings.TrimSpace(r.Service)
		if r.Service == "" || len(r.Service) > 120 {
			return "enter the service name"
		}
	default:
		return "choose a kind of rule"
	}
	if r.Repair != nil && r.Repair.ScriptID == "" {
		r.Repair = nil
	}
	if r.Repair != nil {
		if r.Kind == "offline" {
			return "a script cannot run on a PC that is offline"
		}
		if r.Repair.WaitMin == 0 {
			r.Repair.WaitMin = repairWait
		}
		if r.Repair.WaitMin < 1 || r.Repair.WaitMin > repairMaxWait {
			return "the time to clear must be 1 to 120 minutes"
		}
	}
	r.Webhook = strings.TrimSpace(r.Webhook)
	if r.Webhook != "" {
		u, err := url.Parse(r.Webhook)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || len(r.Webhook) > 500 {
			return "the webhook address must be a plain http or https link"
		}
	}
	return ""
}

func (r *AlertRule) describe() string {
	switch r.Kind {
	case "metric":
		w := "above"
		if r.Op == "<" {
			w = "below"
		}
		unit := "%"
		if r.Metric == "uptime_days" {
			unit = " days"
		}
		s := fmt.Sprintf("%s %s %g%s", metricNames[r.Metric], w, r.Value, unit)
		if r.ForMin > 0 {
			s += fmt.Sprintf(" for %d min", r.ForMin)
		}
		return s
	case "offline":
		return fmt.Sprintf("offline for %d min", r.Minutes)
	case "software":
		if r.Present {
			return "has " + r.Software
		}
		return "is missing " + r.Software
	case "service":
		return "service " + r.Service + " is not running"
	}
	return r.Kind
}

// ---- evaluation ----

var customSince sync.Map // rule|device|part -> when the condition first held

type svcSnap struct {
	at     time.Time
	states map[string]string // lower-case name -> state
}

var (
	svcCache    sync.Map // device id -> svcSnap
	svcInFlight sync.Map // device id -> struct{}
)

const svcRefresh = 5 * time.Minute

func opHolds(op string, v, limit float64) bool {
	if op == "<" {
		return v < limit
	}
	return v > limit
}

// held returns true once the condition has been true for at least forMin minutes (0 means at once).
func heldFor(key string, holds bool, forMin int, now time.Time) bool {
	if !holds {
		customSince.Delete(key)
		return false
	}
	v, _ := customSince.LoadOrStore(key, now)
	return now.Sub(v.(time.Time)) >= time.Duration(forMin)*time.Minute
}

func (s *Server) customRules() []*AlertRule {
	var out []*AlertRule
	s.db.view(func(d *dbData) { out = append(out, d.AlertRules...) })
	return out
}

// customConditions turns the administrator's rules into conditions, the same shape the built-in rules produce.
func (s *Server) customConditions(now time.Time) []cond {
	rules := s.customRules()
	if len(rules) == 0 {
		return nil
	}
	online := s.hub.onlineIDs()
	var out []cond
	for _, r := range rules {
		if !r.Enabled {
			continue
		}
		for _, d := range s.resolveTarget(r.Target) {
			base := "custom:" + r.ID + ":" + d.ID
			add := func(part, title, detail string) {
				out = append(out, cond{RuleCustom, base + part, d.ID, d.Name, r.Severity, title, detail})
			}
			a := online[d.ID]
			switch r.Kind {
			case "offline":
				if a == nil && s.offlineFor(d, now, r.Minutes, base) {
					add("", d.Name+" is offline ("+r.Name+")", "Last seen "+humanAgo(now.Sub(d.LastSeen))+" ago.")
				}
			case "metric":
				if a == nil {
					customSince.Delete(base)
					continue
				}
				st, _ := a.stats()
				if st == nil {
					continue
				}
				switch r.Metric {
				case "cpu":
					if heldFor(base, opHolds(r.Op, st.CPU, r.Value), r.ForMin, now) {
						add("", fmt.Sprintf("%s: CPU use %.0f%% (%s)", d.Name, st.CPU, r.Name), r.describe())
					}
				case "mem":
					if st.MemTotal > 0 {
						p := float64(st.MemUsed) * 100 / float64(st.MemTotal)
						if heldFor(base, opHolds(r.Op, p, r.Value), r.ForMin, now) {
							add("", fmt.Sprintf("%s: memory use %.0f%% (%s)", d.Name, p, r.Name), r.describe())
						}
					}
				case "uptime_days":
					days := float64(st.UptimeSec) / 86400
					if heldFor(base, opHolds(r.Op, days, r.Value), r.ForMin, now) {
						add("", fmt.Sprintf("%s: %.0f days since restart (%s)", d.Name, days, r.Name), r.describe())
					}
				case "disk_free":
					for _, dk := range st.Disks {
						if dk.Total == 0 {
							continue
						}
						p := float64(dk.Free) * 100 / float64(dk.Total)
						k := base + ":" + dk.Name
						if heldFor(k, opHolds(r.Op, p, r.Value), r.ForMin, now) {
							add(":"+dk.Name, fmt.Sprintf("%s: %.0f%% free on %s (%s)", d.Name, p, dk.Name, r.Name), fmt.Sprintf("%s free of %s. %s", fmtBytes(dk.Free), fmtBytes(dk.Total), r.describe()))
						}
					}
				}
			case "software":
				names, have := s.softwareNames(d.ID)
				if !have {
					continue
				}
				found := ""
				for _, n := range names {
					if strings.Contains(strings.ToLower(n), strings.ToLower(r.Software)) {
						found = n
						break
					}
				}
				if r.Present && found != "" {
					add("", d.Name+" has "+found+" ("+r.Name+")", "Found in the last software scan.")
				}
				if !r.Present && found == "" {
					add("", d.Name+" is missing "+r.Software+" ("+r.Name+")", "Not found in the last software scan.")
				}
			case "service":
				if a == nil {
					continue
				}
				s.refreshServices(d.ID, now)
				if v, ok := svcCache.Load(d.ID); ok {
					if state, ok := v.(svcSnap).states[strings.ToLower(r.Service)]; ok && !strings.EqualFold(state, "running") {
						add("", fmt.Sprintf("%s: service %s is %s (%s)", d.Name, r.Service, strings.ToLower(state), r.Name), "Checked from the PC's service list.")
					}
				}
			}
		}
	}
	return out
}

func (s *Server) softwareNames(deviceID string) ([]string, bool) {
	var names []string
	have := false
	s.db.view(func(d *dbData) {
		if sc := d.Scans[deviceID]; sc != nil && sc.HaveSoftware {
			have = true
			for _, sw := range sc.Software {
				names = append(names, sw.Name)
			}
		}
	})
	return names, have
}

// refreshServices asks a PC for its service list at most every few minutes, in the background.
func (s *Server) refreshServices(id string, now time.Time) {
	if v, ok := svcCache.Load(id); ok && now.Sub(v.(svcSnap).at) < svcRefresh {
		return
	}
	if _, busy := svcInFlight.LoadOrStore(id, struct{}{}); busy {
		return
	}
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer svcInFlight.Delete(id)
		job, err := s.hub.dispatch(id, "service.list", nil, "alerts")
		if err != nil {
			svcCache.Store(id, svcSnap{at: time.Now(), states: map[string]string{}})
			return
		}
		j := s.hub.wait(job.ID, 45*time.Second)
		if j == nil || j.Status != "ok" {
			return
		}
		var list []struct{ Name, State string }
		if json.Unmarshal(j.Data, &list) != nil {
			return
		}
		m := make(map[string]string, len(list))
		for _, x := range list {
			m[strings.ToLower(x.Name)] = x.State
		}
		svcCache.Store(id, svcSnap{at: time.Now(), states: m})
	}()
}

// ---- delivery ----

func ruleIDOfKey(key string) string {
	p := strings.SplitN(key, ":", 3)
	if len(p) >= 2 && p[0] == "custom" {
		return p[1]
	}
	return ""
}

// notifyCustom sends an opened or resolved custom alert where its rule says.
func (s *Server) notifyCustom(a Alert, event string) {
	var rule *AlertRule
	id := ruleIDOfKey(a.Key)
	for _, r := range s.customRules() {
		if r.ID == id {
			rule = r
		}
	}
	if rule == nil {
		return
	}
	text := sevEmoji[a.Severity] + " " + a.Title
	if event == "resolved" {
		text = "✅ Resolved: " + a.Title
	} else if a.Detail != "" {
		text += "\n" + a.Detail
	}
	if rule.Telegram {
		s.deliver(a.Severity, "Helm Cloud: "+text)
	}
	if rule.Webhook != "" {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := postWebhook(ctx, rule.Webhook, webhookBody(rule, a.DeviceName, event, a.Severity, text, a.Detail)); err != nil {
				s.log.Printf("webhook %q: %v", rule.Name, err)
			}
		}()
	}
}

// webhookBody has the fields Slack, Discord, Teams and plain receivers look for, plus Helm's own.
func webhookBody(r *AlertRule, device, event, sev, text, detail string) []byte {
	b, _ := json.Marshal(map[string]any{
		"text": text, "content": text, // Slack and Teams read "text", Discord reads "content"
		"event": event, "rule": r.Name, "device": device, "severity": sev, "detail": detail, "time": time.Now().UTC().Format(time.RFC3339),
	})
	return b
}

// webhookAllowLoopback lets tests post to a server on this machine. Real use never reaches loopback or link-local addresses.
var webhookAllowLoopback = false

// outsideClient reaches addresses the owner typed in. It never connects to this machine itself or to link-local addresses,
// and does not follow redirects.
func outsideClient() *http.Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second, Control: func(network, address string, _ syscall.RawConn) error {
		host, _, _ := net.SplitHostPort(address)
		ip := net.ParseIP(host)
		if ip != nil && !webhookAllowLoopback && (ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()) {
			return fmt.Errorf("address %s is not allowed", host)
		}
		return nil
	}}
	return &http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{DialContext: dialer.DialContext}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func postWebhook(ctx context.Context, target string, body []byte) error {
	cl := outsideClient()
	defer cl.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "POST", target, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Helm-Alerts")
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("the receiver answered %d", resp.StatusCode)
	}
	return nil
}

// ---- API ----

type ruleView struct {
	AlertRule
	Summary string `json:"summary"`
	Open    int    `json:"open"` // open alerts from this rule
}

func (s *Server) handleAlertRules(w http.ResponseWriter, r *http.Request, sess *session) {
	rules := s.customRules()
	open := map[string]int{}
	s.db.view(func(d *dbData) {
		for _, a := range d.Alerts {
			if a.Resolved.IsZero() && a.Rule == RuleCustom {
				open[ruleIDOfKey(a.Key)]++
			}
		}
	})
	out := make([]ruleView, 0, len(rules))
	for _, x := range rules {
		out = append(out, ruleView{*x, x.describe(), open[x.ID]})
	}
	writeJSON(w, 200, map[string]any{"rules": out})
}

func (s *Server) handleAlertRuleSave(w http.ResponseWriter, r *http.Request, sess *session) {
	var req AlertRule
	if !readJSON(w, r, &req) {
		return
	}
	id := r.PathValue("id")
	if msg := validateRule(&req); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	if req.Repair != nil {
		if !s.needStepUp(w, sess) { // it lets a script run on PCs, like a schedule does
			return
		}
		if _, ok := s.scriptByID(req.Repair.ScriptID); !ok {
			writeErr(w, 400, "choose a repair script from the library")
			return
		}
	}
	if id == "" {
		s.db.view(func(d *dbData) {
			if len(d.AlertRules) >= 100 {
				id = "full"
			}
		})
		if id == "full" {
			writeErr(w, 400, "the limit is 100 rules")
			return
		}
	}
	var saved AlertRule
	found := false
	s.db.update(func(d *dbData) {
		if id != "" {
			for _, x := range d.AlertRules {
				if x.ID == id {
					req.ID, req.Created = x.ID, x.Created
					*x = req
					saved, found = *x, true
				}
			}
			return
		}
		req.ID, req.Created = randHex(6), time.Now().UTC()
		d.AlertRules = append(d.AlertRules, &req)
		saved, found = req, true
	})
	if !found {
		writeErr(w, 404, "no such rule")
		return
	}
	s.record(r, "alert_rule_saved", "", saved.Name)
	writeJSON(w, 200, ruleView{saved, saved.describe(), 0})
}

func (s *Server) handleAlertRuleDelete(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	found := false
	s.db.update(func(d *dbData) {
		for i, x := range d.AlertRules {
			if x.ID == id {
				d.AlertRules = append(d.AlertRules[:i], d.AlertRules[i+1:]...)
				found = true
				break
			}
		}
	})
	if !found {
		writeErr(w, 404, "no such rule")
		return
	}
	// resolve what the rule had opened, so nothing stays open for a rule that no longer exists
	now := time.Now().UTC()
	s.db.update(func(d *dbData) {
		for _, a := range d.Alerts {
			if a.Resolved.IsZero() && ruleIDOfKey(a.Key) == id {
				a.Resolved = now
			}
		}
	})
	s.record(r, "alert_rule_deleted", "", id)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleAlertRuleTest sends a sample message to the rule's webhook (and Telegram/e-mail when chosen).
func (s *Server) handleAlertRuleTest(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var rule *AlertRule
	for _, x := range s.customRules() {
		if x.ID == id {
			rule = x
		}
	}
	if rule == nil {
		writeErr(w, 404, "no such rule")
		return
	}
	text := "Test from Helm: the rule \"" + rule.Name + "\" can reach this channel."
	if rule.Webhook == "" && !rule.Telegram {
		writeErr(w, 400, "this rule only shows in the console; there is nothing to test")
		return
	}
	if rule.Telegram {
		s.notify("Helm Cloud: " + text)
	}
	if rule.Webhook != "" {
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		if err := postWebhook(ctx, rule.Webhook, webhookBody(rule, "Test PC", "test", rule.Severity, text, "")); err != nil {
			writeErr(w, 502, "the webhook did not accept it: "+err.Error())
			return
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
