package server

import (
	"helm/internal/proto"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAppCatalogueIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	cats := map[string]bool{}
	for _, a := range appCatalogue {
		if seen[a.ID] {
			t.Errorf("duplicate id %s", a.ID)
		}
		seen[a.ID] = true
		cats[a.Cat] = true
		if a.Name == "" || a.Desc == "" || a.Cat == "" {
			t.Errorf("%s: missing text", a.ID)
		}
		if a.Winget == "" && a.Brew == "" {
			t.Errorf("%s: no package at all", a.ID)
		}
		if a.Winget != "" && !reCatWinget.MatchString(a.Winget) {
			t.Errorf("%s: bad winget id %q", a.ID, a.Winget)
		}
		if a.Brew != "" && !reCatBrew.MatchString(a.Brew) {
			t.Errorf("%s: bad brew id %q", a.ID, a.Brew)
		}
		if !reLogoHost.MatchString(a.Logo) {
			t.Errorf("%s: bad logo host %q", a.ID, a.Logo)
		}
	}
	if len(appCatalogue) < 50 || len(cats) < 8 {
		t.Errorf("catalogue looks thin: %d apps, %d categories", len(appCatalogue), len(cats))
	}
}

func TestAppPushValidationAndSchedule(t *testing.T) {
	s := newTestServer(t)
	_ = s.st.update(func(d *data) error {
		d.Devices["d1"] = &Device{ID: "d1", Name: "Desk", Approved: true, CreatedAt: time.Now()}
		return nil
	})
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/apps/push", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.handleAppPush(w, r, &session{User: "admin", Role: "admin"})
		return w
	}
	good := `{"name":"Chrome","winget":"Google.Chrome","brew":"cask:google-chrome"}`
	for _, c := range []struct{ name, body string }{
		{"no apps", `{"items":[],"action":"install","target":{"all":true}}`},
		{"bad action", `{"items":[` + good + `],"action":"explode","target":{"all":true}}`},
		{"no target", `{"items":[` + good + `],"action":"install","target":{}}`},
		{"injection in id", `{"items":[{"name":"x","winget":"a; rm -rf /"}],"action":"install","target":{"all":true}}`},
		{"dotdot brew", `{"items":[{"name":"x","brew":"a/../b"}],"action":"install","target":{"all":true}}`},
		{"past time", `{"items":[` + good + `],"action":"install","target":{"all":true},"at":"2001-01-01T00:00:00Z"}`},
	} {
		if w := post(c.body); w.Code != 400 {
			t.Errorf("%s: want 400, got %d %s", c.name, w.Code, w.Body.String())
		}
	}
	at := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	if w := post(`{"items":[` + good + `],"action":"install","target":{"all":true},"at":"` + at + `"}`); w.Code != 200 {
		t.Fatalf("scheduling failed: %d %s", w.Code, w.Body.String())
	}
	var n int
	var id string
	s.db.view(func(d *dbData) {
		n = len(d.AppJobs)
		if n > 0 {
			id = d.AppJobs[0].ID
		}
	})
	if n != 1 {
		t.Fatalf("want one waiting job, have %d", n)
	}
	s.runDueAppJobs() // not due yet: must stay
	s.db.view(func(d *dbData) { n = len(d.AppJobs) })
	if n != 1 {
		t.Fatal("a job that is not due must not run")
	}
	r := httptest.NewRequest("DELETE", "/api/apps/jobs/"+id, nil)
	r.SetPathValue("id", id)
	w := httptest.NewRecorder()
	s.handleAppJobCancel(w, r, &session{User: "admin", Role: "admin"})
	s.db.view(func(d *dbData) { n = len(d.AppJobs) })
	if w.Code != 200 || n != 0 {
		t.Fatalf("cancel failed: %d, %d left", w.Code, n)
	}
}

func TestStartAppsRoutesByOS(t *testing.T) {
	s := newTestServer(t)
	_ = s.st.update(func(d *data) error {
		d.Devices["w"] = &Device{ID: "w", Name: "WinPC", Approved: true, CreatedAt: time.Now()}
		d.Devices["m"] = &Device{ID: "m", Name: "MacBook", Approved: true, CreatedAt: time.Now(), Hello: &proto.Hello{OS: "darwin"}}
		d.Devices["l"] = &Device{ID: "l", Name: "Box", Approved: true, CreatedAt: time.Now(), Hello: &proto.Hello{OS: "linux"}}
		return nil
	})
	runs, left := s.startApps([]appItem{
		{Name: "Chrome", Winget: "Google.Chrome", Brew: "cask:google-chrome"},
		{Name: "7-Zip", Winget: "7zip.7zip"},
	}, "install", Target{All: true}, "admin")
	// Chrome: one run for the PC and one for the Mac (different ids); 7-Zip: PC only.
	if len(runs) != 3 {
		t.Fatalf("want 3 runs, got %d", len(runs))
	}
	joined := strings.Join(left, "|")
	if !strings.Contains(joined, "Linux") || !strings.Contains(joined, "7-Zip has no Mac package") {
		t.Fatalf("skipped machines not reported: %v", left)
	}
}

func TestSoftwareRemoveValidationAndRun(t *testing.T) {
	s := newTestServer(t)
	_ = s.st.update(func(d *data) error {
		d.Devices["d1"] = &Device{ID: "d1", Name: "Desk", Approved: true, CreatedAt: time.Now(), Hello: &proto.Hello{OS: "windows"}}
		d.Devices["m1"] = &Device{ID: "m1", Name: "Mac", Approved: true, CreatedAt: time.Now(), Hello: &proto.Hello{OS: "darwin"}}
		return nil
	})
	post := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/software/remove", strings.NewReader(body))
		w := httptest.NewRecorder()
		s.handleSoftwareRemove(w, r, &session{User: "admin", Role: "admin"})
		return w
	}
	for _, c := range []struct{ name, body string }{
		{"no name", `{"name":" ","devices":["d1"]}`},
		{"no devices", `{"name":"7-Zip","devices":[]}`},
		{"only a mac", `{"name":"7-Zip","devices":["m1"]}`},
		{"unknown pc", `{"name":"7-Zip","devices":["nope"]}`},
	} {
		if w := post(c.body); w.Code != 400 {
			t.Errorf("%s: want 400, got %d %s", c.name, w.Code, w.Body.String())
		}
	}
	w := post(`{"name":"7-Zip 23.01 (x64)","version":"23.01","devices":["d1","m1"]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"runs":["`) || !strings.Contains(w.Body.String(), "Mac") {
		t.Fatalf("remove from a Windows PC and a Mac: %d %s", w.Code, w.Body.String())
	}
}
