package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"helm/internal/proto"
	"helm/internal/ws"
)

type actorKey struct{}

// withActor notes which console user a request belongs to, for the activity log.
func withActor(r *http.Request, user string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), actorKey{}, user))
}

// actorOf returns the console user a request belongs to, or "".
func actorOf(r *http.Request) string {
	u, _ := r.Context().Value(actorKey{}).(string)
	return u
}

// record writes an audit entry for a request.
func (s *Server) record(r *http.Request, action, device, detail string) {
	s.audit.add(AuditEntry{User: actorOf(r), IP: s.clientIP(r), Action: action, Device: device, Detail: detail})
}

// ---- auth endpoints ----

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "bad origin")
		return
	}
	if !s.loginIP.allowed(ip) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	var req struct{ User, Password, Code string }
	if !readJSON(w, r, &req) {
		return
	}
	if !s.loginAcct.allowed(s.acctKey(req.User)) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	if !s.st.HasAdmin() {
		writeErr(w, http.StatusServiceUnavailable, "no administrator configured; run: helm-server init-admin")
		return
	}
	adm := s.st.account(req.User)
	if adm == nil { // unknown user: spend the same time as a real check
		adm = &Admin{User: "\x00", Salt: make([]byte, 16), Hash: make([]byte, 32), Iter: pbkdf2Iter}
	}
	pwOK := checkPassword(adm, req.User, req.Password) && adm.User != "\x00"
	step, codeOK := adm.checkCode(req.Code)
	if !pwOK || !codeOK {
		s.loginIP.fail(ip)
		s.loginAcct.fail(s.acctKey(req.User))
		// name the account only when it exists: what was typed may be a password in the wrong box
		s.audit.add(AuditEntry{User: strings.Trim(adm.User, "\x00"), IP: ip, Action: "login_failed"})
		time.Sleep(500 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if !s.st.takeStep(adm.User, step) { // the same code used twice at once
		s.loginIP.fail(ip)
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	s.loginIP.reset(ip)
	token, sess := s.sess.create(ip, r.UserAgent(), adm.User, adm.Role)
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: token, Path: "/", HttpOnly: true,
		Secure: !s.cfg.Dev, SameSite: http.SameSiteStrictMode})
	s.audit.add(AuditEntry{User: adm.User, IP: ip, Action: "login", Detail: adm.User})
	writeJSON(w, 200, map[string]any{"user": adm.User, "role": roleName(adm.Role), "csrf": sess.CSRF})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request, sess *session) {
	adm := s.st.account(sess.User)
	if adm == nil {
		writeErr(w, http.StatusUnauthorized, "not signed in")
		return
	}
	writeJSON(w, 200, map[string]any{"user": adm.User, "role": roleName(adm.Role), "csrf": sess.CSRF, "totp": adm.TOTPSecret != "", "stepUp": s.sess.stepUpValid(sess),
		"stepUpUntil": sess.StepUpUntil, "fullName": adm.FullName, "email": adm.Email, "title": adm.Title})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request, sess *session) {
	s.sess.destroy(sess)
	http.SetCookie(w, &http.Cookie{Name: s.cookieName(), Value: "", Path: "/", MaxAge: -1, HttpOnly: true,
		Secure: !s.cfg.Dev, SameSite: http.SameSiteStrictMode})
	s.record(r, "logout", "", "")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleStepUp(w http.ResponseWriter, r *http.Request, sess *session) {
	ip := s.clientIP(r)
	if !s.loginIP.allowed(ip) || !s.loginAcct.allowed(s.acctKey(sess.User)) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	var req struct{ Code, Password string }
	if !readJSON(w, r, &req) {
		return
	}
	adm := s.st.account(sess.User)
	step, ok := adm.checkCode(req.Code)
	if adm.TOTPSecret == "" { // two-step verification is off: confirm with the password instead
		ok = checkPassword(adm, adm.User, req.Password)
	}
	if !ok {
		s.loginIP.fail(ip)
		s.loginAcct.fail(s.acctKey(sess.User))
		s.record(r, "stepup_failed", "", "")
		writeErr(w, http.StatusUnauthorized, "invalid or already used code (wait for the next one)")
		return
	}
	if !s.st.takeStep(sess.User, step) {
		writeErr(w, http.StatusUnauthorized, "invalid or already used code (wait for the next one)")
		return
	}
	s.sess.grantStepUp(sess)
	s.record(r, "stepup", "", "")
	writeJSON(w, 200, map[string]any{"stepUpUntil": sess.StepUpUntil})
}

// handleChangePassword sets a new administrator password. It needs a step-up window and the current
// password, and signs out every other session.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct{ Current, New string }
	if !readJSON(w, r, &req) {
		return
	}
	if err := ValidatePasswordStrength(req.New); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ip := s.clientIP(r)
	if !s.loginIP.allowed(ip) || !s.loginAcct.allowed(s.acctKey(sess.User)) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	adm := s.st.account(sess.User)
	if !checkPassword(adm, adm.User, req.Current) {
		s.loginIP.fail(ip)
		s.loginAcct.fail(s.acctKey(sess.User))
		s.record(r, "password_change_failed", "", "")
		writeErr(w, http.StatusUnauthorized, "current password is wrong")
		return
	}
	if err := s.st.setPasswordFor(sess.User, req.New); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.sess.destroyAllExcept(sess)
	s.record(r, "password_changed", "", "")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleChangeUsername renames the administrator. It needs a step-up window and the current password.
func (s *Server) handleChangeUsername(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct{ NewUser, Password string }
	if !readJSON(w, r, &req) {
		return
	}
	nu := strings.TrimSpace(req.NewUser)
	if l := len([]rune(nu)); l < 3 || l > 40 || strings.ContainsAny(nu, "\r\n\t") {
		writeErr(w, http.StatusBadRequest, "the username must be 3-40 characters")
		return
	}
	ip := s.clientIP(r)
	if !s.loginIP.allowed(ip) || !s.loginAcct.allowed(s.acctKey(sess.User)) {
		writeErr(w, http.StatusTooManyRequests, "too many attempts, try again later")
		return
	}
	adm := s.st.account(sess.User)
	if !checkPassword(adm, adm.User, req.Password) {
		s.loginIP.fail(ip)
		s.loginAcct.fail(s.acctKey(sess.User))
		s.record(r, "username_change_failed", "", "")
		writeErr(w, http.StatusUnauthorized, "current password is wrong")
		return
	}
	if err := s.st.update(func(d *data) error {
		if nu != sess.User && d.findUser(nu) != nil {
			return errors.New("that username is already taken")
		}
		if a := d.findUser(sess.User); a != nil {
			a.User = nu
		}
		return nil
	}); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	s.sess.rename(sess.User, nu)
	s.record(r, "username_changed", "", nu)
	writeJSON(w, 200, map[string]any{"user": nu})
}

func roleName(r string) string {
	if r == "viewer" {
		return "viewer"
	}
	return "admin"
}

func (s *Server) baseURL(r *http.Request) string {
	scheme := "https"
	if s.cfg.Dev {
		scheme = "http"
	}
	return scheme + "://" + r.Host
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request, sess *session) {
	_, msiErr := os.Stat(filepath.Join(s.cfg.DataDir, "dist", "Helm-Agent.msi"))
	_, tplErr := os.Stat(filepath.Join(s.cfg.DataDir, "dist", "Helm-Agent.template.msi"))
	var dist []string
	if ents, err := os.ReadDir(filepath.Join(s.cfg.DataDir, "dist")); err == nil {
		for _, e := range ents {
			if !e.IsDir() && reFile.MatchString(e.Name()) && !strings.HasSuffix(e.Name(), ".version") && !strings.HasSuffix(e.Name(), ".sig") {
				dist = append(dist, e.Name())
			}
		}
	}
	writeJSON(w, 200, map[string]any{"version": s.cfg.Version, "baseUrl": s.baseURL(r), "msi": msiErr == nil, "installer": tplErr == nil,
		"releases": s.listReleases(), "dist": dist, "brand": map[string]any{"accent": s.db.settings().Brand.Accent, "accentKey": s.db.settings().Brand.AccentKey}})
}

// ---- devices ----

type deviceView struct {
	ID        string       `json:"id"`
	Name      string       `json:"name"`
	Notes     string       `json:"notes"`
	Group     string       `json:"group"`
	Tags      []string     `json:"tags"`
	Security  *secSummary  `json:"security,omitempty"`
	Approved  bool         `json:"approved"`
	Modules   []string     `json:"modules"`
	Onboarded bool         `json:"onboarded"`
	Opts      DeviceOpts   `json:"opts"`
	PlanID    string       `json:"planId"`
	Override  []string     `json:"override"`
	Online    bool         `json:"online"`
	LastSeen  time.Time    `json:"lastSeen"`
	LastIP    string       `json:"lastIp"`
	Via       string       `json:"via"`
	CreatedAt time.Time    `json:"createdAt"`
	Hello     *proto.Hello `json:"hello,omitempty"`
	Stats     *proto.Stats `json:"stats,omitempty"`
	StatsAt   time.Time    `json:"statsAt,omitempty"`
	Maint     *Maintenance `json:"maintenance,omitempty"`
	Away      *awayView    `json:"away,omitempty"`   // only when one PC is asked for
	Health    *healthView  `json:"health,omitempty"` // likewise
}

func (s *Server) view(d Device, online map[string]*Agent) deviceView {
	v := deviceView{ID: d.ID, Name: d.Name, Notes: d.Notes, Group: d.Group, Tags: d.Tags, Approved: d.Approved, LastSeen: d.LastSeen,
		LastIP: d.LastIP, Via: d.Via, CreatedAt: d.CreatedAt, Hello: d.Hello}
	if v.Tags == nil {
		v.Tags = []string{}
	}
	v.Opts = d.Opts
	v.PlanID, v.Override = d.PlanID, d.Override
	if v.Override == nil {
		v.Override = []string{}
	}
	v.Onboarded = d.Onboarded || len(d.Modules) > 0 || d.Approved // approved before 1.0 counts as onboarded
	v.Modules = d.Modules
	if !d.Onboarded && len(d.Modules) == 0 && d.Approved {
		v.Modules = []string{"rmm"}
	}
	if v.Modules == nil {
		v.Modules = []string{}
	}
	if a := online[d.ID]; a != nil {
		v.Online = true
		v.Stats, v.StatsAt = a.stats()
	}
	if d.Approved {
		v.Security = s.secSummaryFor(d.ID)
	}
	s.db.view(func(x *dbData) {
		if m := x.Maint[d.ID]; m.active(time.Now()) {
			c := *m
			v.Maint = &c
		}
	})
	return v
}

func (s *Server) handleDevices(w http.ResponseWriter, r *http.Request, sess *session) {
	online := s.hub.onlineIDs()
	out := []deviceView{}
	for _, d := range s.st.devices() {
		out = append(out, s.view(d, online))
	}
	writeJSON(w, 200, out)
}

func (s *Server) handleDevice(w http.ResponseWriter, r *http.Request, sess *session) {
	d, ok := s.st.device(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "no such device")
		return
	}
	online := s.hub.onlineIDs()
	v := s.view(d, online)
	v.Away = s.whyAway(d, online)
	v.Health = s.healthView(d.ID)
	writeJSON(w, 200, v)
}

