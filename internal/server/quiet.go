package server

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Calmer alerts: quiet hours, one message when several PCs drop together, and maintenance mode for a PC. The list of
// alerts in the console always shows everything; this is about the messages that reach a phone.

// QuietHours is a daily period, in the server's local time, in which only critical alerts are sent.
type QuietHours struct {
	Enabled bool   `json:"enabled"`
	From    string `json:"from"` // HH:MM
	To      string `json:"to"`
}

// HeldMsg is a message that waits: for the end of the quiet hours, or a moment to see whether more PCs drop.
type HeldMsg struct {
	At       time.Time `json:"at"`
	Kind     string    `json:"kind"` // "" (quiet hours) | offline | back
	Severity string    `json:"severity"`
	Text     string    `json:"text"`
	Device   string    `json:"device,omitempty"`
	Name     string    `json:"name,omitempty"`
}

// Maintenance silences a PC: no new alerts about it until it ends.
type Maintenance struct {
	Since time.Time `json:"since"`
	Until time.Time `json:"until"` // zero: until it is switched off
	Note  string    `json:"note,omitempty"`
	User  string    `json:"user,omitempty"`
}

func (m *Maintenance) active(now time.Time) bool {
	return m != nil && (m.Until.IsZero() || now.Before(m.Until))
}

const (
	maxHeld      = 200
	maxListed    = 25
	groupedFewer = 3 // fewer PCs than this get a message each
)

// groupWait is how long "PC is offline" messages wait for others. PCs on one connection notice its loss at different moments.
var groupWait = 75 * time.Second

var reClock = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

func (q QuietHours) at(now time.Time) bool {
	if !q.Enabled || q.From == q.To || !reClock.MatchString(q.From) || !reClock.MatchString(q.To) {
		return false
	}
	c := now.Local().Format("15:04")
	if q.From < q.To {
		return c >= q.From && c < q.To
	}
	return c >= q.From || c < q.To
}

func (s *Server) hold(m HeldMsg) {
	s.db.update(func(d *dbData) {
		d.Held = append(d.Held, m)
		if len(d.Held) > maxHeld {
			d.Held = d.Held[len(d.Held)-maxHeld:]
		}
	})
}

// deliver sends an alert message now, or keeps it until the quiet hours are over.
func (s *Server) deliver(sev, text string) {
	if now := time.Now(); sev != "critical" && s.db.settings().Quiet.at(now) {
		s.hold(HeldMsg{At: now.UTC(), Severity: sev, Text: text})
		return
	}
	s.notify(text)
}

// flushHeld sends what has waited long enough.
func (s *Server) flushHeld(now time.Time) {
	set := s.db.settings()
	quiet := set.Quiet.at(now)
	var off, back, night []HeldMsg
	s.db.change(func(d *dbData) bool {
		var first time.Time
		for _, m := range d.Held {
			if m.Kind != "" && (first.IsZero() || m.At.Before(first)) {
				first = m.At
			}
		}
		due := !first.IsZero() && now.Sub(first) >= groupWait
		var keep []HeldMsg
		for _, m := range d.Held {
			switch {
			case m.Kind == "offline" && due:
				off = append(off, m)
			case m.Kind == "back" && due:
				back = append(back, m)
			case m.Kind == "" && !quiet:
				night = append(night, m)
			default:
				keep = append(keep, m)
			}
		}
		if len(keep) == len(d.Held) {
			return false
		}
		d.Held = keep
		return true
	})
	s.sendGroup(off, "🟠 %d PCs went offline")
	s.sendGroup(back, "✅ Resolved: %d PCs are back online")
	if len(night) == 1 {
		s.notify(night[0].Text)
	} else if len(night) > 1 {
		lines := []string{fmt.Sprintf("Helm Cloud: %d messages from the quiet hours", len(night))}
		for i, m := range night {
			if i == maxListed {
				lines = append(lines, fmt.Sprintf("and %d more, see Alerts in Helm", len(night)-i))
				break
			}
			t := strings.TrimPrefix(m.Text, "Helm Cloud: ")
			lines = append(lines, m.At.Local().Format("15:04")+" "+firstLine(t, 160))
		}
		s.notify(strings.Join(lines, "\n"))
	}
}

func (s *Server) sendGroup(l []HeldMsg, title string) {
	if len(l) < groupedFewer {
		for _, m := range l {
			s.deliver(m.Severity, m.Text)
		}
		return
	}
	var names []string
	for _, m := range l {
		names = append(names, m.Name)
	}
	sort.Strings(names)
	list := names
	if len(list) > maxListed {
		list = append(append([]string{}, names[:maxListed]...), fmt.Sprintf("and %d more", len(names)-maxListed))
	}
	s.deliver(l[0].Severity, "Helm Cloud: "+fmt.Sprintf(title, len(l))+"\n"+strings.Join(list, ", "))
}

