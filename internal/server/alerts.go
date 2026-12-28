package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// ---- Telegram ----

var telegramBase = "https://api.telegram.org"

func sendTelegram(ctx context.Context, token, chat, text string) error {
	body, _ := json.Marshal(map[string]any{"chat_id": chat, "text": text, "disable_web_page_preview": true})
	req, err := http.NewRequestWithContext(ctx, "POST", telegramBase+"/bot"+token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return errors.New("invalid bot token")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return errors.New("could not reach Telegram")
	}
	defer resp.Body.Close()
	var r struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if !r.OK {
		if r.Description == "" {
			r.Description = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return errors.New("Telegram: " + r.Description)
	}
	return nil
}

// notify sends a message to every configured channel (Telegram, e-mail). It never blocks the caller.
func (s *Server) notify(text string) {
	set := s.db.settings()
	s.pushAll(text)
	if set.Telegram.Enabled && set.Telegram.Token != "" && set.Telegram.ChatID != "" {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if err := sendTelegram(ctx, set.Telegram.Token, set.Telegram.ChatID, text); err != nil {
				s.log.Printf("telegram: %v", err)
			}
		}()
	}
	if set.Email.ready() {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			subj := "Helm Cloud: " + firstLine(text, 90)
			if err := sendEmail(ctx, set.Email, subj, text); err != nil {
				s.log.Printf("email: %v", err)
			}
		}()
	}
}

// ---- alert evaluation ----

type cond struct {
	rule, key, devID, devName, sev, title, detail string
}

func (s *Server) alertConditions(set Settings) []cond {
	var out []cond
	devs := s.st.devices()
	online := s.hub.onlineIDs()
	now := time.Now()
	supportReqs.Range(func(k, v any) bool {
		e := v.(supportEntry)
		if now.Sub(e.at) > 24*time.Hour {
			supportReqs.Delete(k)
			return true
		}
		name := k.(string)
		for _, d := range devs {
			if d.ID == k.(string) {
				name = d.Name
			}
		}
		out = append(out, cond{RuleSupport, "support:" + k.(string), k.(string), name, "warning", name + " asked for support", firstLine(e.msg+" ("+humanAgo(now.Sub(e.at))+" ago)", 300)})
		return true
	})
	for _, d := range devs {
		if !d.Approved {
			out = append(out, cond{RuleNewDevice, "new:" + d.ID, d.ID, d.Name, "info", "New PC waiting for approval: " + d.Name,
				"Enrolled via \"" + d.Via + "\" from " + d.LastIP + ". Open the console to approve or reject it."})
			continue
		}
		a := online[d.ID]
		if a == nil {
			if set.OfflineMinutes > 0 && s.offlineFor(d, now, set.OfflineMinutes, "offline:"+d.ID) {
				out = append(out, cond{RuleOffline, "offline:" + d.ID, d.ID, d.Name, "warning", d.Name + " is offline",
					"Last seen " + humanAgo(now.Sub(d.LastSeen)) + " ago. " + s.whyAway(d, online).Now})
			}
		} else if st, _ := a.stats(); st != nil && set.DiskFreePct > 0 {
			for _, dk := range st.Disks {
				if dk.Total > 0 && int(dk.Free*100/dk.Total) < set.DiskFreePct {
					out = append(out, cond{RuleDiskLow, "disk:" + d.ID + ":" + dk.Name, d.ID, d.Name, "warning", fmt.Sprintf("Low disk space on %s (%s)", d.Name, dk.Name),
						fmt.Sprintf("%d%% free (%s of %s).", dk.Free*100/dk.Total, fmtBytes(dk.Free), fmtBytes(dk.Total))})
				}
			}
		}
		if v, ok := s.scanView(d.ID); ok && v.HasData {
			crit, high := v.Counts["critical"], v.Counts["high"]
			if crit+high > 0 {
				sev := "warning"
				if crit > 0 {
					sev = "critical"
				}
				top := ""
				for _, f := range v.Findings {
					if f.Severity == "critical" || f.Severity == "high" {
						top = f.Title
						break
					}
				}
				out = append(out, cond{RuleSecurity, "security:" + d.ID, d.ID, d.Name, sev, fmt.Sprintf("%s has %d critical and %d high security findings", d.Name, crit, high),
					"Most severe: " + top})
			}
			if v.RebootPending {
				out = append(out, cond{RuleReboot, "reboot:" + d.ID, d.ID, d.Name, "info", d.Name + " needs a restart", "A restart is waiting to finish installing updates. Open the PC and choose Restart."})
			}
			missing := 0
			for _, f := range v.Findings {
				if f.Kind == "patch" && (f.Severity == "critical" || f.Severity == "high") {
					missing++
				}
			}
			if missing > 0 {
				out = append(out, cond{RulePatches, "patches:" + d.ID, d.ID, d.Name, "warning", fmt.Sprintf("%s is missing %d important security update(s)", d.Name, missing), ""})
			}
		}
	}
	return out
}

