package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

// A new agent version goes to the owner's test PCs first and to the other PCs once it is released: by the owner, or by
// itself after the test PCs ran it well for the chosen time. Without a test PC every PC gets it at once. A version that
// fails goes no further; the PCs that have not got it stay on the last one that was released.

const (
	stageTesting  = "testing"  // on its way to, or running on, the test PCs
	stageReady    = "ready"    // ran well; waits for the owner
	stageReleased = "released" // for every PC
	stageFailed   = "failed"

	rolloutActor     = "failsafe"
	readyAfter       = time.Hour       // the owner is told that a version runs well after this long
	restartsAllowed  = 4               // more starts of the agent than this within an hour are a crash loop
	checkEvery       = 5 * time.Minute // between two tries of the last check
	checkTries       = 3
	undoneStops      = 2                // a released version that this many PCs took back is stopped
	byHandFor        = 15 * time.Minute // how long Update agent now lets one PC skip the queue
	pushPerMinute    = 10
	rolloutMinOnline = 30 // minutes a test PC must really have been connected
)

// RolloutSettings are the owner's choices.
type RolloutSettings struct {
	TestPCs   []string `json:"testPcs,omitempty"`
	WaitHours int      `json:"waitHours,omitempty"` // 0: until the owner presses Release
}

// Rollout is how far the newest agent version has got.
type Rollout struct {
	Version string             `json:"version"`
	Stage   string             `json:"stage"`
	Since   time.Time          `json:"since"` // when this stage began
	Why     string             `json:"why,omitempty"`
	PCs     map[string]*TestPC `json:"pcs,omitempty"`
	Known   []string           `json:"known,omitempty"` // PCs that had already taken it back when the owner released it
}

// TestPC is what a test PC showed so far.
type TestPC struct {
	Since     time.Time `json:"since"` // first seen on the version
	OnlineMin int       `json:"onlineMin"`
	Starts    []int64   `json:"starts,omitempty"`
	Good      bool      `json:"good,omitempty"` // passed its last check
	Tries     int       `json:"tries,omitempty"`
	TriedAt   time.Time `json:"triedAt,omitempty"`
}

func (r *Rollout) set(stage, why string, now time.Time) { r.Stage, r.Why, r.Since = stage, why, now }

// newestAgent is the highest agent version on this server, over all platforms.
func (s *Server) newestAgent() string {
	v := ""
	for _, x := range s.listReleases() {
		if v == "" || semverNewer(x, v) {
			v = x
		}
	}
	return v
}

func onVersion(d Device, v string) bool { return d.Hello != nil && sameVersion(d.Hello.Version, v) }

func tookBack(d Device, v string) bool {
	return d.Hello != nil && d.Hello.Undone != nil && sameVersion(d.Hello.Undone.Version, v) && !onVersion(d, v)
}

// testPCs are the chosen PCs that still exist.
func (s *Server) testPCs() []Device {
	want := s.db.settings().Rollout.TestPCs
	var out []Device
	for _, d := range s.st.devices() {
		if d.Approved && slices.Contains(want, d.ID) {
			out = append(out, d)
		}
	}
	return out
}

var rolloutMu sync.Mutex // one change of stage at a time

// rollout returns the state for the newest version, and begins a new one when a newer version has arrived.
func (s *Server) rollout() Rollout {
	rolloutMu.Lock()
	defer rolloutMu.Unlock()
	return s.syncRollout(time.Now().UTC())
}

func (s *Server) syncRollout(now time.Time) Rollout {
	v := s.newestAgent()
	noTest := len(s.testPCs()) == 0
	var out Rollout
	fresh := false
	s.db.change(func(d *dbData) bool {
		r, changed := d.Rollout, false
		switch {
		case v == "":
			return false
		case r == nil || r.Version != v:
			r = &Rollout{Version: v, PCs: map[string]*TestPC{}}
			r.set(stageTesting, "", now)
			d.Rollout, changed = r, true
		}
		if noTest && (r.Stage == stageTesting || r.Stage == stageReady) {
			r.set(stageReleased, "", now)
			changed, fresh = true, true
		}
		out = r.clone()
		return changed
	})
	if fresh {
		s.keepReleased(v)
	}
	return out
}

