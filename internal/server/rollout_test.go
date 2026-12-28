package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

func publishAgent(t *testing.T, s *Server, version string) {
	t.Helper()
	f := relFile{Kind: "agent", OS: "windows", Arch: "amd64", SHA256: "aa", Sig: "bb"}
	if err := s.installAgentRelease(version, f, "windows-amd64", []byte("MZ-"+version)); err != nil {
		t.Fatal(err)
	}
}

func setPC(s *Server, id, version string, change func(h *proto.Hello)) {
	s.st.touch(func(d *data) {
		h := &proto.Hello{OS: "windows", Arch: "amd64", Version: version}
		if change != nil {
			change(h)
		}
		if d.Devices[id] == nil {
			d.Devices[id] = &Device{ID: id, Name: strings.ToUpper(id), Approved: true}
		}
		d.Devices[id].Hello = h
	})
}

func offered(t *testing.T, s *Server, id string) string {
	t.Helper()
	d, ok := s.st.device(id)
	if !ok {
		t.Fatal("no such PC")
	}
	rf, ok := s.offer(d, "windows-amd64")
	if !ok || !semverNewer(rf.Version, d.Hello.Version) {
		return ""
	}
	return rf.Version
}

func stage(s *Server) string { return s.rollout().Stage }

func rolloutServer(t *testing.T) *Server {
	s := updServer(t, "", nil, "2.0.0")
	for i := range 3 {
		setPC(s, fmt.Sprintf("pc%d", i), "1.0.0", nil)
	}
	return s
}

func want(t *testing.T, s *Server, what string, versions ...string) {
	t.Helper()
	for i, v := range versions {
		if got := offered(t, s, fmt.Sprintf("pc%d", i)); got != v {
			t.Errorf("%s: pc%d is offered %q, want %q", what, i, got, v)
		}
	}
}

func TestWithoutATestPCEveryoneGetsAVersionAtOnce(t *testing.T) {
	s := rolloutServer(t)
	publishAgent(t, s, "1.1.0")
	want(t, s, "at once", "1.1.0", "1.1.0", "1.1.0")
	if len(s.rolloutConditions()) != 0 {
		t.Error("an alert although nothing is wrong")
	}
}

