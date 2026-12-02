package server

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAgentSettingsPerPC(t *testing.T) {
	s := newTestServer(t)
	_ = s.st.update(func(d *data) error {
		d.Devices["d1"] = &Device{ID: "d1", Name: "Front desk", Approved: true, CreatedAt: time.Now(), Profile: &Profile{Group: "Reception", Org: "Old"}}
		return nil
	})
	call := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/devices/d1/agent-settings", strings.NewReader(body))
		r.SetPathValue("id", "d1")
		w := httptest.NewRecorder()
		s.handleAgentSettings(w, r, &session{User: "admin", Role: "admin"})
		return w
	}
	if w := call(`{"supportText":"it@acme.test","hideTray":true}`); w.Code != 200 {
		t.Fatalf("save failed: %d %s", w.Code, w.Body.String())
	}
	var p *Profile
	_ = s.st.update(func(d *data) error { p = d.Devices["d1"].Profile; return nil })
	if p == nil || p.SupportText != "it@acme.test" || !p.HideTray || p.Group != "Reception" {
		t.Fatalf("settings not saved, or the installer's group was lost: %+v", p)
	}
	if w := call(`{"supportText":"` + strings.Repeat("x", 300) + `"}`); w.Code != 400 {
		t.Fatalf("over-long support text accepted: %d", w.Code)
	}
	if w := call(`{}`); w.Code != 200 {
		t.Fatal("clearing failed")
	}
	_ = s.st.update(func(d *data) error { p = d.Devices["d1"].Profile; return nil })
	if p == nil || p.Group != "Reception" || p.SupportText != "" {
		t.Fatalf("clearing should keep the group and drop the branding: %+v", p)
	}
}

func TestAgentIgnoresOldPortalNameAndLogo(t *testing.T) {
	s := newTestServer(t)
	// A name and logo saved by an earlier version are no longer sent to the PCs.
	s.db.update(func(d *dbData) { d.Settings.Brand = Brand{Name: "Old name", Logo: logoPrefix + "iVBORw0KGgo="} })
	f := s.configFrame(httptest.NewRequest("GET", "/", nil), Device{})
	if strings.Contains(string(f.Data), "Old name") || strings.Contains(string(f.Data), "iVBORw0KGgo=") {
		t.Fatalf("the console no longer has its own name or logo: %s", f.Data)
	}
}

func TestAgentInheritsConsoleBranding(t *testing.T) {
	s := newTestServer(t)
	s.db.update(func(d *dbData) { d.Settings.Brand = Brand{Accent: "#2563c9", AccentKey: "blue"} })
	r := httptest.NewRequest("GET", "/", nil)
	// A PC whose old profile carries its own look still gets the console's.
	f := s.configFrame(r, Device{ID: "d1", Profile: &Profile{Org: "Other", Accent: "#c42b2b", SupportText: "desk 4"}})
	var cfg struct{ Org, Accent, SupportText string }
	_ = json.Unmarshal(f.Data, &cfg)
	if cfg.Org != "" || cfg.Accent != "#2563c9" || cfg.SupportText != "desk 4" {
		t.Fatalf("agent should wear the console's colour only: %+v", cfg)
	}
}
