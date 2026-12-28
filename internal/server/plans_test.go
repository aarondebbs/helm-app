package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

func addPC(s *Server, id, version string) {
	_ = s.st.update(func(d *data) error {
		d.Devices[id] = &Device{ID: id, Name: id, Approved: true, Onboarded: true, Modules: []string{"rmm"}, CreatedAt: time.Now(),
			Hello: &proto.Hello{OS: "windows", Version: version}}
		return nil
	})
}

func TestDefaultPlansAreLocked(t *testing.T) {
	s := newTestServer(t)
	body := `{"name":"Changed","modules":["rmm"],"settings":{}}`
	if w := send(s, s.handlePlanUpdate, "PUT", "rmm", body); w.Code != 403 {
		t.Fatalf("editing a default plan: %d, want 403", w.Code)
	}
	if w := send(s, s.handlePlanDelete, "DELETE", "rmm", ""); w.Code != 400 {
		t.Fatalf("deleting a default plan: %d, want 400", w.Code)
	}
}

func TestBuiltinPlansSeeded(t *testing.T) {
	s := newTestServer(t)
	for _, id := range []string{"rmm", "rmm-av", "av-edr", "everything", selfPlanID} {
		if s.plan(id) == nil {
			t.Fatalf("built-in plan %q missing", id)
		}
	}
	p := s.plan(selfPlanID)
	if !p.Settings.Self.Enabled || len(p.Modules) != 3 || !p.Settings.Patch.Enabled || !p.Settings.Patch.AllowReboot {
		t.Fatalf("Self management plan is wrong: %+v", p)
	}
	// Seeding again must not overwrite edits.
	s.db.update(func(d *dbData) { d.Plans[selfPlanID].Name = "Mine" })
	s.ensurePlans()
	if s.plan(selfPlanID).Name != "Mine" {
		t.Fatal("ensurePlans overwrote an edited plan")
	}
}

func TestEffectiveSettingsAndOverrides(t *testing.T) {
	s := newTestServer(t)
	addPC(s, "a", "1.5.0")
	d, _ := s.st.device("a")
	if e := s.effective(d); e.PlanID != "" || e.Settings.Self.Enabled || !e.Settings.Patch.UseGlobal {
		t.Fatalf("a PC without a plan must keep the old behaviour: %+v", e)
	}
	d.PlanID = "everything"
	if e := s.effective(d); len(e.Modules) != 3 || e.PlanName != "Everything" {
		t.Fatalf("plan modules not used: %+v", e)
	}
	own := defaultPlanSettings()
	own.AV.QuickDaily = false
	own.PC.SupportText = "ext 12"
	d.Override, d.Own = []string{secAV, secPC}, &own
	e := s.effective(d)
	if e.Settings.AV.QuickDaily || e.Settings.PC.SupportText != "ext 12" {
		t.Fatalf("overridden sections not taken from the PC: %+v", e.Settings)
	}
	if !e.Settings.Patch.UseGlobal || e.Settings.Fixes.Auto {
		t.Fatalf("sections that are not overridden must come from the plan: %+v", e.Settings)
	}
	d.Override = []string{secModules}
	d.Modules = []string{"av"}
	if e := s.effective(d); len(e.Modules) != 1 || e.Modules[0] != "av" {
		t.Fatalf("module override ignored: %+v", e.Modules)
	}
}

func TestPatchWindowRouting(t *testing.T) {
	s := newTestServer(t)
	s.db.update(func(d *dbData) {
		d.Settings.Patch = PatchSettings{Enabled: true, Days: []int{1}, StartHour: 5, Hours: 2}
	})
	addPC(s, "a", "1.5.0")
	d, _ := s.st.device("a")
	if w, byServer := s.patchWindow(d, s.effective(d)); !byServer || w.StartHour != 5 {
		t.Fatalf("no plan: the server-wide window should apply, got %+v %v", w, byServer)
	}
	d.PlanID = "everything"
	if w, byServer := s.patchWindow(d, s.effective(d)); !byServer || w.StartHour != 5 {
		t.Fatalf("a plan that follows the server-wide window: got %+v %v", w, byServer)
	}
	d.PlanID = selfPlanID
	w, byServer := s.patchWindow(d, s.effective(d))
	if byServer || w.StartHour != 2 || !w.AllowReboot {
		t.Fatalf("a current agent on Self management installs updates itself: got %+v %v", w, byServer)
	}
	d.Hello.Version = "1.4.0"
	if _, byServer := s.patchWindow(d, s.effective(d)); !byServer {
		t.Fatal("an agent too old for self management must be patched by the server")
	}
}