func (s *Server) handleApprove(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	err := s.st.update(func(d *data) error {
		dev := d.Devices[id]
		if dev == nil {
			return errors.New("no such device")
		}
		dev.Approved = true
		return nil
	})
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	if a := s.hub.online(id); a != nil {
		a.setModules([]string{"rmm"})
		a.approved.Store(true)
		_ = a.send(proto.Frame{T: proto.TApproved})
		s.diskConnected(a)
	}
	s.record(r, "device_approved", id, "")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

// handleOnboard finishes setting up a PC that has just connected: the person picks which modules it gets
// (RMM, Antivirus, EDR, any mix) and, if they like, a name, group and tags. Choosing a plan approves the PC.
func (s *Server) handleOnboard(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		PlanID  string   `json:"planId"`
		Modules []string `json:"modules"`
		Name    string   `json:"name"`
		Group   string   `json:"group"`
		Tags    []string `json:"tags"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if req.PlanID != "" {
		p := s.plan(req.PlanID)
		if p == nil {
			writeErr(w, 400, "no such plan")
			return
		}
		req.Modules = p.Modules
	}
	mods := cleanModules(req.Modules)
	if len(mods) == 0 {
		writeErr(w, 400, "pick at least one module")
		return
	}
	if len(req.Name) > 100 || len(req.Group) > 40 || len(req.Tags) > 20 {
		writeErr(w, 400, "name, group or tags too long")
		return
	}
	err := s.st.update(func(d *data) error {
		dev := d.Devices[id]
		if dev == nil {
			return errors.New("no such device")
		}
		dev.Modules, dev.Onboarded, dev.Approved = mods, true, true
		dev.PlanID, dev.Override, dev.Own = req.PlanID, nil, nil
		if n := strings.TrimSpace(req.Name); n != "" {
			dev.Name = n
		}
		if g := strings.TrimSpace(req.Group); g != "" {
			dev.Group = g
		}
		if len(req.Tags) > 0 {
			dev.Tags = nil
			for _, t := range req.Tags {
				if t = strings.TrimSpace(t); t != "" && len(t) <= 30 {
					dev.Tags = append(dev.Tags, t)
				}
			}
		}
		return nil
	})
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	if a := s.hub.online(id); a != nil {
		a.setModules(mods)
		a.approved.Store(true)
		_ = a.send(proto.Frame{T: proto.TApproved})
		s.diskConnected(a)
	}
	if req.PlanID != "" {
		s.applyDevice(id) // options, agent settings and self management come from the plan
	}
	s.kickAV(id, mods) // offline PCs are remembered and set up when they connect
	s.record(r, "device_onboarded", id, strings.Join(mods, "+")+" plan="+req.PlanID)
	writeJSON(w, 200, map[string]any{"ok": true, "modules": mods})
}

// handleModules changes the plan of a PC that is already onboarded.
func (s *Server) handleModules(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		Modules []string `json:"modules"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	mods := cleanModules(req.Modules)
	if len(mods) == 0 {
		writeErr(w, 400, "pick at least one module")
		return
	}
	err := s.st.update(func(d *data) error {
		dev := d.Devices[id]
		if dev == nil {
			return errors.New("no such device")
		}
		dev.Modules, dev.Onboarded = mods, true
		dev.PlanID, dev.Override, dev.Own = "", nil, nil // choosing modules by hand takes the PC off its plan
		return nil
	})
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	if a := s.hub.online(id); a != nil {
		a.setModules(mods)
		_ = a.send(s.policyFrame(Device{Modules: mods}))
		_ = a.send(s.controlFrame(Device{ID: id, Modules: mods}))
	}
	s.kickAV(id, mods)
	s.record(r, "device_modules", id, strings.Join(mods, "+"))
	writeJSON(w, 200, map[string]any{"ok": true, "modules": mods})
}

func (s *Server) handleEdit(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		Name, Notes, Group string
		Tags               []string
	}
	if !readJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Group = strings.TrimSpace(req.Group)
	if req.Name == "" || len(req.Name) > 80 || len(req.Notes) > 2000 || len(req.Group) > 40 {
		writeErr(w, 400, "name must be 1-80 characters, notes up to 2000, group up to 40")
		return
	}
	tags := []string{}
	seen := map[string]bool{}
	for _, t := range req.Tags {
		t = strings.ToLower(strings.TrimSpace(t))
		if t == "" || seen[t] {
			continue
		}
		if len(t) > 30 || len(tags) >= 12 {
			writeErr(w, 400, "tags: up to 12, each up to 30 characters")
			return
		}
		seen[t] = true
		tags = append(tags, t)
	}
	err := s.st.update(func(d *data) error {
		dev := d.Devices[id]
		if dev == nil {
			return errors.New("no such device")
		}
		dev.Name, dev.Notes, dev.Group, dev.Tags = req.Name, req.Notes, req.Group, tags
		return nil
	})
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	s.record(r, "device_edited", id, req.Name)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	if !s.needStepUp(w, sess) {
		return
	}
	err := s.st.update(func(d *data) error {
		if d.Devices[id] == nil {
			return errors.New("no such device")
		}
		delete(d.Devices, id)
		return nil
	})
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	if a := s.hub.online(id); a != nil {
		_ = a.send(proto.Frame{T: proto.TRevoked})
		a.conn.Close(ws.ClosePolicy, "revoked")
	}
	s.hist.drop(id)
	s.db.update(func(x *dbData) {
		delete(x.Scans, id)
		delete(x.FixRuns, id)
		delete(x.Disk, id)
		delete(x.Maint, id)
		delete(x.Away, id)
		forgetControl(x, id)
		delete(x.Health, id)
		delete(x.Chat, id)
	})
	s.chatSweepFiles()
	s.record(r, "device_deleted", id, "")
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleCmd(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
		Wait int             `json:"wait"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	spec, ok := commands[req.Name]
	if !ok || req.Name == "wol" || req.Name == "focus.get" {
		writeErr(w, 400, "unknown command")
		return
	}
	if spec.Danger && !s.needStepUp(w, sess) {
		return
	}
	if len(req.Args) > 0 && !json.Valid(req.Args) {
		writeErr(w, 400, "args must be JSON")
		return
	}
	job, err := s.hub.dispatch(id, req.Name, req.Args, sess.User)
	if err != nil {
		code := 409
		if errors.Is(err, errUnknownC) {
			code = 400
		}
		writeErr(w, code, err.Error())
		return
	}
	detail := req.Name
	if len(req.Args) > 0 {
		detail += " " + string(req.Args)
	}
	s.record(r, "command", id, detail)
	if req.Wait > 0 {
		if req.Wait > 90 {
			req.Wait = 90
		}
		job = s.hub.wait(job.ID, time.Duration(req.Wait)*time.Second)
	}
	writeJSON(w, 200, job)
}

func (s *Server) handleJob(w http.ResponseWriter, r *http.Request, sess *session) {
	j := s.hub.snapshot(r.PathValue("id"))
	if j == nil {
		writeErr(w, 404, "no such job")
		return
	}
	writeJSON(w, 200, j)
}

func (s *Server) handleDeviceJobs(w http.ResponseWriter, r *http.Request, sess *session) {
	jobs := s.hub.jobsFor(r.PathValue("id"), 50)
	if jobs == nil {
		jobs = []*Job{}
	}
	writeJSON(w, 200, jobs)
}

// handleWake asks another online PC on the same network to send a magic packet.
func (s *Server) handleWake(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	target, ok := s.st.device(id)
	if !ok || target.Hello == nil || len(target.Hello.MACs) == 0 {
		writeErr(w, 404, "device unknown or has no MAC address on record")
		return
	}
	if s.hub.online(id) != nil {
		writeErr(w, 409, "device is already online")
		return
	}
	var relay *Agent
	for rid, a := range s.hub.onlineIDs() {
		if rid == id || !a.approved.Load() {
			continue
		}
		rd, _ := s.st.device(rid)
		if rd.Hello != nil && sameLAN(rd, target) {
			relay = a
			break
		}
	}
	if relay == nil { // no helper PC on that network: try from the server itself
		n, err := wakeFromServer(target.Hello.MACs)
		if err != nil {
			writeErr(w, 409, "no other online PC on the same network, and the server could not send it: "+err.Error())
			return
		}
		s.record(r, "wake", id, "from the server")
		writeJSON(w, 200, map[string]any{"via": "the server (works only if it is on the same network as the PC)", "sent": n})
		return
	}
	args, _ := json.Marshal(map[string]any{"macs": target.Hello.MACs})
	job, err := s.hub.dispatch(relay.ID, "wol", args, sess.User)
	if err != nil {
		writeErr(w, 409, err.Error())
		return
	}
	s.record(r, "wake", id, "via "+relay.ID)
	writeJSON(w, 200, s.hub.wait(job.ID, 15*time.Second))
}

// sameLAN is true when both devices share a /24 on a private address (or the
// same public IP when no private addresses are known).
func sameLAN(a, b Device) bool {
	for _, x := range a.Hello.IPs {
		for _, y := range b.Hello.IPs {
			if p1, p2 := net.ParseIP(x), net.ParseIP(y); p1 != nil && p2 != nil && p1.To4() != nil && p2.To4() != nil &&
				p1.IsPrivate() && p1.Mask(net.CIDRMask(24, 32)).Equal(p2.Mask(net.CIDRMask(24, 32))) {
				return true
			}
		}
	}
	return false
}

// ---- tokens, audit ----

func (s *Server) handleTokens(w http.ResponseWriter, r *http.Request, sess *session) {
	writeJSON(w, 200, s.st.tokens())
}

func (s *Server) handleCreateToken(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct {
		Label    string   `json:"label"`
		Hours    int      `json:"hours"`
		MaxUses  int      `json:"maxUses"`
		Days     int      `json:"days"`
		Reusable bool     `json:"reusable"`
		Profile  *Profile `json:"profile"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	pf, perr := cleanProfile(req.Profile)
	if perr != nil {
		writeErr(w, 400, perr.Error())
		return
	}
	if len(req.Label) > 80 {
		writeErr(w, 400, "label too long")
		return
	}
	if req.Reusable {
		if req.MaxUses < 0 || req.MaxUses > 100000 || req.Days < 0 || req.Days > 3650 {
			writeErr(w, 400, "the use limit or the number of days is out of range")
			return
		}
		if strings.TrimSpace(req.Label) == "" {
			req.Label = "Reusable installer " + time.Now().Format("2006-01-02")
		}
		plain, t, err := s.st.CreateReusable(req.Label, req.MaxUses, req.Days, pf)
		if err != nil {
			writeErr(w, 500, err.Error())
			return
		}
		s.record(r, "token_created", "", "reusable: "+req.Label)
		writeJSON(w, 200, map[string]any{"token": plain, "info": t})
		return
	}
	plain, t, err := s.st.CreateTokenP(req.Label, tokenTTL, 1, pf)
	if err != nil {
		writeErr(w, 500, err.Error())
		return
	}
	s.record(r, "token_created", "", req.Label)
	writeJSON(w, 200, map[string]any{"token": plain, "info": t})
}

func (s *Server) handleRevokeToken(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	err := s.st.update(func(d *data) error {
		t := d.Tokens[id]
		if t == nil {
			return errors.New("no such token")
		}
		t.Revoked = true
		return nil
	})
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	s.record(r, "token_revoked", "", id)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) handleAudit(w http.ResponseWriter, r *http.Request, sess *session) {
	n, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if n <= 0 || n > 1000 {
		n = 200
	}
	writeJSON(w, 200, s.audit.tail(n))
}

// ---- agent endpoints ----

func (a *Agent) stats() (*proto.Stats, time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.Stats, a.StatsAt
}

func (s *Server) authAgent(w http.ResponseWriter, r *http.Request) (Device, bool) {
	ip := s.clientIP(r)
	if !s.agentIP.allowed(ip) {
		writeErr(w, http.StatusTooManyRequests, "too many failures")
		return Device{}, false
	}
	id := r.Header.Get("X-Helm-Device")
	secret := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	d, ok := s.st.AuthDevice(id, secret)
	if !ok {
		s.agentIP.fail(ip)
		s.noteDenied(id, ip)
		writeErr(w, http.StatusUnauthorized, "unknown device or bad credentials")
		return Device{}, false
	}
	return d, true
}

func (s *Server) handleEnroll(w http.ResponseWriter, r *http.Request) {
	ip := s.clientIP(r)
	if !s.agentIP.allowed(ip) {
		writeErr(w, http.StatusTooManyRequests, "too many failures")
		return
	}
	var req proto.EnrollRequest
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.Hello.Hostname) == 0 || len(req.Hello.Hostname) > 100 {
		writeErr(w, 400, "bad hostname")
		return
	}
	id, secret, err := s.st.Enroll(req.Token, req.Hello, ip)
	if err != nil {
		s.agentIP.fail(ip)
		s.audit.add(AuditEntry{IP: ip, Action: "enroll_rejected", Detail: req.Hello.Hostname})
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	s.audit.add(AuditEntry{IP: ip, Action: "enroll", Device: id, Detail: req.Hello.Hostname})
	writeJSON(w, 200, proto.EnrollResponse{DeviceID: id, Secret: secret})
}

func (s *Server) handleAgentWS(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.authAgent(w, r)
	if !ok {
		return
	}
	c, err := ws.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(4 << 20)
	c.SetIdleTimeout(90 * time.Second)
	c.KeepAlive(25 * time.Second)
	ip := s.clientIP(r)
	a := &Agent{ID: dev.ID, conn: c, Since: time.Now(), IP: ip}
	a.approved.Store(dev.Approved)
	a.setModules(dev.effectiveModules())
	go s.runPendingSetup(dev.ID)
	go s.catchUpScan(dev.ID) // a PC that just came online may have missed its scheduled scan
	s.hub.attach(a)
	s.st.touch(func(d *data) {
		if x := d.Devices[dev.ID]; x != nil {
			x.LastSeen, x.LastIP = time.Now().UTC(), ip
		}
	})
	var left error
	defer func() {
		if s.hub.online(a.ID) == a { // not when a newer connection of the same PC took over
			s.noteLeft(a.ID, left)
		}
		s.hub.detach(a)
		c.Close(ws.CloseNormal, "")
		s.st.touch(func(d *data) {
			if x := d.Devices[dev.ID]; x != nil {
				x.LastSeen = time.Now().UTC()
			}
		})
	}()
	_ = a.send(s.configFrame(r, dev))
	_ = a.send(s.policyFrame(dev))
	_ = a.send(s.controlFrame(dev))
	if dev.Approved {
		_ = a.send(proto.Frame{T: proto.TApproved})
		s.diskConnected(a)
	}
	for {
		op, msg, err := c.ReadMessage()
		if err != nil {
			left = err
			return
		}
		if op != ws.OpText {
			continue
		}
		var f proto.Frame
		if json.Unmarshal(msg, &f) != nil {
			continue
		}
		switch f.T {
		case proto.TAway:
			s.storeAway(dev.ID, f.Data)
		case proto.THello:
			var h proto.Hello
			if json.Unmarshal(f.Data, &h) == nil {
				h = h.Sanitize()
				s.st.touch(func(d *data) {
					if x := d.Devices[dev.ID]; x != nil {
						x.Hello = &h
					}
				})
				s.noteStart(dev.ID, h)
			}
		case proto.TStats:
			var st proto.Stats
			if json.Unmarshal(f.Data, &st) == nil {
				a.mu.Lock()
				a.Stats, a.StatsAt = &st, time.Now()
				a.mu.Unlock()
				s.hist.add(a.ID, st.CPU, st.MemUsed, st.MemTotal)
			}
		case proto.TResult:
			if j := s.hub.snapshot(f.ID); j != nil && j.DeviceID == a.ID {
				s.hub.finish(f.ID, clip(f.Err, 4000), f.Data)
			}
		case proto.TProgress:
			if j := s.hub.snapshot(f.ID); j != nil && j.DeviceID == a.ID {
				pct := -1
				if f.Pct > 0 {
					pct = f.Pct
				}
				s.hub.progress(f.ID, f.Msg, pct)
			}
		case proto.TDisk:
			if a.approved.Load() { // keys are only taken from PCs the owner has let in
				s.diskFrame(a, f)
			}
		case proto.TSelf:
			s.storeSelf(dev.ID, f.Data)
		case proto.TSupport:
			if a.approved.Load() { // a PC nobody has approved yet cannot raise alerts
				s.supportRequest(dev.ID, f.Msg, ip)
			}
		case proto.TChat:
			if !a.approved.Load() {
				break
			}
			switch f.ID {
			case proto.ChatSeen:
				s.chatSeen(dev.ID)
			case proto.ChatWaiting:
				s.chatWaiting(dev)
			default:
				s.chatFromUser(dev, f)
			}
		case proto.TTyping:
			if a.approved.Load() {
				chatTyping.Store(dev.ID, time.Now())
			}
		case proto.TOpenWait:
			s.hub.asking(f.SID, f.Msg == "now")
		case proto.TOpenFail:
			s.hub.refuse(f.SID, f.Err)
		}
	}
}

func (s *Server) handleAgentChan(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.authAgent(w, r)
	if !ok {
		return
	}
	ch, ok := s.hub.claimChannel(r.PathValue("sid"), dev.ID)
	if !ok {
		writeErr(w, 404, "no such channel")
		return
	}
	c, err := ws.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	c.SetReadLimit(16 << 20)
	c.SetIdleTimeout(5 * time.Minute)
	c.KeepAlive(25 * time.Second)
	ch <- c
}

var (
	reDir  = regexp.MustCompile(`^[a-z0-9_-]{1,40}$`)
	reFile = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]{0,119}$`) // never starts with a dot, so no "." or ".."
)

type releaseFile struct {
	Version string `json:"version"`
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
	Sig     string `json:"sig"`
}

func (s *Server) readRelease(dir string) (releaseFile, bool) {
	var rf releaseFile
	b, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "releases", dir, "latest.json"))
	if err != nil || json.Unmarshal(b, &rf) != nil || !reFile.MatchString(rf.File) {
		return rf, false
	}
	return rf, true
}

func (s *Server) listReleases() map[string]string {
	out := map[string]string{}
	ents, _ := os.ReadDir(filepath.Join(s.cfg.DataDir, "releases"))
	for _, e := range ents {
		if e.IsDir() && reDir.MatchString(e.Name()) {
			if rf, ok := s.readRelease(e.Name()); ok {
				out[e.Name()] = rf.Version
			}
		}
	}
	return out
}

func (s *Server) handleAgentUpdate(w http.ResponseWriter, r *http.Request) {
	dev, ok := s.authAgent(w, r)
	if !ok {
		return
	}
	goos, arch := r.URL.Query().Get("os"), r.URL.Query().Get("arch")
	dir := goos + "-" + arch
	if !reDir.MatchString(dir) {
		writeErr(w, 400, "bad platform")
		return
	}
	rf, ok := s.offer(dev, dir)
	if !ok || !semverNewer(rf.Version, r.URL.Query().Get("cur")) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, 200, proto.UpdateInfo{Version: rf.Version, URL: "/dl/releases/" + dir + "/" + rf.File,
		SHA256: rf.SHA256, Sig: rf.Sig})
}

// handleAgentMacApp tells an agent on a Mac about the package that holds the menu-bar app of its own version. The agent
// got that version through offer, so a test PC and the Release button hold the app back as well.
func (s *Server) handleAgentMacApp(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authAgent(w, r); !ok {
		return
	}
	arch, v := r.URL.Query().Get("arch"), r.URL.Query().Get("version")
	if arch != "arm64" && arch != "amd64" {
		writeErr(w, 400, "bad platform")
		return
	}
	name := "Helm-Agent-macos-" + arch + ".pkg"
	f, ok := s.readDistSig(name)
	if have, known := s.readDistVersion(name); !ok || !known || have != v {
		w.WriteHeader(http.StatusNoContent) // the packages can be added to a release later than the agents
		return
	}
	writeJSON(w, 200, proto.UpdateInfo{Version: v, URL: "/dl/" + name, SHA256: f.SHA256, Sig: f.Sig})
}

func (s *Server) handleDownloadRelease(w http.ResponseWriter, r *http.Request) {
	dir, file := r.PathValue("dir"), r.PathValue("file")
	if !reDir.MatchString(dir) || !reFile.MatchString(file) || file == "latest.json" || file == "released.json" {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join(s.cfg.DataDir, "releases", dir, file))
}

func (s *Server) handleDownloadDist(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	if !reFile.MatchString(file) {
		http.NotFound(w, r)
		return
	}
	http.ServeFile(w, r, filepath.Join(s.cfg.DataDir, "dist", file))
}

// semverNewer reports whether a is a strictly newer dotted version than b.
func semverNewer(a, b string) bool {
	pa, pb := parseVer(a), parseVer(b)
	for i := 0; i < 3; i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parseVer(v string) [3]int {
	var out [3]int
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	for i, p := range strings.SplitN(v, ".", 3) {
		out[i], _ = strconv.Atoi(p)
	}
	return out
}

// handleAuthConfig tells the login page whether to ask for an authenticator code.
func (s *Server) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	adm := s.st.admin()
	writeJSON(w, 200, map[string]any{"totp": adm == nil || adm.TOTPSecret != "", "google": s.googleOn(), "version": s.cfg.Version})
}

// acctKey names the rate-limit bucket of a sign-in attempt: one per real user, so one person's mistakes (or an
// attacker guessing one name) never lock the others out, and one shared bucket for names that do not exist so the
// table cannot be grown by guessing random names.
func (s *Server) acctKey(user string) string {
	if s.st.account(user) != nil {
		return "u:" + user
	}
	return "unknown"
}

// clip limits text that came from an agent.
func clip(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// handleOpts sets the per-PC switches (Fast Startup, Linux real-time protection) and applies them straight away.
func (s *Server) handleOpts(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req DeviceOpts
	if !readJSON(w, r, &req) {
		return
	}
	var mods []string
	err := s.st.update(func(d *data) error {
		dev := d.Devices[id]
		if dev == nil {
			return errors.New("no such device")
		}
		dev.Opts = req
		mods = dev.effectiveModules()
		return nil
	})
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	s.kickAV(id, mods)
	s.record(r, "device_options", id, fmt.Sprintf("fastStartupOff=%v linuxRealtime=%v", req.FastStartupOff, req.LinuxRealtime))
	writeJSON(w, 200, map[string]any{"ok": true, "opts": req})
}