func (r *Rollout) clone() Rollout {
	b, _ := json.Marshal(r)
	var out Rollout
	_ = json.Unmarshal(b, &out)
	return out
}

// keepReleased remembers the files of a released version, so that they can still be handed out while a newer one is
// being tested.
func (s *Server) keepReleased(v string) {
	for dir := range s.listReleases() {
		rf, ok := s.readRelease(dir)
		if !ok || !sameVersion(rf.Version, v) {
			continue
		}
		b, _ := json.MarshalIndent(rf, "", "  ")
		if err := writeAtomic(filepath.Join(s.cfg.DataDir, "releases", dir, "released.json"), b, 0o644); err != nil {
			s.log.Printf("updates: %v", err)
		}
	}
}

// forgetReleased stops handing out a version that turned out bad after its release.
func (s *Server) forgetReleased(v string) {
	for dir := range s.listReleases() {
		if rf, ok := s.lastReleased(dir); ok && sameVersion(rf.Version, v) {
			_ = os.Remove(filepath.Join(s.cfg.DataDir, "releases", dir, "released.json"))
		}
	}
}

func (s *Server) lastReleased(dir string) (releaseFile, bool) {
	var rf releaseFile
	b, err := os.ReadFile(filepath.Join(s.cfg.DataDir, "releases", dir, "released.json"))
	if err != nil || json.Unmarshal(b, &rf) != nil || !reFile.MatchString(rf.File) {
		return rf, false
	}
	return rf, true
}

// offer picks the version a PC may install now.
func (s *Server) offer(dev Device, dir string) (releaseFile, bool) {
	latest, ok := s.readRelease(dir)
	if !ok {
		return latest, false
	}
	if t, ok := s.byHand.Load(dev.ID); ok && time.Since(t.(time.Time)) < byHandFor {
		return latest, true
	}
	r := s.rollout()
	if !s.serverDoubts(latest.Version) && sameVersion(latest.Version, r.Version) {
		if r.Stage == stageReleased || r.Stage != stageFailed && slices.ContainsFunc(s.testPCs(), func(d Device) bool { return d.ID == dev.ID }) {
			return latest, true
		}
	}
	old, ok := s.lastReleased(dir)
	return old, ok && !s.serverDoubts(old.Version)
}

// serverDoubts reports whether this server is still trying the version out on itself, or has taken it back: then no PC
// should get it either.
func (s *Server) serverDoubts(v string) bool {
	if m := readMark(s.cfg.DataDir); m != nil && sameVersion(m.To, v) {
		return true
	}
	bad := false
	s.db.view(func(d *dbData) { bad = d.BadUpdate != "" && sameVersion(d.BadUpdate, v) })
	return bad
}

// noteStart counts the starts of the agent on a test PC.
func (s *Server) noteStart(id string, h proto.Hello) {
	if h.Started == 0 {
		return
	}
	s.db.change(func(d *dbData) bool {
		r := d.Rollout
		if r == nil || !sameVersion(h.Version, r.Version) || r.PCs[id] == nil {
			return false
		}
		p := r.PCs[id]
		if slices.Contains(p.Starts, h.Started) {
			return false
		}
		p.Starts = append(p.Starts, h.Started)
		if n := len(p.Starts); n > 20 {
			p.Starts = p.Starts[n-20:]
		}
		return true
	})
}

func (p *TestPC) looping(now time.Time) bool {
	n := 0
	for _, t := range p.Starts {
		if now.Sub(time.Unix(t, 0)) < time.Hour {
			n++
		}
	}
	return n > restartsAllowed
}

// rolloutTick runs every minute.
func (s *Server) rolloutTick() { s.rolloutStep(time.Now().UTC()) }

