package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"helm/internal/proto"
)

// Plans. A plan is a named bundle: which modules a PC gets (remote management, antivirus, threat detection) and how that PC is looked
// after: its maintenance window, antivirus schedule, automatic fixes, PC options and, for the Self management
// plan, what the agent may do on its own. Every PC is on one plan and takes everything from it, except the
// sections that PC overrides with settings of its own. PCs from before plans existed have no plan and keep
// working exactly as they did (the server-wide maintenance window, daily and weekly scans).

// Sections of a plan that a single PC can override.
const (
	secModules = "modules"
	secPatch   = "patch"
	secAV      = "av"
	secFixes   = "fixes"
	secPC      = "pc"
	secSelf    = "self"
	secControl = "control"
)

var allSections = []string{secModules, secPatch, secAV, secFixes, secPC, secSelf, secControl}

// PlanPatch is the maintenance window of a plan.
type PlanPatch struct {
	UseGlobal bool `json:"useGlobal"` // follow the server-wide window under Settings instead of one of its own
	PatchSettings
}

// PlanAV is when scheduled scans run. They only apply to PCs without real-time protection, as before.
type PlanAV struct {
	QuickDaily bool `json:"quickDaily"`
	FullWeekly bool `json:"fullWeekly"`
	From       int  `json:"from"`     // scans may start from this hour (server time) ...
	To         int  `json:"to"`       // ... until this hour; the end may be earlier than the start for overnight
	Realtime   bool `json:"realtime"` // Linux: ClamAV on-access scanner (about 1 GB of memory)
}

// PlanFixes is automatic repair of failed configuration checks.
type PlanFixes struct {
	Auto bool     `json:"auto"` // apply fixes as soon as a scan finds the problem
	IDs  []string `json:"ids"`  // which fixes may be applied automatically; empty means every fix Helm offers
}

// PlanPC is how the PC itself is configured.
type PlanPC struct {
	FastStartupOff bool   `json:"fastStartupOff"` // Windows: lets Wake-on-LAN wake the PC from a full shutdown
	Encrypt        bool   `json:"encrypt"`        // turn BitLocker or FileVault on; never on a server
	HideTray       bool   `json:"hideTray"`
	NoSupportBtn   bool   `json:"noSupportBtn"`
	SupportText    string `json:"supportText"`
	TellFailing    bool   `json:"tellFailing"` // show a message on the PC when one of its disks is failing
}

// PlanSelf is what the agent may do on its own. Updates use the plan's maintenance window and restart setting,
// Fixes use the fix list above.
type PlanSelf struct {
	Enabled bool   `json:"enabled"`
	Mode    string `json:"mode"` // "local": keeps working when the server cannot be reached; "connected": only while online
	Updates bool   `json:"updates"`
	Fixes   bool   `json:"fixes"`
	Threats bool   `json:"threats"`
	Upkeep  bool   `json:"upkeep"`
}

// PlanSettings is everything a plan decides apart from its modules.
type PlanSettings struct {
	Patch PlanPatch `json:"patch"`
	AV    PlanAV    `json:"av"`
	Fixes PlanFixes `json:"fixes"`
	PC    PlanPC    `json:"pc"`
	Self  PlanSelf  `json:"self"`

	Control PlanControl `json:"control"`
}

// Plan is a named set of modules and settings.
type Plan struct {
	ID       string       `json:"id"`
	Name     string       `json:"name"`
	Desc     string       `json:"desc"`
	Builtin  bool         `json:"builtin,omitempty"`
	Modules  []string     `json:"modules"`
	Settings PlanSettings `json:"settings"`
}

// SelfRec is one thing the agent's self management did, kept for the PC's history.
type SelfRec struct {
	At     time.Time `json:"at"`
	Kind   string    `json:"kind"`
	OK     bool      `json:"ok"`
	Detail string    `json:"detail"`
	Drive  string    `json:"drive,omitempty"` // usb: which drive, so it can be approved
	Name   string    `json:"name,omitempty"`
}

const (
	selfPlanID    = "self"
	selfMinAgent  = "1.5.0" // first agent that runs self management
	maxSelfLog    = 100
	selfLocalMode = "local"
	selfConnMode  = "connected"
)