func fmtBytes(n uint64) string {
	u := []string{"B", "KB", "MB", "GB", "TB"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(u)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", f, u[i])
}

func humanAgo(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d days", int(d.Hours()/24))
}

var sevEmoji = map[string]string{"critical": "🔴", "warning": "🟠", "info": "🔵"}

// offlineFor reports whether a PC that is not connected has been away for the given number of minutes. After the server
// itself was down, the time before it came back does not count, because the PCs could not have been connected then: they
// get the same number of minutes to return. An alert that was open before the restart stays open.
func (s *Server) offlineFor(d Device, now time.Time, minutes int, key string) bool {
	limit := time.Duration(minutes) * time.Minute
	if now.Sub(d.LastSeen) <= limit {
		return false
	}
	up, _ := s.upSince.Load().(time.Time)
	if up.IsZero() || now.Sub(up) > limit {
		return true
	}
	open := false
	s.db.view(func(x *dbData) {
		for _, a := range x.Alerts {
			if a.Key == key && a.Resolved.IsZero() {
				open = true
				return
			}
		}
	})
	return open
}

// markSeen notes that every connected PC was seen just now. It is kept in memory and saved with the next save of the
// PC list, at the latest when the server stops.
func (s *Server) markSeen() {
	online := s.hub.onlineIDs()
	now := time.Now().UTC()
	s.st.mu.Lock()
	defer s.st.mu.Unlock()
	for id := range online {
		if d := s.st.d.Devices[id]; d != nil {
			d.LastSeen = now
		}
	}
}

// evalAlerts opens alerts for new conditions and resolves the ones that cleared.
func (s *Server) evalAlerts() {
	set := s.db.settings()
	now := time.Now().UTC()
	maint := s.inMaintenance(now)
	var active []cond
	for _, c := range s.alertConditions(set) {
		if set.Rules[c.rule] {
			active = append(active, c)
		}
	}
	if set.Rules[RuleWatch] {
		active = append(active, s.watchConditions(now)...)
	}
	for _, c := range s.healthConditions(set, now) {
		if set.Rules[c.rule] {
			active = append(active, c)
		}
	}
	active = append(active, s.customConditions(time.Now())...)
	active = append(active, s.noticeConditions(time.Now())...)
	active = append(active, s.rolloutConditions()...)
	active = append(active, s.alarmConditions(set, time.Now())...)
	active = append(active, s.copyConditions(set, s.st.devices(), now)...)
	keys := map[string]bool{}
	for _, c := range active {
		keys[c.key] = true
	}
	var opened []Alert
	var cleared []Alert
	type fix struct {
		a    Alert
		sc   Script
		wait int
	}
	var fixes []fix
	quietly := false // an alert closed without anything to tell
	texts := false
	s.db.change(func(d *dbData) bool {
		open := map[string]*Alert{}
		for _, a := range d.Alerts {
			if a.Resolved.IsZero() {
				open[a.Key] = a
			}
		}
		for _, c := range active {
			if a := open[c.key]; a != nil {
				if a.Detail != c.detail || a.Title != c.title || a.Severity != c.sev {
					a.Detail, a.Title, a.Severity = c.detail, c.title, c.sev
					texts = true // "last seen 12 min ago" changes all the time: not worth a save of its own
				}
				continue
			}
			if silenced(maint, c.rule, c.devID) {
				continue
			}
			a := &Alert{ID: randHex(6), Rule: c.rule, Key: c.key, DeviceID: c.devID, DeviceName: c.devName, Severity: c.sev, Title: c.title, Detail: c.detail, Opened: now}
			if sc, r := d.repairDue(c, now); sc != nil {
				a.Repair = &AlertRepair{Script: sc.Name, State: "running", At: now}
				fixes = append(fixes, fix{*a, *sc, r.WaitMin})
			} else {
				opened = append(opened, *a)
			}
			d.Alerts = append(d.Alerts, a)
		}
		unknown := d.keepUnknown()
		for k, a := range open {
			if !keys[k] && !unknown[k] {
				a.Resolved = now
				if a.Repair.pending() || a.Repair != nil && a.Repair.State == "failed" && !a.Told { // nobody was told of it
					a.setRepair("helped", "", time.Time{})
					quietly = true
					continue
				}
				cleared = append(cleared, *a)
			}
		}
		opened = append(opened, d.settleRepairs(now)...)
		if len(d.Alerts) > maxAlerts {
			d.Alerts = d.Alerts[len(d.Alerts)-maxAlerts:]
		}
		return len(opened)+len(cleared)+len(fixes) > 0 || quietly
	})
	if texts && len(opened)+len(cleared) == 0 {
		s.db.later(func(*dbData) {})
	}
	for _, f := range fixes {
		s.wg.Add(1)
		go s.runRepair(f.a, f.sc, f.wait)
	}
	for _, a := range opened {
		if a.Rule == RuleCustom {
			s.notifyCustom(a, "opened")
			continue
		}
		msg := sevEmoji[a.Severity] + " " + a.Title
		if a.Detail != "" {
			msg += "\n" + a.Detail
		}
		if a.Rule == RuleDiskHealth && a.Severity == "critical" {
			s.tellPerson(a.DeviceID)
		}
		switch a.Rule {
		case RuleOffline:
			s.holdOffline(a, "Helm Cloud: "+msg)
		case RuleSupport:
			s.notify("Helm Cloud: " + msg) // a person is waiting
		default:
			s.deliver(a.Severity, "Helm Cloud: "+msg)
		}
	}
	for _, a := range cleared {
		if silenced(maint, a.Rule, a.DeviceID) {
			continue
		}
		if a.Rule == RuleCustom {
			s.notifyCustom(a, "resolved")
			continue
		}
		switch a.Rule {
		case RuleOffline:
			s.holdBack(a, "Helm Cloud: ✅ Resolved: "+a.Title)
		case RuleDiskLow, RuleWatch:
			s.deliver(a.Severity, "Helm Cloud: ✅ Resolved: "+a.Title)
		}
	}
	s.flushHeld(time.Now())
}

// ---- API ----

func (s *Server) handleAlerts(w http.ResponseWriter, r *http.Request, sess *session) {
	out := []Alert{}
	s.db.view(func(d *dbData) {
		var open, closed []Alert
		for i := len(d.Alerts) - 1; i >= 0; i-- {
			a := *d.Alerts[i]
			if a.Resolved.IsZero() {
				open = append(open, a)
			} else if len(closed) < 200 {
				closed = append(closed, a)
			}
		}
		sort.SliceStable(open, func(i, j int) bool { return sevAlertRank(open[i].Severity) > sevAlertRank(open[j].Severity) })
		out = append(append([]Alert{}, open...), closed...)
	})
	writeJSON(w, 200, out)
}

func sevAlertRank(s string) int { return map[string]int{"critical": 3, "warning": 2, "info": 1}[s] }

func (s *Server) handleAlertAck(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	s.db.update(func(d *dbData) {
		for _, a := range d.Alerts {
			if a.ID == id {
				a.Acked = true
			}
		}
	})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleAlertsClear(w http.ResponseWriter, r *http.Request, sess *session) {
	s.db.update(func(d *dbData) {
		keep := d.Alerts[:0]
		for _, a := range d.Alerts {
			if a.Resolved.IsZero() {
				keep = append(keep, a)
			}
		}
		d.Alerts = keep
	})
	writeJSON(w, 200, map[string]bool{"ok": true})
}

type settingsView struct {
	Telegram struct {
		Enabled  bool   `json:"enabled"`
		ChatID   string `json:"chatId"`
		TokenSet bool   `json:"tokenSet"`
	} `json:"telegram"`
	Email struct {
		Enabled  bool   `json:"enabled"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Security string `json:"security"`
		User     string `json:"user"`
		PassSet  bool   `json:"passSet"`
		From     string `json:"from"`
		To       string `json:"to"`
	} `json:"email"`
	NVDKeySet          bool            `json:"nvdKeySet"`
	OfflineMinutes     int             `json:"offlineMinutes"`
	DiskFreePct        int             `json:"diskFreePct"`
	BatteryPct         int             `json:"batteryPct"` // 0: never
	AutoScan           bool            `json:"autoScan"`
	ScanEveryHours     int             `json:"scanEveryHours"`
	Rules              map[string]bool `json:"rules"`
	RuleInfo           []ruleDesc      `json:"ruleInfo"`
	CVE                CVEStatus       `json:"cve"`
	UpdateRepo         string          `json:"updateRepo"`
	ManualAgentUpdates bool            `json:"manualAgentUpdates"`
}

type ruleDesc struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Desc  string `json:"desc"`
}

func (s *Server) settingsView() settingsView {
	set := s.db.settings()
	v := settingsView{NVDKeySet: set.NVDKey != "", OfflineMinutes: set.OfflineMinutes, DiskFreePct: set.DiskFreePct, BatteryPct: batteryLimit(set),
		AutoScan: set.AutoScan, ScanEveryHours: set.ScanEveryHours, Rules: set.Rules, CVE: s.cve.status(), UpdateRepo: set.UpdateRepo, ManualAgentUpdates: set.ManualAgentUpdates}
	v.Telegram.Enabled, v.Telegram.ChatID, v.Telegram.TokenSet = set.Telegram.Enabled, set.Telegram.ChatID, set.Telegram.Token != ""
	em := set.Email
	v.Email.Enabled, v.Email.Host, v.Email.Port, v.Email.Security, v.Email.User, v.Email.PassSet, v.Email.From, v.Email.To = em.Enabled, em.Host, em.Port, em.Security, em.User, em.Pass != "", em.From, em.To
	if v.Email.Security == "" {
		v.Email.Security, v.Email.Port = "starttls", 587
	}
	for _, r := range ruleInfo {
		v.RuleInfo = append(v.RuleInfo, ruleDesc{r.ID, r.Title, r.Desc})
	}
	return v
}

func (s *Server) handleSettingsGet(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, s.settingsView())
}

func (s *Server) handleSettingsPut(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct {
		Telegram struct {
			Enabled    bool   `json:"enabled"`
			ChatID     string `json:"chatId"`
			Token      string `json:"token"`
			ClearToken bool   `json:"clearToken"`
		} `json:"telegram"`
		Email struct {
			Enabled   bool   `json:"enabled"`
			Host      string `json:"host"`
			Port      int    `json:"port"`
			Security  string `json:"security"`
			User      string `json:"user"`
			Pass      string `json:"pass"`
			ClearPass bool   `json:"clearPass"`
			From      string `json:"from"`
			To        string `json:"to"`
		} `json:"email"`
		NVDKey             *string         `json:"nvdKey"`
		OfflineMinutes     int             `json:"offlineMinutes"`
		DiskFreePct        int             `json:"diskFreePct"`
		BatteryPct         *int            `json:"batteryPct"`
		AutoScan           bool            `json:"autoScan"`
		ScanEveryHours     int             `json:"scanEveryHours"`
		Rules              map[string]bool `json:"rules"`
		UpdateRepo         *string         `json:"updateRepo"`
		ManualAgentUpdates *bool           `json:"manualAgentUpdates"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.UpdateRepo != nil {
		*req.UpdateRepo = strings.TrimSpace(*req.UpdateRepo)
		if *req.UpdateRepo != "" && !reRepo.MatchString(*req.UpdateRepo) {
			writeErr(w, 400, "the repository must look like owner/name")
			return
		}
	}
	tok := strings.TrimSpace(req.Telegram.Token)
	chat := strings.TrimSpace(req.Telegram.ChatID)
	if len(tok) > 200 || len(chat) > 100 || strings.ContainsAny(tok+chat, " \r\n\t/") {
		writeErr(w, 400, "bad Telegram token or chat id")
		return
	}
	em := EmailSettings{Enabled: req.Email.Enabled, Host: req.Email.Host, Port: req.Email.Port, Security: req.Email.Security, User: req.Email.User, From: req.Email.From, To: req.Email.To}
	if em.Host != "" || em.Enabled {
		if err := validateEmail(&em); err != nil {
			writeErr(w, 400, err.Error())
			return
		}
	}
	if req.OfflineMinutes < 0 || req.OfflineMinutes > 10080 || req.DiskFreePct < 0 || req.DiskFreePct > 90 || val(req.BatteryPct) < 0 || val(req.BatteryPct) > 95 || req.ScanEveryHours < 1 || req.ScanEveryHours > 24*30 {
		writeErr(w, 400, "a setting is out of range")
		return
	}
	s.db.update(func(d *dbData) {
		set := &d.Settings
		set.Telegram.Enabled, set.Telegram.ChatID = req.Telegram.Enabled, chat
		if tok != "" {
			set.Telegram.Token = tok
		}
		if req.Telegram.ClearToken {
			set.Telegram.Token = ""
		}
		pass := set.Email.Pass
		if req.Email.Pass != "" {
			pass = req.Email.Pass
		}
		if req.Email.ClearPass || em.User == "" {
			pass = ""
		}
		em.Pass = pass
		set.Email = em
		if req.NVDKey != nil {
			set.NVDKey = strings.TrimSpace(*req.NVDKey)
		}
		if req.UpdateRepo != nil {
			set.UpdateRepo = *req.UpdateRepo
		}
		if req.ManualAgentUpdates != nil {
			set.ManualAgentUpdates = *req.ManualAgentUpdates
		}
		set.OfflineMinutes, set.DiskFreePct, set.AutoScan, set.ScanEveryHours = req.OfflineMinutes, req.DiskFreePct, req.AutoScan, req.ScanEveryHours
		if req.BatteryPct != nil {
			set.BatteryPct = *req.BatteryPct
			if set.BatteryPct == 0 {
				set.BatteryPct = batteryNever
			}
		}
		for _, ri := range ruleInfo {
			if v, ok := req.Rules[ri.ID]; ok {
				set.Rules[ri.ID] = v
			}
		}
	})
	s.record(r, "settings_changed", "", "")
	writeJSON(w, 200, s.settingsView())
}

func (s *Server) handleTelegramTest(w http.ResponseWriter, r *http.Request, sess *session) {
	set := s.db.settings()
	if set.Telegram.Token == "" || set.Telegram.ChatID == "" {
		writeErr(w, 400, "save a bot token and chat id first")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	if err := sendTelegram(ctx, set.Telegram.Token, set.Telegram.ChatID, "✅ Helm: test notification. Alerts will arrive here."); err != nil {
		writeErr(w, 502, err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