func (s *Server) rolloutStep(now time.Time) {
	rolloutMu.Lock()
	r := s.syncRollout(now)
	if r.Version == "" {
		rolloutMu.Unlock()
		return
	}
	before := r.Stage
	tests, all, online := s.testPCs(), s.st.devices(), s.hub.onlineIDs()
	wait := time.Duration(s.db.settings().Rollout.WaitHours) * time.Hour
	var check []string
	s.db.change(func(d *dbData) bool {
		if d.Rollout == nil || d.Rollout.Version != r.Version {
			return false
		}
		x := d.Rollout
		pcs := len(x.PCs)
		check = x.step(now, wait, tests, all, func(id string) bool { return online[id] != nil })
		r = x.clone()
		return r.Stage != before || len(x.PCs) != pcs || len(check) > 0
	})
	if r.Stage == stageTesting || r.Stage == stageReady {
		s.db.later(func(*dbData) {}) // the minutes a test PC was online are not worth a save of their own
	}
	if r.Stage == stageReleased && before != stageReleased {
		s.keepReleased(r.Version)
	}
	if r.Stage == stageFailed && before == stageReleased {
		s.forgetReleased(r.Version)
	}
	rolloutMu.Unlock()
	if r.Stage != before {
		s.log.Printf("updates: agent %s: %s %s", r.Version, r.Stage, r.Why)
		s.audit.add(AuditEntry{IP: "server", Action: "agent_version_" + r.Stage, Detail: strings.TrimSpace(r.Version + " " + r.Why)})
	}
	for _, id := range check {
		go s.lastCheck(id, r.Version) // not waited for: closing the server must not take two minutes
	}
	s.pushAgents(r, tests, all, online)
}

// step moves the state on and names the test PCs that are due for their last check.
func (r *Rollout) step(now time.Time, wait time.Duration, tests, all []Device, online func(string) bool) (check []string) {
	var back []string
	for _, d := range all {
		if d.Approved && tookBack(d, r.Version) && !slices.Contains(r.Known, d.ID) {
			back = append(back, d.Name)
		}
	}
	switch r.Stage {
	case stageReleased:
		if len(back) >= undoneStops {
			r.set(stageFailed, fmt.Sprintf("%d PCs went back to the version before: %s", len(back), clip(strings.Join(back, ", "), 200)), now)
		}
		return nil
	case stageFailed:
		return nil
	}
	if r.PCs == nil {
		r.PCs = map[string]*TestPC{}
	}
	need := wait
	if wait == 0 {
		need = readyAfter
	}
	good, running := 0, 0
	for _, d := range tests {
		if tookBack(d, r.Version) && !slices.Contains(r.Known, d.ID) {
			r.set(stageFailed, d.Name+" went back to the version before: "+d.Hello.Undone.Why, now)
			return nil
		}
		p := r.PCs[d.ID]
		if !onVersion(d, r.Version) {
			if p != nil && d.Hello != nil && online(d.ID) && semverNewer(r.Version, d.Hello.Version) {
				r.set(stageFailed, d.Name+" is back on version "+d.Hello.Version, now)
				return nil
			}
			continue
		}
		if p == nil {
			p = &TestPC{Since: now}
			if d.Hello.Started != 0 {
				p.Starts = []int64{d.Hello.Started}
			}
			r.PCs[d.ID] = p
		}
		running++
		if p.looping(now) {
			r.set(stageFailed, "the agent keeps restarting on "+d.Name, now)
			return nil
		}
		if p.Tries >= checkTries {
			r.set(stageFailed, d.Name+" is connected but does not answer", now)
			return nil
		}
		if online(d.ID) {
			p.OnlineMin++
		}
		if p.Good {
			good++
		} else if online(d.ID) && now.Sub(p.Since) >= need && p.OnlineMin >= rolloutMinOnline && now.Sub(p.TriedAt) >= checkEvery {
			p.TriedAt = now
			check = append(check, d.ID)
		}
	}
	// a test PC that was switched off before it got the version does not hold the others up
	if running > 0 && good == running && len(check) == 0 {
		if wait > 0 {
			r.set(stageReleased, "", now)
		} else if r.Stage != stageReady {
			r.set(stageReady, "", now)
		}
	}
	return check
}