func defaultPlanSettings() PlanSettings {
	return PlanSettings{
		Patch: PlanPatch{UseGlobal: true, PatchSettings: PatchSettings{Days: []int{}, StartHour: 3, Hours: 4}},
		AV:    PlanAV{QuickDaily: true, FullWeekly: true, From: 1, To: 6},
		Fixes: PlanFixes{IDs: []string{}},
		Self:  PlanSelf{Mode: selfLocalMode},

		Control: PlanControl{USB: proto.USBAllow, Apps: []string{}},
	}
}

func builtinPlans() []*Plan {
	mk := func(id, name, desc string, mods ...string) *Plan {
		return &Plan{ID: id, Name: name, Desc: desc, Builtin: true, Modules: mods, Settings: defaultPlanSettings()}
	}
	self := mk(selfPlanID, "Self management", "The agent takes care of the PC on its own: installs updates, fixes security settings, deals with threats and keeps apps and services healthy.", "rmm", "av", "edr")
	self.Settings.Patch = PlanPatch{PatchSettings: PatchSettings{Enabled: true, Days: []int{0, 1, 2, 3, 4, 5, 6}, StartHour: 2, Hours: 4, AllowReboot: true}}
	self.Settings.Fixes.Auto = true
	self.Settings.Self = PlanSelf{Enabled: true, Mode: selfLocalMode, Updates: true, Fixes: true, Threats: true, Upkeep: true}
	return []*Plan{
		mk("rmm", "Remote management", "Remote screen, files, terminal, software and system updates.", "rmm"),
		mk("rmm-av", "Remote management + Antivirus", "Everything in Remote management, plus malware protection.", "rmm", "av"),
		mk("av-edr", "Antivirus + Threat detection", "Protection and detection without remote control.", "av", "edr"),
		mk("everything", "Everything", "Remote management, antivirus and threat detection.", "rmm", "av", "edr"),
		self,
	}
}

// ensurePlans adds the built-in plans on first start, and the Self management plan on servers that
// were set up before it existed, and brings old wording up to date.
func (s *Server) ensurePlans() {
	s.db.update(func(d *dbData) {
		if d.Plans == nil {
			d.Plans = map[string]*Plan{}
		}
		for _, p := range builtinPlans() {
			if d.Plans[p.ID] == nil {
				d.Plans[p.ID] = p
			} else if have := d.Plans[p.ID]; have.Builtin { // up to 2.1.14 threat detection was called EDR
				if have.Name == "Antivirus + EDR" {
					have.Name = p.Name
				}
				if have.Desc == "Remote management, antivirus and EDR." {
					have.Desc = p.Desc
				}
			}
		}
	})
}

func (s *Server) plan(id string) *Plan {
	if id == "" {
		return nil
	}
	var p *Plan
	s.db.view(func(d *dbData) {
		if x := d.Plans[id]; x != nil {
			cp := *x
			cp.Modules = append([]string(nil), x.Modules...)
			p = &cp
		}
	})
	return p
}