func TestAutoFixOwner(t *testing.T) {
	s := newTestServer(t)
	addPC(s, "a", "1.5.0")
	d, _ := s.st.device("a")
	d.PlanID = "everything"
	if auto, _ := wantsAutoFix(d, s.effective(d)); auto {
		t.Fatal("automatic fixes must be off unless the plan asks")
	}
	d.PlanID = selfPlanID
	if auto, byServer := wantsAutoFix(d, s.effective(d)); !auto || byServer {
		t.Fatalf("a current agent fixes by itself: %v %v", auto, byServer)
	}
	d.Hello.Version = "1.4.9"
	if auto, byServer := wantsAutoFix(d, s.effective(d)); !auto || !byServer {
		t.Fatalf("an old agent is fixed from the server: %v %v", auto, byServer)
	}
}

func TestPolicyFrame(t *testing.T) {
	s := newTestServer(t)
	addPC(s, "a", "1.5.0")
	d, _ := s.st.device("a")
	var pol proto.SelfPolicy
	_ = json.Unmarshal(s.policyFrame(d).Data, &pol)
	if pol.Enabled {
		t.Fatalf("a PC without self management must get a switched-off policy: %+v", pol)
	}
	d.PlanID = selfPlanID
	_ = json.Unmarshal(s.policyFrame(d).Data, &pol)
	if !pol.Enabled || !pol.Updates || !pol.Reboot || !pol.Fixes || !pol.Threats || !pol.Upkeep || pol.Mode != "local" || len(pol.Modules) != 3 || len(pol.Days) != 7 || pol.StartHour != 2 {
		t.Fatalf("Self management policy wrong: %+v", pol)
	}
}

func send(s *Server, h func(http.ResponseWriter, *http.Request, *session), method, id, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/x", strings.NewReader(body))
	r.SetPathValue("id", id)
	w := httptest.NewRecorder()
	h(w, r, &session{User: "admin", Role: "admin"})
	return w
}