// lastCheck asks a test PC for its inventory, which only works when the agent can still run its tools.
func (s *Server) lastCheck(id, version string) {
	j, err := s.hub.dispatch(id, "inventory", json.RawMessage(`{}`), rolloutActor)
	if err == nil {
		if j = s.hub.wait(j.ID, 2*time.Minute); j == nil || j.Status != "ok" {
			err = fmt.Errorf("no answer")
		}
	}
	if err != nil && s.hub.online(id) == nil {
		return // switched off meanwhile: that says nothing about the version
	}
	s.db.change(func(d *dbData) bool {
		if d.Rollout == nil || d.Rollout.Version != version || d.Rollout.PCs[id] == nil {
			return false
		}
		if p := d.Rollout.PCs[id]; err == nil {
			p.Good, p.Tries = true, 0
		} else {
			p.Tries++
		}
		return true
	})
}

// pushAgents tells online PCs that may have a newer version to get it now, once the owner uses test PCs. A PC that is not told, or has a remote session
// open, finds it by itself within six hours.
func (s *Server) pushAgents(r Rollout, tests, all []Device, online map[string]*Agent) {
	if len(tests) == 0 || s.serverDoubts(r.Version) {
		return
	}
	to := all
	switch r.Stage {
	case stageTesting, stageReady:
		to = tests
	case stageFailed:
		return
	}
	n := 0
	for _, d := range to {
		if !d.Approved || online[d.ID] == nil || d.Hello == nil || !semverNewer(r.Version, d.Hello.Version) || tookBack(d, r.Version) {
			continue
		}
		if rf, ok := s.readRelease(releaseDir(d)); !ok || !sameVersion(rf.Version, r.Version) {
			continue
		}
		if v, _ := s.pushed.Load(d.ID); v == r.Version || busyWith(d.ID) {
			continue
		}
		if n++; n > pushPerMinute {
			return
		}
		s.pushed.Store(d.ID, r.Version)
		if _, err := s.hub.dispatch(d.ID, "agent.update", json.RawMessage(`{"auto":true}`), rolloutActor); err != nil {
			s.log.Printf("updates: %s: %v", d.Name, err)
		}
	}
}

func releaseDir(d Device) string { return d.Hello.OS + "-" + d.Hello.Arch }

// busyWith reports whether someone has a remote session open on the PC.
func busyWith(id string) bool {
	busy := false
	activeSessions.Range(func(k, _ any) bool {
		busy = strings.HasPrefix(k.(string), id+"/")
		return !busy
	})
	return busy
}

// rolloutConditions tells the owner what a version waits for, and which PCs took an update back.
func (s *Server) rolloutConditions() []cond {
	var r *Rollout
	s.db.view(func(d *dbData) {
		if d.Rollout != nil {
			c := d.Rollout.clone()
			r = &c
		}
	})
	if r == nil {
		return nil
	}
	var out []cond
	switch r.Stage {
	case stageReady:
		out = append(out, cond{rule: RuleServer, key: "server:agent-ready:" + r.Version, sev: "info", title: "Agent " + r.Version + " is ready for your PCs",
			detail: "It runs well on " + s.testNames(*r) + ". Press Release under Settings, Updates to give it to the other PCs."})
	case stageFailed:
		out = append(out, cond{rule: RuleServer, key: "server:agent-failed:" + r.Version, sev: "warning", title: "Agent " + r.Version + " was stopped",
			detail: firstUpper(r.Why) + ". PCs that do not have it yet stay on the version they run."})
	}
	for _, d := range s.st.devices() {
		if u := d.Hello; d.Approved && u != nil && u.Undone != nil && semverNewer(u.Undone.Version, u.Version) && !(r.Stage == stageFailed && sameVersion(r.Version, u.Undone.Version)) {
			out = append(out, cond{RuleServer, "server:agent-undone:" + d.ID + ":" + u.Undone.Version, d.ID, d.Name, "warning", d.Name + " went back to agent " + u.Version,
				"Version " + u.Undone.Version + " did not work there: " + u.Undone.Why + ". The PC runs normally on the version before."})
		}
	}
	return out
}