func inList(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Effective is what a PC actually gets: its plan with the sections it overrides replaced.
type Effective struct {
	PlanID   string       `json:"planId"`
	PlanName string       `json:"planName"`
	Modules  []string     `json:"modules"`
	Settings PlanSettings `json:"settings"`
}

func (s *Server) effective(d Device) Effective {
	p := s.plan(d.PlanID)
	if p == nil { // a PC from before plans, or whose plan was removed: it keeps what it has
		set := defaultPlanSettings()
		set.PC = PlanPC{FastStartupOff: d.Opts.FastStartupOff}
		set.AV.Realtime = d.Opts.LinuxRealtime
		if pr := d.Profile; pr != nil {
			set.PC.HideTray, set.PC.NoSupportBtn, set.PC.SupportText = pr.HideTray, pr.NoSupportBtn, pr.SupportText
		}
		return Effective{PlanName: "", Modules: d.effectiveModules(), Settings: set}
	}
	e := Effective{PlanID: p.ID, PlanName: p.Name, Modules: p.Modules, Settings: p.Settings}
	if d.Own != nil {
		for _, sec := range d.Override {
			switch sec {
			case secModules:
				e.Modules = d.Modules
			case secPatch:
				e.Settings.Patch = d.Own.Patch
			case secAV:
				e.Settings.AV = d.Own.AV
			case secFixes:
				e.Settings.Fixes = d.Own.Fixes
			case secPC:
				e.Settings.PC = d.Own.PC
			case secSelf:
				e.Settings.Self = d.Own.Self
			case secControl:
				e.Settings.Control = d.Own.Control
			}
		}
	} else if inList(d.Override, secModules) {
		e.Modules = d.Modules
	}
	return e
}

// agentSelf reports whether the agent on this PC runs the Self management steps itself: the plan has it switched
// on and the agent is new enough to know how. An older agent is looked after from the server instead.
func agentSelf(d Device, e Effective) bool {
	if !e.Settings.Self.Enabled || d.Hello == nil {
		return false
	}
	return !semverNewer(selfMinAgent, d.Hello.Version)
}

// patchWindow is the maintenance window that applies to a PC, and whether the server is the one to run it.
func (s *Server) patchWindow(d Device, e Effective) (PatchSettings, bool) {
	sf := e.Settings.Self
	if e.PlanID == "" || (e.Settings.Patch.UseGlobal && !(sf.Enabled && sf.Updates)) {
		return s.db.settings().Patch, true
	}
	if agentSelf(d, e) && sf.Updates {
		return e.Settings.Patch.PatchSettings, false // the agent installs updates itself
	}
	return e.Settings.Patch.PatchSettings, true
}

// wantsAutoFix reports whether failed configuration checks of this PC are repaired on their own, and by whom.
func wantsAutoFix(d Device, e Effective) (auto, byServer bool) {
	f := e.Settings.Fixes
	sf := e.Settings.Self
	auto = f.Auto || (sf.Enabled && sf.Fixes)
	return auto, auto && !(agentSelf(d, e) && sf.Fixes)
}

// ---- validation ----

func (st *PlanSettings) clean() string {
	p := &st.Patch
	if p.Days == nil {
		p.Days = []int{}
	}
	if p.StartHour < 0 || p.StartHour > 23 {
		return "the maintenance window must start at an hour from 0 to 23"
	}
	if p.Hours < 1 {
		p.Hours = 4
	}
	if msg := p.PatchSettings.clean(); msg != "" {
		return msg
	}
	if st.AV.From < 0 || st.AV.From > 23 || st.AV.To < 0 || st.AV.To > 23 {
		return "scan hours must be 0 to 23"
	}
	if st.AV.From == st.AV.To {
		return "the scan hours must not be the same hour"
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range st.Fixes.IDs {
		if !proto.KnownFix(id) {
			return "unknown fix " + id
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	st.Fixes.IDs = ids
	st.PC.SupportText = strings.TrimSpace(st.PC.SupportText)
	if len([]rune(st.PC.SupportText)) > 200 {
		return "the support contact can be 200 characters at most"
	}
	switch st.Self.Mode {
	case "":
		st.Self.Mode = selfLocalMode
	case selfLocalMode, selfConnMode:
	default:
		return "self management mode must be local or connected"
	}
	return st.Control.clean()
}

func cleanPlanText(name, desc string) (string, string, string) {
	name, desc = strings.TrimSpace(name), strings.TrimSpace(desc)
	switch {
	case name == "" || len([]rune(name)) > 60:
		return "", "", "give the plan a name of up to 60 characters"
	case len([]rune(desc)) > 240:
		return "", "", "the description can be 240 characters at most"
	}
	return name, desc, ""
}

// ---- applying a plan to PCs ----

// applyDevice makes a PC match its plan: it writes the modules, options and agent settings the plan decides into the
// PC's record, then tells the agent. Nothing is sent that did not change except the self-management rules, which are
// cheap and always re-sent so that switching the plan off reaches the PC too.
func (s *Server) applyDevice(id string) {
	var before, after Device
	err := s.st.update(func(d *data) error {
		dev := d.Devices[id]
		if dev == nil {
			return errors.New("no such device")
		}
		before = *dev
		if dev.PlanID != "" {
			e := s.effective(*dev)
			if !inList(dev.Override, secModules) {
				dev.Modules = append([]string(nil), e.Modules...)
				dev.Onboarded = true
			}
			set := e.Settings
			dev.Opts = DeviceOpts{FastStartupOff: set.PC.FastStartupOff, LinuxRealtime: set.AV.Realtime}
			pr := Profile{}
			if dev.Profile != nil {
				pr = *dev.Profile
			}
			pr.SupportText, pr.HideTray, pr.NoSupportBtn = set.PC.SupportText, set.PC.HideTray, set.PC.NoSupportBtn
			dev.Profile = &pr
		}
		after = *dev
		return nil
	})
	if err != nil {
		return
	}
	a := s.hub.online(id)
	if a != nil {
		a.setModules(after.effectiveModules())
		_ = a.send(s.configFrame(nil, after))
		_ = a.send(s.policyFrame(after))
		_ = a.send(s.controlFrame(after))
	}
	if after.PlanID != "" && (!sameStrings(before.Modules, after.Modules) || before.Opts != after.Opts) {
		s.kickAV(id, after.effectiveModules()) // installs what the modules need; remembered if the PC is offline
	}
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// policyFrame is what the agent is told about self management. A PC that is not on a self-managing plan gets a
// switched-off policy, which clears any earlier one.
func (s *Server) policyFrame(d Device) proto.Frame {
	e := s.effective(d)
	sf, p := e.Settings.Self, e.Settings.Patch
	pol := proto.SelfPolicy{Mode: sf.Mode, Modules: append([]string{}, e.Modules...), Days: []int{}}
	if sf.Enabled {
		pol.Enabled = true
		pol.Updates, pol.Reboot, pol.SecurityOnly = sf.Updates, p.AllowReboot, p.SecurityOnly
		pol.Days, pol.StartHour, pol.Hours = append([]int{}, p.Days...), p.StartHour, p.Hours
		pol.Fixes, pol.FixIDs = sf.Fixes, append([]string{}, e.Settings.Fixes.IDs...)
		pol.Threats, pol.Upkeep = sf.Threats, sf.Upkeep
	}
	b, _ := json.Marshal(pol)
	return proto.Frame{T: proto.TPolicy, Data: b}
}

// applyPlan re-applies a plan to every PC that is on it.
func (s *Server) applyPlan(planID string) {
	for _, d := range s.st.devices() {
		if d.PlanID == planID {
			s.applyDevice(d.ID)
		}
	}
}

// ---- API ----

type planView struct {
	*Plan
	PCs int `json:"pcs"`
}

func (s *Server) handlePlans(w http.ResponseWriter, r *http.Request, sess *session) {
	count := map[string]int{}
	for _, d := range s.st.devices() {
		if d.PlanID != "" {
			count[d.PlanID]++
		}
	}
	var out []planView
	s.db.view(func(d *dbData) {
		for _, p := range d.Plans {
			out = append(out, planView{Plan: p, PCs: count[p.ID]})
		}
	})
	order := map[string]int{}
	for i, p := range builtinPlans() {
		order[p.ID] = i
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Builtin != out[j].Builtin {
			return out[i].Builtin
		}
		if out[i].Builtin {
			return order[out[i].ID] < order[out[j].ID]
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	if out == nil {
		out = []planView{}
	}
	writeJSON(w, 200, map[string]any{"plans": out, "fixes": proto.AutoFixes()})
}

type planReq struct {
	Name     string       `json:"name"`
	Desc     string       `json:"desc"`
	Modules  []string     `json:"modules"`
	Settings PlanSettings `json:"settings"`
}

func (rq *planReq) check() string {
	var msg string
	if rq.Name, rq.Desc, msg = cleanPlanText(rq.Name, rq.Desc); msg != "" {
		return msg
	}
	rq.Modules = cleanModules(rq.Modules)
	if len(rq.Modules) == 0 {
		return "pick at least one module"
	}
	return rq.Settings.clean()
}

func (s *Server) handlePlanCreate(w http.ResponseWriter, r *http.Request, sess *session) {
	var req planReq
	if !readJSON(w, r, &req) {
		return
	}
	if msg := req.check(); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	p := &Plan{ID: "p-" + randHex(4), Name: req.Name, Desc: req.Desc, Modules: req.Modules, Settings: req.Settings}
	var dup bool
	s.db.update(func(d *dbData) {
		for _, x := range d.Plans {
			if strings.EqualFold(x.Name, p.Name) {
				dup = true
				return
			}
		}
		if len(d.Plans) >= 50 {
			dup = true
			return
		}
		d.Plans[p.ID] = p
	})
	if dup {
		writeErr(w, 409, "a plan with that name already exists (or there are 50 plans already)")
		return
	}
	s.record(r, "plan_created", "", p.Name)
	writeJSON(w, 200, p)
}

func (s *Server) handlePlanUpdate(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	if p := s.plan(id); p != nil && p.Builtin {
		writeErr(w, 403, "the default plans cannot be changed: customise a copy instead")
		return
	}
	var req planReq
	if !readJSON(w, r, &req) {
		return
	}
	if msg := req.check(); msg != "" {
		writeErr(w, 400, msg)
		return
	}
	var found, dup, locked bool
	var out Plan
	s.db.update(func(d *dbData) {
		p := d.Plans[id]
		if p == nil {
			return
		}
		found = true
		if p.Builtin {
			locked = true
			return
		}
		for _, x := range d.Plans {
			if x.ID != id && strings.EqualFold(x.Name, req.Name) {
				dup = true
				return
			}
		}
		p.Name, p.Desc, p.Modules, p.Settings = req.Name, req.Desc, req.Modules, req.Settings
		out = *p
	})
	switch {
	case !found:
		writeErr(w, 404, "no such plan")
		return
	case locked:
		writeErr(w, 403, "the default plans cannot be changed: customise a copy instead")
		return
	case dup:
		writeErr(w, 409, "a plan with that name already exists")
		return
	}
	go s.applyPlan(id)
	s.record(r, "plan_changed", "", out.Name)
	writeJSON(w, 200, out)
}

func (s *Server) handlePlanDelete(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	for _, d := range s.st.devices() {
		if d.PlanID == id {
			writeErr(w, 409, "PCs are still on this plan: move them to another plan first")
			return
		}
	}
	var name string
	var builtin, found bool
	s.db.update(func(d *dbData) {
		p := d.Plans[id]
		if p == nil {
			return
		}
		found, builtin, name = true, p.Builtin, p.Name
		if !p.Builtin {
			delete(d.Plans, id)
		}
	})
	switch {
	case !found:
		writeErr(w, 404, "no such plan")
	case builtin:
		writeErr(w, 400, "the default plans cannot be deleted")
	default:
		s.record(r, "plan_deleted", "", name)
		writeJSON(w, 200, map[string]bool{"ok": true})
	}
}

// handleDevicePlan puts a PC on a plan, with the sections it sets for itself.
func (s *Server) handleDevicePlan(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		PlanID   string        `json:"planId"`
		Override []string      `json:"override"`
		Own      *PlanSettings `json:"own"`
		Modules  []string      `json:"modules"` // the PC's own modules, used only when "modules" is overridden
	}
	if !readJSON(w, r, &req) {
		return
	}
	if s.plan(req.PlanID) == nil {
		writeErr(w, 400, "choose a plan")
		return
	}
	var over []string
	seen := map[string]bool{}
	for _, sec := range req.Override {
		if !inList(allSections, sec) {
			writeErr(w, 400, "unknown section "+sec)
			return
		}
		if !seen[sec] {
			seen[sec] = true
			over = append(over, sec)
		}
	}
	var own *PlanSettings
	if len(over) > 1 || (len(over) == 1 && !seen[secModules]) { // sections other than the modules need settings of the PC's own
		if req.Own == nil {
			writeErr(w, 400, "settings for this PC are missing")
			return
		}
		cp := *req.Own
		if msg := cp.clean(); msg != "" {
			writeErr(w, 400, msg)
			return
		}
		own = &cp
	}
	mods := cleanModules(req.Modules)
	if seen[secModules] && len(mods) == 0 {
		writeErr(w, 400, "pick at least one module for this PC")
		return
	}
	err := s.st.update(func(d *data) error {
		dev := d.Devices[id]
		if dev == nil {
			return errors.New("no such device")
		}
		dev.PlanID, dev.Override, dev.Own = req.PlanID, over, own
		if seen[secModules] {
			dev.Modules = mods
		}
		dev.Onboarded, dev.Approved = true, true
		return nil
	})
	if err != nil {
		writeErr(w, 404, err.Error())
		return
	}
	s.applyDevice(id)
	s.record(r, "device_plan", id, req.PlanID+" override="+strings.Join(over, "+"))
	dev, _ := s.st.device(id)
	writeJSON(w, 200, s.devicePlanView(dev))
}

type devicePlanView struct {
	Effective
	Override  []string      `json:"override"`
	Own       *PlanSettings `json:"own,omitempty"`
	AgentSelf bool          `json:"agentSelf"` // the agent on this PC runs the self-management steps
	Log       []SelfRec     `json:"log"`
}

func (s *Server) devicePlanView(d Device) devicePlanView {
	e := s.effective(d)
	v := devicePlanView{Effective: e, Override: d.Override, Own: d.Own, AgentSelf: agentSelf(d, e), Log: []SelfRec{}}
	if v.Override == nil {
		v.Override = []string{}
	}
	s.db.view(func(x *dbData) { v.Log = append(v.Log, x.SelfLog[d.ID]...) })
	return v
}

func (s *Server) handleDevicePlanGet(w http.ResponseWriter, r *http.Request, sess *session) {
	d, ok := s.st.device(r.PathValue("id"))
	if !ok {
		writeErr(w, 404, "no such device")
		return
	}
	writeJSON(w, 200, s.devicePlanView(d))
}

// ---- what self management reports ----

// storeSelf keeps what the agent's self management did: in the PC's history and in the activity log. A strong
// threat response also notifies the administrator.
func (s *Server) storeSelf(id string, raw json.RawMessage) {
	var evs []proto.SelfEvent
	if json.Unmarshal(raw, &evs) != nil {
		return
	}
	if len(evs) > 50 {
		evs = evs[:50]
	}
	d, _ := s.st.device(id)
	for _, e := range evs {
		switch e.Kind {
		case "updates", "fixes", "threats", "upkeep", "usb", "apps":
		default:
			continue
		}
		at := time.Unix(e.At, 0).UTC()
		if e.At <= 0 || at.After(time.Now().Add(5*time.Minute)) {
			at = time.Now().UTC()
		}
		detail := clip(printable(e.Detail), 500)
		rec := SelfRec{At: at, Kind: e.Kind, OK: e.OK, Detail: detail}
		if e.Kind == "usb" && proto.ValidDriveID(e.Drive) {
			rec.Drive, rec.Name = e.Drive, clip(printable(e.Name), 80)
		}
		s.db.update(func(x *dbData) {
			if x.SelfLog == nil {
				x.SelfLog = map[string][]SelfRec{}
			}
			l := append(x.SelfLog[id], rec)
			if len(l) > maxSelfLog {
				l = l[len(l)-maxSelfLog:]
			}
			x.SelfLog[id] = l
		})
		s.audit.add(AuditEntry{Time: at, IP: "agent", Action: "self_" + e.Kind, Device: id, Detail: detail})
		if e.Kind == "threats" && strings.HasPrefix(detail, "Isolated") {
			s.notify(fmt.Sprintf("%s was cut off from the network by self management. %s", d.Name, detail))
		}
	}
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
}

// ---- automatic fixes ----

const autoFixEvery = 24 * time.Hour // a fix that did not hold is tried again after a day, not every few minutes

// autoFix repairs failed configuration checks on PCs whose plan asks for it (and whose agent is not doing so itself).
// Only the fixed one-click repairs ever run, and only the ones the plan allows.
func (s *Server) autoFix() {
	online := s.hub.onlineIDs()
	for _, d := range s.st.devices() {
		if !d.Approved || online[d.ID] == nil || !d.has("rmm") || d.Hello == nil {
			continue
		}
		e := s.effective(d)
		if _, byServer := wantsAutoFix(d, e); !byServer {
			continue
		}
		v, ok := s.scanView(d.ID)
		if !ok {
			continue
		}
		applied := 0
		for _, f := range v.Findings {
			id := strings.TrimPrefix(f.Key, "cfg:")
			if f.Kind != "config" || id == f.Key || f.Accepted || !proto.AutoFixOn(d.Hello.OS, id) {
				continue
			}
			if len(e.Settings.Fixes.IDs) > 0 && !inList(e.Settings.Fixes.IDs, id) {
				continue
			}
			key := d.ID + "|" + id
			var last time.Time
			s.db.view(func(x *dbData) { last = x.AutoTry[key] })
			if time.Since(last) < autoFixEvery {
				continue
			}
			s.db.update(func(x *dbData) {
				if x.AutoTry == nil {
					x.AutoTry = map[string]time.Time{}
				}
				x.AutoTry[key] = time.Now()
			})
			args, _ := json.Marshal(map[string]string{"id": id})
			_, err := s.callCmd(d.ID, "fix.apply", args, "auto-fix")
			detail := d.Name + ": " + f.Title
			if err != nil {
				detail += " could not be fixed: " + plainError(err.Error())
			}
			s.audit.add(AuditEntry{IP: "server", Action: "auto_fix", Device: d.ID, Detail: detail})
			if applied++; applied >= 3 {
				break // a few at a time, so one PC never gets a burst of changes
			}
		}
		if applied > 0 {
			_ = s.startScan(d.ID, "auto-fix") // see whether the fixes held
		}
	}
}