func TestPlanAPI(t *testing.T) {
	s := newTestServer(t)
	good := `{"name":"Reception","desc":"front desk PCs","modules":["rmm","av"],"settings":{"patch":{"useGlobal":false,"enabled":true,"days":[2],"startHour":22,"hours":3,"allowReboot":true},"av":{"quickDaily":true,"fullWeekly":false,"from":23,"to":4},"fixes":{"auto":true,"ids":["firewall"]},"pc":{"supportText":"ext 12"},"self":{"enabled":false,"mode":"local"}}}`
	w := send(s, s.handlePlanCreate, "POST", "", good)
	if w.Code != 200 {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	var p Plan
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	if p.ID == "" || p.Builtin || len(p.Modules) != 2 {
		t.Fatalf("created plan wrong: %+v", p)
	}
	for name, body := range map[string]string{
		"same name":    good,
		"no modules":   `{"name":"X","modules":[],"settings":{}}`,
		"bad fix":      `{"name":"Y","modules":["rmm"],"settings":{"fixes":{"ids":["rm -rf"]}}}`,
		"bad hour":     `{"name":"Z","modules":["rmm"],"settings":{"patch":{"startHour":30,"hours":2}}}`,
		"bad mode":     `{"name":"M","modules":["rmm"],"settings":{"self":{"mode":"sometimes"}}}`,
		"same hours":   `{"name":"H","modules":["rmm"],"settings":{"av":{"from":3,"to":3}}}`,
		"enabled days": `{"name":"D","modules":["rmm"],"settings":{"patch":{"enabled":true,"days":[],"startHour":1,"hours":2}}}`,
	} {
		if w := send(s, s.handlePlanCreate, "POST", "", body); w.Code == 200 {
			t.Errorf("%s: should have been refused", name)
		}
	}

	// A PC on the plan takes its modules and options; editing the plan reaches it.
	addPC(s, "pc1", "1.5.0")
	if w := send(s, s.handleDevicePlan, "POST", "pc1", `{"planId":"`+p.ID+`"}`); w.Code != 200 {
		t.Fatalf("assign: %d %s", w.Code, w.Body.String())
	}
	d, _ := s.st.device("pc1")
	if len(d.Modules) != 2 || d.Modules[1] != "av" || d.Profile == nil || d.Profile.SupportText != "ext 12" {
		t.Fatalf("plan not applied to the PC: %+v %+v", d.Modules, d.Profile)
	}
	upd := strings.Replace(good, `"modules":["rmm","av"]`, `"modules":["rmm","av","edr"]`, 1)
	upd = strings.Replace(upd, `"ext 12"`, `"ext 99"`, 1)
	if w := send(s, s.handlePlanUpdate, "PUT", p.ID, upd); w.Code != 200 {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	s.applyPlan(p.ID) // the handler does this in the background
	d, _ = s.st.device("pc1")
	if len(d.Modules) != 3 || d.Profile.SupportText != "ext 99" {
		t.Fatalf("plan edit did not reach the PC: %+v %+v", d.Modules, d.Profile)
	}

	// A PC that overrides a section keeps its own setting when the plan changes.
	over := `{"planId":"` + p.ID + `","override":["pc","modules"],"modules":["rmm"],"own":{"pc":{"supportText":"just me"},"self":{"mode":"local"},"av":{"from":1,"to":6},"patch":{"hours":4}}}`
	if w := send(s, s.handleDevicePlan, "POST", "pc1", over); w.Code != 200 {
		t.Fatalf("override: %d %s", w.Code, w.Body.String())
	}
	s.applyPlan(p.ID)
	d, _ = s.st.device("pc1")
	if len(d.Modules) != 1 || d.Profile.SupportText != "just me" {
		t.Fatalf("override lost: %+v %+v", d.Modules, d.Profile)
	}
	if w := send(s, s.handleDevicePlan, "POST", "pc1", `{"planId":"`+p.ID+`","override":["nonsense"]}`); w.Code != 400 {
		t.Fatalf("unknown section accepted: %d", w.Code)
	}
	if w := send(s, s.handleDevicePlan, "POST", "pc1", `{"planId":"missing"}`); w.Code != 400 {
		t.Fatalf("unknown plan accepted: %d", w.Code)
	}

	// Plans in use or built in cannot be deleted.
	if w := send(s, s.handlePlanDelete, "DELETE", p.ID, ""); w.Code != 409 {
		t.Fatalf("a plan in use was deleted: %d", w.Code)
	}
	if w := send(s, s.handlePlanDelete, "DELETE", selfPlanID, ""); w.Code != 400 {
		t.Fatalf("a built-in plan was deleted: %d", w.Code)
	}
	_ = send(s, s.handleDevicePlan, "POST", "pc1", `{"planId":"rmm"}`)
	if w := send(s, s.handlePlanDelete, "DELETE", p.ID, ""); w.Code != 200 {
		t.Fatalf("unused plan not deleted: %d", w.Code)
	}
}

func TestSelfReportsStored(t *testing.T) {
	s := newTestServer(t)
	addPC(s, "pc1", "1.5.0")
	evs := []proto.SelfEvent{
		{At: time.Now().Unix(), Kind: "updates", OK: true, Detail: "Installed 3 update(s)."},
		{At: time.Now().Unix(), Kind: "bogus", OK: true, Detail: "ignored"},
		{At: 0, Kind: "fixes", OK: false, Detail: "bad\x00 text"},
	}
	raw, _ := json.Marshal(evs)
	s.storeSelf("pc1", raw)
	d, _ := s.st.device("pc1")
	v := s.devicePlanView(d)
	if len(v.Log) != 2 || v.Log[0].Kind != "updates" || strings.ContainsRune(v.Log[1].Detail, 0) {
		t.Fatalf("log wrong: %+v", v.Log)
	}
	for i := 0; i < 150; i++ {
		s.storeSelf("pc1", raw)
	}
	if v := s.devicePlanView(d); len(v.Log) != maxSelfLog {
		t.Fatalf("log not capped: %d", len(v.Log))
	}
}

func TestScanQuietHours(t *testing.T) {
	night := PlanAV{From: 22, To: 4}
	for h, want := range map[int]bool{21: false, 22: true, 23: true, 0: true, 3: true, 4: false, 12: false} {
		if night.quiet(h) != want {
			t.Errorf("overnight window at %d: want %v", h, want)
		}
	}
	day := PlanAV{From: 1, To: 6}
	if !day.quiet(1) || day.quiet(6) || day.quiet(0) {
		t.Fatal("daytime window wrong")
	}
}

func TestProtoFixCatalog(t *testing.T) {
	if !proto.FixOn("windows", "firewall") || proto.FixOn("linux", "firewall") || proto.FixOn("windows", "nope") {
		t.Fatal("FixOn wrong")
	}
}

// Servers set up with an earlier version keep the built-in plans they have; their names follow the current wording.
func TestBuiltinPlanNamesFollow(t *testing.T) {
	s := newTestServer(t)
	s.db.update(func(d *dbData) {
		d.Plans["av-edr"].Name = "Antivirus + EDR"
		d.Plans["mine"] = &Plan{ID: "mine", Name: "Antivirus + EDR"}
	})
	s.ensurePlans()
	if got := s.plan("av-edr").Name; got != "Antivirus + Threat detection" {
		t.Fatalf("built-in plan is called %q", got)
	}
	if got := s.plan("mine").Name; got != "Antivirus + EDR" {
		t.Fatalf("own plan was renamed to %q", got)
	}
}