// holdOffline collects "is offline" messages. A PC that is back before its message went out causes no message at all.
func (s *Server) holdOffline(a Alert, text string) {
	s.hold(HeldMsg{At: time.Now().UTC(), Kind: "offline", Severity: a.Severity, Text: text, Device: a.DeviceID, Name: a.DeviceName})
}

func (s *Server) holdBack(a Alert, text string) {
	s.db.update(func(d *dbData) {
		for i, m := range d.Held {
			if m.Kind == "offline" && m.Device == a.DeviceID {
				d.Held = append(append([]HeldMsg{}, d.Held[:i]...), d.Held[i+1:]...)
				return
			}
		}
		d.Held = append(d.Held, HeldMsg{At: time.Now().UTC(), Kind: "back", Severity: a.Severity, Text: text, Device: a.DeviceID, Name: a.DeviceName})
	})
}

// ---- maintenance ----

// inMaintenance returns the PCs in maintenance and forgets the periods that are over.
func (s *Server) inMaintenance(now time.Time) map[string]bool {
	out := map[string]bool{}
	over := false
	s.db.view(func(d *dbData) {
		for id, m := range d.Maint {
			if m.active(now) {
				out[id] = true
			} else {
				over = true
			}
		}
	})
	if over {
		s.db.update(func(d *dbData) {
			for id, m := range d.Maint {
				if !m.active(now) {
					delete(d.Maint, id)
				}
			}
		})
	}
	return out
}

// silenced reports whether maintenance mode covers an alert. A person asking for help and a PC waiting for approval are
// not faults of the PC, so they always come through, and so does what concerns Helm itself.
func silenced(maint map[string]bool, rule, dev string) bool {
	return maint[dev] && rule != RuleSupport && rule != RuleNewDevice && rule != RuleServer
}

func (s *Server) handleMaintenance(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		On    bool   `json:"on"`
		Hours int    `json:"hours"` // 0: until switched off
		Note  string `json:"note"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	dev, ok := s.st.device(id)
	if !ok {
		writeErr(w, 404, "no such device")
		return
	}
	if req.Hours < 0 || req.Hours > 24*90 {
		writeErr(w, 400, "choose at most 90 days")
		return
	}
	var m *Maintenance
	if req.On {
		now := time.Now().UTC()
		m = &Maintenance{Since: now, Note: firstLine(req.Note, 200), User: sess.User}
		if req.Hours > 0 {
			m.Until = now.Add(time.Duration(req.Hours) * time.Hour)
		}
	}
	s.db.update(func(d *dbData) {
		if m == nil {
			delete(d.Maint, id)
			return
		}
		if d.Maint == nil {
			d.Maint = map[string]*Maintenance{}
		}
		d.Maint[id] = m
	})
	act, det := "maintenance_off", ""
	if m != nil {
		act, det = "maintenance_on", "until switched off"
		if req.Hours > 0 {
			det = fmt.Sprintf("for %d h", req.Hours)
		}
	}
	s.record(r, act, id, det)
	writeJSON(w, 200, s.view(dev, s.hub.onlineIDs()))
}

// ---- quiet hours API ----

type quietView struct {
	QuietHours
	ServerTime string `json:"serverTime"` // so the owner notices a server in another time zone
	Zone       string `json:"zone"`
	Now        bool   `json:"now"`
	Waiting    int    `json:"waiting"`
}

func (s *Server) quietView() quietView {
	now := time.Now()
	zone, off := now.Local().Zone()
	if !strings.HasPrefix(zone, "UTC") {
		zone += fmt.Sprintf(" (UTC%+d:%02d)", off/3600, (max(off, -off)%3600)/60)
	}
	v := quietView{QuietHours: s.db.settings().Quiet, ServerTime: now.Local().Format("15:04"), Zone: zone}
	if v.From == "" {
		v.From, v.To = "22:00", "07:00"
	}
	v.Now = v.QuietHours.at(now)
	s.db.view(func(d *dbData) { v.Waiting = len(d.Held) })
	return v
}

func (s *Server) handleQuietGet(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, s.quietView())
}

func (s *Server) handleQuietPut(w http.ResponseWriter, r *http.Request, sess *session) {
	var q QuietHours
	if !readJSON(w, r, &q) {
		return
	}
	if !reClock.MatchString(q.From) || !reClock.MatchString(q.To) {
		writeErr(w, 400, "enter both times as HH:MM")
		return
	}
	if q.Enabled && q.From == q.To {
		writeErr(w, 400, "the quiet hours must start and end at different times")
		return
	}
	s.db.update(func(d *dbData) { d.Settings.Quiet = q })
	s.record(r, "settings_changed", "", "quiet hours")
	writeJSON(w, 200, s.quietView())
}