func TestTestPCGoesFirstAndTheRestWaitForRelease(t *testing.T) {
	s := rolloutServer(t)
	publishAgent(t, s, "1.1.0")
	want(t, s, "before", "1.1.0", "1.1.0", "1.1.0")
	if w := send(s, s.handleRolloutPut, "PUT", "", `{"testPcs":["pc0"]}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	publishAgent(t, s, "1.2.0")
	want(t, s, "testing", "1.2.0", "1.1.0", "1.1.0") // the others still get the last released one

	// a day of running well does not release it: the owner wants to press the button
	now := time.Now().UTC()
	setPC(s, "pc0", "1.2.0", nil)
	s.rolloutStep(now)
	s.db.update(func(d *dbData) { p := d.Rollout.PCs["pc0"]; p.OnlineMin, p.Good = 600, true })
	s.rolloutStep(now.Add(24 * time.Hour))
	if stage(s) != stageReady {
		t.Fatalf("stage %s", stage(s))
	}
	want(t, s, "ready", "", "1.1.0", "1.1.0")
	if c := s.rolloutConditions(); len(c) != 1 || c[0].sev != "info" || !strings.Contains(c[0].detail, "PC0") {
		t.Errorf("alerts %+v", c)
	}
	if w := send(s, s.handleRolloutRelease, "POST", "", `{"version":"1.1.0"}`); w.Code != 409 {
		t.Errorf("released a version that is not the newest: %d", w.Code)
	}
	if w := send(s, s.handleRolloutRelease, "POST", "", `{"version":"1.2.0"}`); w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	want(t, s, "released", "", "1.2.0", "1.2.0")
	if len(s.rolloutConditions()) != 0 {
		t.Error("the reminder stays after the release")
	}
}

func TestRolloutStopsWhenTheTestPCHasTrouble(t *testing.T) {
	undone := func(h *proto.Hello) {
		h.Undone = &proto.UndoneUpdate{Version: "1.2.0", Why: "it does not run on this PC"}
	}
	for name, trouble := range map[string]func(s *Server){
		"undone": func(s *Server) { setPC(s, "pc0", "1.1.0", undone) },
		"loop": func(s *Server) {
			setPC(s, "pc0", "1.2.0", nil)
			s.rolloutStep(time.Now().UTC())
			for i := range int64(restartsAllowed + 1) {
				s.noteStart("pc0", proto.Hello{Version: "1.2.0", Started: time.Now().Unix() - i})
			}
		},
		"silent": func(s *Server) {
			setPC(s, "pc0", "1.2.0", nil)
			s.rolloutStep(time.Now().UTC())
			s.db.update(func(d *dbData) { d.Rollout.PCs["pc0"].Tries = checkTries })
		},
	} {
		t.Run(name, func(t *testing.T) {
			s := rolloutServer(t)
			publishAgent(t, s, "1.1.0")
			want(t, s, "before", "1.1.0")
			s.db.update(func(d *dbData) { d.Settings.Rollout = RolloutSettings{TestPCs: []string{"pc0"}, WaitHours: 1} })
			publishAgent(t, s, "1.2.0")
			want(t, s, "testing", "1.2.0", "1.1.0")
			trouble(s)
			s.rolloutStep(time.Now().UTC())
			s.rolloutStep(time.Now().UTC().Add(48 * time.Hour))
			if stage(s) != stageFailed {
				t.Fatalf("stage %s", stage(s))
			}
			want(t, s, "failed", "", "1.1.0", "1.1.0")
			if c := s.rolloutConditions(); len(c) != 1 || c[0].sev != "warning" {
				t.Errorf("alerts %+v", c)
			}
			// by hand it still goes, and a repaired version starts over
			s.hub.onStart(Job{ID: "x", Name: "agent.update", DeviceID: "pc1", Actor: "admin"})
			want(t, s, "by hand", "", "1.2.0", "1.1.0")
			s.byHand.Clear()
			publishAgent(t, s, "1.2.1")
			want(t, s, "repaired", "1.2.1", "1.1.0", "1.1.0")
		})
	}
}

func TestRolloutStepWaits(t *testing.T) {
	now := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC)
	r := &Rollout{Version: "1.2.0", Stage: stageTesting, Since: now}
	pc := Device{ID: "a", Name: "A", Approved: true, Hello: &proto.Hello{Version: "1.2.0"}}
	on := true
	step := func(at time.Time) []string {
		return r.step(at, 24*time.Hour, []Device{pc}, []Device{pc}, func(string) bool { return on })
	}
	step(now)
	for i := 1; i < 24*60; i++ {
		if c := step(now.Add(time.Duration(i) * time.Minute)); len(c) != 0 || r.Stage != stageTesting {
			t.Fatalf("minute %d: %v %s", i, c, r.Stage)
		}
	}
	at := now.Add(24 * time.Hour)
	if c := step(at); len(c) != 1 || r.Stage != stageTesting {
		t.Fatalf("no last check: %v %s", c, r.Stage)
	}
	if c := step(at.Add(time.Minute)); len(c) != 0 {
		t.Error("asked again at once")
	}
	r.PCs["a"].Good = true
	if step(at.Add(2 * time.Minute)); r.Stage != stageReleased {
		t.Errorf("stage %s", r.Stage)
	}

	// switched off most of the time: a day on the clock alone proves nothing
	r, on = &Rollout{Version: "1.2.0", Stage: stageTesting, Since: now}, false
	step(now)
	on = true
	if c := step(now.Add(48 * time.Hour)); len(c) != 0 || r.Stage != stageTesting {
		t.Errorf("released without having run: %v %s", c, r.Stage)
	}
}

func TestReleasedVersionIsStoppedWhenSeveralPCsTakeItBack(t *testing.T) {
	s := rolloutServer(t)
	publishAgent(t, s, "1.1.0")
	want(t, s, "at once", "1.1.0", "1.1.0", "1.1.0")
	bad := func(h *proto.Hello) { h.Undone = &proto.UndoneUpdate{Version: "1.1.0", Why: "x"} }
	setPC(s, "pc0", "1.0.0", bad)
	s.rolloutStep(time.Now().UTC())
	if stage(s) != stageReleased || len(s.rolloutConditions()) != 1 {
		t.Fatalf("one PC: %s %v", stage(s), s.rolloutConditions())
	}
	setPC(s, "pc1", "1.0.0", bad)
	s.rolloutStep(time.Now().UTC())
	if stage(s) != stageFailed {
		t.Fatal("goes on although two PCs took it back")
	}
	want(t, s, "stopped", "", "", "")
	if w := send(s, s.handleRolloutRelease, "POST", "", `{"version":"1.1.0"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	s.rolloutStep(time.Now().UTC())
	if stage(s) != stageReleased {
		t.Error("the owner's decision was not kept")
	}
}

func TestPCsDoNotGetAVersionTheServerDoubts(t *testing.T) {
	s := rolloutServer(t)
	publishAgent(t, s, "2.1.0")
	_ = (&updateMark{From: "2.0.0", To: "2.1.0", Exe: "x"}).save(s.cfg.DataDir)
	want(t, s, "server still trying it", "")
	_ = os.Remove(markPath(s.cfg.DataDir))
	want(t, s, "server is fine", "2.1.0")
	s.db.update(func(d *dbData) { d.BadUpdate = "2.1.0" })
	want(t, s, "server took it back", "")
}

func TestReleaseFilesAreNotServed(t *testing.T) {
	s := rolloutServer(t)
	publishAgent(t, s, "1.1.0")
	s.rollout()
	if _, err := os.Stat(filepath.Join(s.cfg.DataDir, "releases", "windows-amd64", "released.json")); err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(s.updateStatus().Rollout)
	if !strings.Contains(string(b), `"stage":"released"`) || !strings.Contains(string(b), `"testPcs":[]`) {
		t.Errorf("%s", b)
	}
}

func TestBackgroundWorkStopsCleanly(t *testing.T) {
	s := updServer(t, "", nil, "2.0.0")
	s.StartBackground()
	s.Close() // panicked when a loop was not counted, before the data was saved
}