func firstUpper(t string) string {
	if t == "" {
		return t
	}
	return strings.ToUpper(t[:1]) + t[1:]
}

func (s *Server) testNames(r Rollout) string {
	var n []string
	for _, d := range s.testPCs() {
		if r.PCs[d.ID] != nil {
			n = append(n, d.Name)
		}
	}
	if len(n) == 0 {
		return "the test PC"
	}
	return strings.Join(n, ", ")
}

type rolloutPC struct {
	ID      string    `json:"id"`
	Name    string    `json:"name"`
	Online  bool      `json:"online"`
	Version string    `json:"version"`
	Since   time.Time `json:"since,omitzero"`
	Good    bool      `json:"good"`
}

type rolloutView struct {
	Version   string      `json:"version"`
	Stage     string      `json:"stage"`
	Since     time.Time   `json:"since"`
	Why       string      `json:"why,omitempty"`
	WaitHours int         `json:"waitHours"`
	TestPCs   []rolloutPC `json:"testPcs"`
	Waiting   int         `json:"waiting"` // PCs that do not have it yet
}

func (s *Server) rolloutView() rolloutView {
	r := s.rollout()
	v := rolloutView{Version: r.Version, Stage: r.Stage, Since: r.Since, Why: r.Why, WaitHours: s.db.settings().Rollout.WaitHours, TestPCs: []rolloutPC{}}
	for _, d := range s.testPCs() {
		p := rolloutPC{ID: d.ID, Name: d.Name, Online: s.hub.online(d.ID) != nil}
		if d.Hello != nil {
			p.Version = d.Hello.Version
		}
		if t := r.PCs[d.ID]; t != nil {
			p.Since, p.Good = t.Since, t.Good
		}
		v.TestPCs = append(v.TestPCs, p)
	}
	for _, d := range s.st.devices() {
		if d.Approved && d.Hello != nil && r.Version != "" && semverNewer(r.Version, d.Hello.Version) {
			v.Waiting++
		}
	}
	return v
}

func (s *Server) handleRolloutPut(w http.ResponseWriter, r *http.Request, sess *session) {
	var req RolloutSettings
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.TestPCs) > 20 || req.WaitHours < 0 || req.WaitHours > 14*24 {
		writeErr(w, 400, "a setting is out of range")
		return
	}
	var names []string
	for _, id := range req.TestPCs {
		d, ok := s.st.device(id)
		if !ok || !d.Approved {
			writeErr(w, 400, "that PC is not in Helm any more")
			return
		}
		names = append(names, d.Name)
	}
	s.db.update(func(d *dbData) { d.Settings.Rollout = req })
	s.record(r, "rollout_settings", "", fmt.Sprintf("test PCs: %s; wait: %d h", strings.Join(names, ", "), req.WaitHours))
	writeJSON(w, 200, s.rolloutView())
}

// handleRolloutRelease gives the version to every PC. The version is named so that one that arrived a moment ago is not
// released by mistake.
func (s *Server) handleRolloutRelease(w http.ResponseWriter, r *http.Request, sess *session) {
	var req struct {
		Version string `json:"version"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	devs := s.st.devices()
	rolloutMu.Lock()
	cur := s.syncRollout(time.Now().UTC())
	if cur.Version == "" || cur.Version != req.Version {
		rolloutMu.Unlock()
		writeErr(w, 409, "another version has arrived meanwhile; look at the page again")
		return
	}
	s.db.update(func(d *dbData) {
		x := d.Rollout
		x.Known = nil
		for _, dv := range devs {
			if tookBack(dv, x.Version) {
				x.Known = append(x.Known, dv.ID)
			}
		}
		x.set(stageReleased, "", time.Now().UTC())
	})
	s.keepReleased(cur.Version)
	rolloutMu.Unlock()
	s.record(r, "agent_version_released", "", cur.Version)
	go s.rolloutTick()
	writeJSON(w, 200, s.rolloutView())
}
