package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

var reAccent = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

const logoPrefix = "data:image/png;base64,"

var reNamePrefix = regexp.MustCompile(`^[A-Za-z0-9_-]{0,20}$`)

// cleanProfile validates a deploy profile from the portal; an empty profile becomes nil.
func cleanProfile(p *Profile) (*Profile, error) {
	if p == nil {
		return nil, nil
	}
	c := *p
	c.Group, c.Org, c.SupportText = strings.TrimSpace(c.Group), strings.TrimSpace(c.Org), strings.TrimSpace(c.SupportText)
	bad := func(s string) bool { return strings.ContainsAny(s, "\x00\r") }
	if len([]rune(c.Group)) > 40 || len([]rune(c.Org)) > 60 || len([]rune(c.SupportText)) > 200 || bad(c.Group) || bad(c.Org) || bad(c.SupportText) {
		return nil, errors.New("group, organisation or support text is too long")
	}
	if !reNamePrefix.MatchString(c.NamePrefix) {
		return nil, errors.New("the name prefix can use letters, digits, - and _ (20 characters)")
	}
	if c.Accent != "" && !reAccent.MatchString(c.Accent) {
		return nil, errors.New("the brand colour must look like #e3b04b")
	}
	if err := checkPNGLogo(c.Logo); err != nil {
		return nil, err
	}
	var tags []string
	for _, t := range c.Tags {
		if t = strings.TrimSpace(t); t != "" {
			if len([]rune(t)) > 30 || len(tags) >= 10 {
				return nil, errors.New("up to 10 tags of 30 characters")
			}
			tags = append(tags, t)
		}
	}
	c.Tags = tags
	c.Modules = cleanModules(c.Modules)
	if c.Group == "" && len(c.Tags) == 0 && c.NamePrefix == "" && !c.AutoApprove && c.Org == "" && c.SupportText == "" && !c.HideTray && !c.NoSupportBtn && c.Accent == "" && c.Logo == "" && len(c.Modules) == 0 {
		return nil, nil
	}
	return &c, nil
}

// configFrame builds the config frame sent to an agent when it connects. The colour always comes from
// the console's brand colour, so the agent on a PC looks like the portal; only tray and support choices are per PC.
func (s *Server) configFrame(r *http.Request, d Device) proto.Frame {
	cfg := proto.Config{ShowTray: true, AllowSupport: true, ChatFileMax: chatMaxFile}
	if p := d.Profile; p != nil {
		cfg.SupportText, cfg.ShowTray, cfg.AllowSupport = p.SupportText, !p.HideTray, !p.NoSupportBtn
	}
	if k := s.chatKey(); k != nil {
		cfg.ChatKey = k.Pub
	}
	br := s.db.settings().Brand
	cfg.Accent = br.Accent
	b, _ := json.Marshal(cfg)
	return proto.Frame{T: proto.TConfig, Data: b}
}

var supportLast sync.Map // device id -> last request time

type supportEntry struct {
	at  time.Time
	msg string
}

// supportReqs holds open support requests (device id -> entry); they show as an alert for a day.
var supportReqs sync.Map

// supportRequest records a "Request support" press from the tray as an audit entry and a visible alert.
func (s *Server) supportRequest(id, msg, ip string) {
	if t, ok := supportLast.Load(id); ok && time.Since(t.(time.Time)) < time.Minute {
		return
	}
	supportLast.Store(id, time.Now())
	msg = firstLine(msg, 300)
	s.audit.add(AuditEntry{IP: ip, Action: "support_requested", Device: id, Detail: msg})
	supportReqs.Store(id, supportEntry{time.Now(), msg})
	go s.evalAlerts()
}

// agentSettings are the installer's tray and support settings, editable per PC after it is onboarded. The look comes from the console's branding.
type agentSettings struct {
	SupportText  string `json:"supportText"`
	HideTray     bool   `json:"hideTray"`
	NoSupportBtn bool   `json:"noSupportBtn"`
}

// handleAgentSettings saves new agent settings for one PC and sends them to the agent at once when it is online.
func (s *Server) handleAgentSettings(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req agentSettings
	if !readJSON(w, r, &req) {
		return
	}
	var dev Device
	err := s.st.update(func(d *data) error {
		x := d.Devices[id]
		if x == nil {
			return errors.New("no such device")
		}
		p := Profile{}
		if x.Profile != nil {
			p = *x.Profile
		}
		p.SupportText, p.HideTray, p.NoSupportBtn = req.SupportText, req.HideTray, req.NoSupportBtn
		c, err := cleanProfile(&p)
		if err != nil {
			return err
		}
		x.Profile = c
		dev = *x
		return nil
	})
	if err != nil {
		writeErr(w, 400, err.Error())
		return
	}
	applied := false
	if a := s.hub.online(id); a != nil {
		applied = a.send(s.configFrame(r, dev)) == nil
	}
	s.record(r, "agent_settings", id, fmt.Sprintf("hideTray=%v noSupportBtn=%v", req.HideTray, req.NoSupportBtn))
	writeJSON(w, 200, map[string]any{"ok": true, "applied": applied, "profile": dev.Profile})
}

// pushConfigs sends the current settings to every PC that is online, e.g. after the console logo changed.
func (s *Server) pushConfigs(r *http.Request) {
	for id, a := range s.hub.onlineIDs() {
		if d, ok := s.st.device(id); ok {
			_ = a.send(s.configFrame(r, d))
		}
	}
}
