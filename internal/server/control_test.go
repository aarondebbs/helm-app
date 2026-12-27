package server

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"helm/internal/proto"
)

func controlOf(t *testing.T, s *Server, id string) proto.ControlPolicy {
	t.Helper()
	d, ok := s.st.device(id)
	if !ok {
		t.Fatal("no device")
	}
	var p proto.ControlPolicy
	if err := json.Unmarshal(s.controlFrame(d).Data, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestControlPlan(t *testing.T) {
	s := newTestServer(t)
	addPC(s, "pc1", "2.2.0")
	addPC(s, "pc2", "2.2.0")
	if p := controlOf(t, s, "pc1"); p.USB != proto.USBAllow || len(p.Apps) != 0 {
		t.Fatalf("off unless a plan says so: %+v", p)
	}
	for _, bad := range []string{`{"usb":"sometimes"}`, `{"apps":["explorer.exe"]}`, `{"apps":["C:\\x\\steam.exe"]}`, `{"apps":["helm-agent"]}`, `{"apps":["*"]}`} {
		if w := send(s, s.handlePlanCreate, "POST", "", `{"name":"Bad","modules":["rmm"],"settings":{"av":{"from":1,"to":6},"control":`+bad+`}}`); w.Code != 400 {
			t.Errorf("%s: %d", bad, w.Code)
		}
	}
	w := send(s, s.handlePlanCreate, "POST", "", `{"name":"Office","modules":["av"],"settings":{"av":{"from":1,"to":6},"pc":{"supportText":"ext 12"},"control":{"usb":"block","apps":["Steam","steam.exe"," uTorrent.exe "]}}}`)
	var pl Plan
	if _ = json.Unmarshal(w.Body.Bytes(), &pl); w.Code != 200 || len(pl.Settings.Control.Apps) != 2 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for _, id := range []string{"pc1", "pc2"} {
		if w := send(s, s.handleDevicePlan, "POST", id, `{"planId":"`+pl.ID+`"}`); w.Code != 200 {
			t.Fatal(w.Body)
		}
	}
	if p := controlOf(t, s, "pc1"); p.USB != proto.USBBlock || len(p.Apps) != 2 || p.Contact != "ext 12" || p.Unlock != 0 {
		t.Fatalf("%+v", p)
	}

	// Exceptions: one PC, every PC, and a timed unlock.
	if w := send(s, s.handleDriveApprove, "POST", "pc1", `{"id":"nonsense"}`); w.Code != 400 {
		t.Fatal(w.Code)
	}
	ok := `{"id":"0781:5581:AA","name":"SanDisk"`
	send(s, s.handleDriveApprove, "POST", "pc1", ok+`}`)
	if len(controlOf(t, s, "pc1").Drives) != 1 || len(controlOf(t, s, "pc2").Drives) != 0 {
		t.Fatal("approved for one PC only")
	}
	send(s, s.handleDriveApprove, "POST", "pc1", ok+`,"everywhere":true}`)
	if len(controlOf(t, s, "pc1").Drives) != 1 || len(controlOf(t, s, "pc2").Drives) != 1 {
		t.Fatal("approved for every PC, listed once")
	}
	r := httptest.NewRequest("DELETE", "/x?drive=0781:5581:AA", nil)
	r.SetPathValue("id", "pc2")
	rec := httptest.NewRecorder()
	s.handleDriveRevoke(rec, r, &session{User: "admin", Role: "admin"})
	if rec.Code != 200 || len(controlOf(t, s, "pc1").Drives) != 0 {
		t.Fatal("revoke", rec.Body)
	}
	if w := send(s, s.handleUSBUnlock, "POST", "pc1", `{"hours":100}`); w.Code != 400 {
		t.Fatal(w.Code)
	}
	send(s, s.handleUSBUnlock, "POST", "pc1", `{"hours":1}`)
	if u := controlOf(t, s, "pc1").Unlock; u < time.Now().Add(59*time.Minute).Unix() || controlOf(t, s, "pc2").Unlock != 0 {
		t.Fatal("unlock", u)
	}
	send(s, s.handleUSBUnlock, "POST", "pc1", `{"hours":0}`)
	if controlOf(t, s, "pc1").Unlock != 0 {
		t.Fatal("locked again")
	}

	// This PC only.
	if w := send(s, s.handleDevicePlan, "POST", "pc2", `{"planId":"`+pl.ID+`","override":["control"],"own":{"av":{"from":1,"to":6},"control":{"usb":"read"}}}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if p := controlOf(t, s, "pc2"); p.USB != proto.USBRead || len(p.Apps) != 0 {
		t.Fatalf("%+v", p)
	}

	raw, _ := json.Marshal([]proto.SelfEvent{{At: time.Now().Unix(), Kind: "usb", OK: true, Detail: "Blocked", Drive: "0781:5581:AA", Name: "SanDisk"}, {At: time.Now().Unix(), Kind: "usb", Drive: "<script>", Name: "x"}})
	s.storeSelf("pc1", raw)
	d, _ := s.st.device("pc1")
	if l := s.devicePlanView(d).Log; len(l) != 2 || l[0].Drive == "" || l[1].Drive != "" {
		t.Fatalf("%+v", l)
	}
	s.db.update(func(x *dbData) { forgetControl(x, "pc1") })
}
