package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

// Applying the recommended fixes. The server works out from a PC's findings what can be done about each one (a Step).
// The console sends back the ids of the steps to run, never a command: an id that is not in the PC's current plan is
// refused. A run works through its steps in the background, then scans the PC again and reports for every step whether
// the finding is really gone.

const (
	doSetting = "setting" // one of the agent's fixed one-click repairs
	doProgram = "program" // update a program
	doReplace = "replace" // install the current version of a program next to the old one, then remove the old one
	doRemove  = "remove"  // remove a program that gets no more updates
	doUpdate  = "update"  // install a system update
	doPort    = "port"    // block a port in the PC's firewall
	doRDPOff  = "rdpoff"  // turn Remote Desktop off
	doRestart = "restart" // restart the PC
)

// doOrder is the order of a run: the firewall must be on before a port is blocked, and a restart comes last.
var doOrder = map[string]int{doSetting: 0, doPort: 1, doRDPOff: 2, doProgram: 3, doReplace: 4, doRemove: 5, doUpdate: 6, doRestart: 7}

// Step is what can be done about a finding.
type Step struct {
	ID    string `json:"id"`
	Do    string `json:"do"`
	Label string `json:"label"`          // the button
	Title string `json:"title"`          // the line in the list of fixes
	Safe  bool   `json:"safe"`           // part of "apply recommended fixes" unless unticked; the others must be ticked
	Note  string `json:"note,omitempty"` // what to know before running it

	subject, version string
}

var rePython = regexp.MustCompile(`(?i)^python (\d+)\.(\d+)`)

// pythonOutdated reports whether a Python version line no longer gets fixes (3.10 ended in October 2026).
func pythonOutdated(name string) bool {
	m := rePython.FindStringSubmatch(name)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major < 3 || major == 3 && minor <= 10
}

// planSteps works out the step for every finding of a scan and corrects the advice where the usual one cannot work.
func planSteps(sc *Scan, goos string, fs []Finding) {
	checks := map[string]string{}
	for _, c := range sc.Checks {
		checks[c.ID] = c.Status
	}
	windows := goos == "windows"
	for i := range fs {
		f := &fs[i]
		var st *Step
		switch f.Kind {
		case "cve":
			if f.Severity == "info" {
				break
			}
			switch {
			case windows && rePython.MatchString(f.Software) && (f.NoFix || pythonOutdated(f.Software)):
				st = &Step{Do: doReplace, Label: "Replace…", Title: "Replace " + f.Software + " with the current Python",
					Note: "Installs the current Python, then removes " + f.Software + ". Scripts and packages that need the old version stop working until they are set up again."}
				f.Fix = "This Python version gets no more updates. Replace it with the current one."
			case windows && f.NoFix:
				st = &Step{Do: doRemove, Label: "Remove…", Title: "Remove " + f.Software, Note: "No newer version is published for it. The program and possibly its settings are removed from the PC."}
				f.Fix = "No newer version is published through winget. Update it with its own updater, or remove it."
			case f.NoFix:
				f.Fix = "No newer version is published for this system yet. Helm looks again after a week."
			default:
				st = &Step{Do: doProgram, Label: "Update", Title: "Update " + f.Software, Safe: true}
			}
			if st != nil {
				st.subject, st.version = f.Software, f.Version
			}
		case "config":
			st = settingStep(strings.TrimPrefix(f.Key, "cfg:"), checks, goos, sc.Build)
		case "port":
			if windows {
				p := strings.TrimPrefix(f.Key, "port:")
				st = &Step{Do: doPort, Label: "Block port", Title: "Block port " + p + " for other computers", Note: portNote(p), subject: p}
			}
		case "patch":
			st = &Step{Do: doUpdate, Label: "Install", Title: "Install " + strings.TrimPrefix(f.Title, "Missing update: "), Safe: true, subject: strings.TrimPrefix(f.Key, "patch:")}
			if f.Key == "patch:packages" {
				st.Title, st.subject = "Install all waiting package updates", "*"
			}
		}
		if st == nil {
			continue
		}
		st.ID = st.Do + "|" + st.subject
		if st.version != "" {
			st.ID += "|" + st.version
		}
		f.Step = st
	}
}

func settingStep(id string, checks map[string]string, goos string, build int) *Step {
	switch {
	case id == "reboot":
		return &Step{Do: doRestart, Label: "Restart PC", Title: "Restart the PC", Note: "The person at the PC gets one minute to save their work."}
	case id == "rdp" && checks[id] == "warn" && goos == "windows": // already hardened: the advice is to turn it off if unused
		return &Step{Do: doRDPOff, Label: "Turn off", Title: "Turn Remote Desktop off", Note: "Nobody can open a Remote Desktop session to this PC any more, also not through Helm's RDP tunnel. Helm's own remote screen keeps working."}
	case id == "av_realtime" && checks[id] == "warn": // another antivirus is in charge
		return nil
	case id == "lsa" && build < 22621: // Windows only honours the setting without a firmware lock from 22H2 on
		return nil
	case !proto.FixOn(goos, id):
		return nil
	}
	fx, _ := proto.FixByID(id)
	st := &Step{Do: doSetting, Label: "Fix", Title: fx.Title, Safe: true, subject: id}
	if fx.Restart {
		st.Note = "Finishes when the PC restarts."
	}
	switch id {
	case "autologon":
		st.Safe, st.Note = false, "Someone has to type the password each time the PC starts. Leave it on for a kiosk or a screen on the wall."
	case "lsa":
		st.Safe, st.Note = false, "Finishes when the PC restarts. Very old smart card or sign-in add-ons may stop working."
	case "pw_length":
		st.Note = "Applies the next time someone changes a password."
	}
	return st
}

func portNote(port string) string {
	switch port {
	case "135", "139", "445":
		return "Other computers can no longer open shared folders or printers on this PC."
	case "3389":
		return "Remote Desktop from other computers stops working. Helm's remote screen and RDP tunnel keep working."
	case "5985":
		return "Other computers can no longer manage this PC through PowerShell remoting."
	}
	return "Programs on other computers can no longer reach it. The PC itself still can."
}

// ---- the plan of a PC ----

// PlanItem is one step with the findings it takes care of.
type PlanItem struct {
	*Step
	Findings int    `json:"findings"`
	Severity string `json:"severity"` // the worst of them
}

// ManualItem is a finding only a person can take care of.
type ManualItem struct {
	Title    string `json:"title"`
	Fix      string `json:"fix"`
	Severity string `json:"severity"`
}

func fixPlan(v ScanView) (steps []PlanItem, manual []ManualItem) {
	steps, manual = []PlanItem{}, []ManualItem{}
	at, byHand := map[string]int{}, map[string]bool{}
	for _, f := range v.Findings { // worst first
		if f.Accepted || f.Severity == "info" {
			continue
		}
		if f.Step == nil {
			title := f.Title
			if f.Software != "" {
				title = f.Software
			}
			if !byHand[title] {
				byHand[title] = true
				manual = append(manual, ManualItem{Title: title, Fix: f.Fix, Severity: f.Severity})
			}
			continue
		}
		if i, ok := at[f.Step.ID]; ok {
			steps[i].Findings++
			continue
		}
		at[f.Step.ID] = len(steps)
		steps = append(steps, PlanItem{Step: f.Step, Findings: 1, Severity: f.Severity})
	}
	return steps, manual
}

// ---- a run ----

// FixItem is one step of a run and how it went.
type FixItem struct {
	ID     string `json:"id"`
	Do     string `json:"do"`
	Title  string `json:"title"`
	Status string `json:"status"` // waiting | running | ok | restart | left | nofix | error
	Note   string `json:"note,omitempty"`

	subject, version string
}

// FixRun is the last run of fixes on a PC.
type FixRun struct {
	ID       string    `json:"id"`
	Status   string    `json:"status"` // running | checking | done
	Actor    string    `json:"actor,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitempty"`
	Items    []FixItem `json:"items"`
	Checked  bool      `json:"checked"` // the scan afterwards worked, so the results are verified
	Restart  bool      `json:"restart"` // some of it finishes only after a restart
}

type fixBook struct {
	mu   sync.Mutex
	runs map[string]*FixRun // running now, by device
}

// fixRunner carries out a run. Its two functions reach the PC; tests replace them.
type fixRunner struct {
	call   func(name string, args any) (json.RawMessage, error)
	scan   func() (ScanView, bool)
	noFix  func(software string, err error)
	update func(change func(*FixRun)) // changes the run under its lock
	up     *softUpdater
}

func (s *Server) deviceOS(id string) string {
	if s.st == nil {
		return ""
	}
	if d, ok := s.st.device(id); ok && d.Hello != nil {
		return d.Hello.OS
	}
	return ""
}

func (s *Server) lastFixRun(id string) *FixRun {
	s.fixes.mu.Lock()
	defer s.fixes.mu.Unlock()
	if r := s.fixes.runs[id]; r != nil {
		c := *r
		c.Items = append([]FixItem(nil), r.Items...)
		return &c
	}
	var out *FixRun
	s.db.view(func(x *dbData) {
		if r := x.FixRuns[id]; r != nil {
			c := *r
			out = &c
		}
	})
	return out
}

func (s *Server) handleFixesGet(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	d, ok := s.st.device(id)
	if !ok {
		writeErr(w, 404, "no such device")
		return
	}
	v, _ := s.scanView(id)
	steps, manual := fixPlan(v)
	writeJSON(w, 200, map[string]any{"steps": steps, "manual": manual, "run": s.lastFixRun(id), "online": s.hub.online(id) != nil, "allowed": d.has("rmm")})
}

func (s *Server) handleFixesRun(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		Steps []string `json:"steps"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	d, ok := s.st.device(id)
	if !ok || !d.Approved {
		writeErr(w, 404, "no such device")
		return
	}
	if len(req.Steps) == 0 || len(req.Steps) > 500 {
		writeErr(w, 400, "pick at least one fix")
		return
	}
	if s.hub.online(id) == nil {
		writeErr(w, 409, errOffline.Error())
		return
	}
	if !d.has("rmm") {
		writeErr(w, 409, errModule.Error())
		return
	}
	v, _ := s.scanView(id)
	plan, _ := fixPlan(v)
	known := map[string]PlanItem{}
	for _, p := range plan {
		known[p.ID] = p
	}
	run := &FixRun{ID: randHex(8), Status: "running", Actor: sess.User, Started: time.Now().UTC()}
	picked := map[string]bool{}
	for _, sid := range req.Steps {
		p, ok := known[sid]
		if !ok {
			writeErr(w, 409, "the findings of this PC have changed. Reload the page and pick the fixes again")
			return
		}
		if !picked[sid] {
			picked[sid] = true
			run.Items = append(run.Items, FixItem{ID: p.ID, Do: p.Do, Title: p.Title, Status: "waiting", subject: p.subject, version: p.version})
		}
	}
	sort.SliceStable(run.Items, func(i, j int) bool { return doOrder[run.Items[i].Do] < doOrder[run.Items[j].Do] })
	s.fixes.mu.Lock()
	if s.fixes.runs[id] != nil {
		s.fixes.mu.Unlock()
		writeErr(w, 409, "fixes are already being applied on this PC")
		return
	}
	if s.fixes.runs == nil {
		s.fixes.runs = map[string]*FixRun{}
	}
	s.fixes.runs[id] = run
	s.fixes.mu.Unlock()
	var titles []string
	for _, it := range run.Items {
		titles = append(titles, it.Title)
	}
	s.record(r, "fixes_started", id, clip(strings.Join(titles, "; "), 500))
	go s.runFixes(d, run)
	writeJSON(w, 200, s.lastFixRun(id))
}

func (s *Server) runFixes(d Device, run *FixRun) {
	id, actor := d.ID, run.Actor
	tid := "fixes-" + run.ID
	s.taskStart(tid, "fixes", "Apply "+plural(len(run.Items), "recommended fix"), id, actor)
	up := s.updater(d, actor)
	fr := &fixRunner{call: up.call, up: up,
		scan:  func() (ScanView, bool) { return s.rescan(id, "recheck", 20*time.Minute) },
		noFix: func(software string, err error) { s.markNoFix(id, software, err) },
		update: func(change func(*FixRun)) {
			s.fixes.mu.Lock()
			change(run)
			done, stage := 0, "Checking the PC again"
			for _, it := range run.Items {
				switch it.Status {
				case "running":
					stage = it.Title
				case "waiting":
				default:
					done++
				}
			}
			n := len(run.Items)
			s.fixes.mu.Unlock()
			s.taskUpdate(tid, done*90/n, stage)
		}}
	fr.run(run)
	s.fixes.mu.Lock()
	run.Status, run.Finished = "done", time.Now().UTC()
	final := *run
	delete(s.fixes.runs, id)
	s.db.update(func(x *dbData) { // under the lock, so a reader finds the run in one place or the other
		if x.FixRuns == nil {
			x.FixRuns = map[string]*FixRun{}
		}
		x.FixRuns[id] = &final
	})
	s.fixes.mu.Unlock()
	good, bad := 0, []string{}
	for _, it := range final.Items {
		if it.Status == "ok" || it.Status == "restart" {
			good++
		} else {
			bad = append(bad, it.Title+": "+it.Note)
		}
	}
	detail := fmt.Sprintf("%d of %d done", good, len(final.Items))
	if len(bad) > 0 {
		detail += ". " + strings.Join(bad, "; ")
	}
	s.audit.add(AuditEntry{User: actor, Action: "fixes_finished", Device: id, Detail: clip(detail, 900)})
	if len(bad) > 0 {
		s.taskFinish(tid, detail)
	} else {
		s.taskFinish(tid, "")
	}
}

func (fr *fixRunner) run(run *FixRun) {
	set := func(i int, status, note string) {
		fr.update(func(r *FixRun) { r.Items[i].Status, r.Items[i].Note = status, note })
	}
	result := func(i int, restart bool, err error) {
		switch {
		case errors.Is(err, errNoUpdate):
			set(i, "nofix", strings.TrimPrefix(err.Error(), errNoUpdate.Error()+": "))
		case err != nil && strings.Contains(err.Error(), "unknown command"):
			set(i, "error", "the Helm agent on this PC is too old for this. Update the agent and try again")
		case err != nil:
			set(i, "error", err.Error())
		case restart:
			fr.update(func(r *FixRun) {
				r.Items[i].Status, r.Items[i].Note, r.Restart = "restart", "Finishes when the PC restarts.", true
			})
		default:
			set(i, "ok", "")
		}
	}
	var updates []int
	restartAt := -1
	for i := range run.Items { // only this goroutine changes the items, always through update
		it := run.Items[i]
		switch it.Do {
		case doUpdate: // all system updates go in one installation
			updates = append(updates, i)
			continue
		case doRestart:
			restartAt = i
			continue
		}
		set(i, "running", "")
		restart, err := fr.step(it)
		if it.Do == doProgram {
			fr.noFix(it.subject, err)
		}
		result(i, restart, err)
	}
	if len(updates) > 0 {
		for _, i := range updates {
			set(i, "running", "")
		}
		fr.systemUpdates(run, updates, result)
	}
	changed := false
	for _, it := range run.Items {
		changed = changed || it.Status == "ok" || it.Status == "restart"
	}
	if changed {
		fr.update(func(r *FixRun) { r.Status = "checking" })
		if v, ok := fr.scan(); ok {
			fr.verify(run, v)
		}
	}
	if restartAt >= 0 {
		set(restartAt, "running", "")
		_, err := fr.call("power", proto.PowerArgs{Action: "restart", Delay: 60, Message: "Your administrator is restarting this PC to finish security fixes."})
		if err != nil {
			set(restartAt, "error", err.Error())
		} else {
			fr.update(func(r *FixRun) {
				r.Items[restartAt].Status, r.Items[restartAt].Note, r.Restart = "ok", "The PC restarts within a minute.", false
			})
		}
	}
}

func (fr *fixRunner) step(it FixItem) (restart bool, err error) {
	switch it.Do {
	case doSetting:
		_, err = fr.call("fix.apply", map[string]string{"id": it.subject})
		fx, _ := proto.FixByID(it.subject)
		return fx.Restart, err
	case doPort:
		port, _ := strconv.Atoi(it.subject)
		_, err = fr.call("port.block", map[string]any{"port": port, "on": true})
		return false, err
	case doRDPOff:
		_, err = fr.call("rdp.disable", nil)
		return false, err
	case doProgram:
		return fr.up.update(it.subject, it.version)
	case doRemove:
		return fr.remove(it)
	case doReplace:
		id, err := fr.currentPython()
		if err != nil {
			return false, err
		}
		if _, err := fr.call("winget.install", map[string]string{"id": id}); err != nil {
			return false, fmt.Errorf("the current Python could not be installed, so the old one was left alone: %w", err)
		}
		restart, err := fr.remove(it)
		if err != nil {
			return false, fmt.Errorf("the current Python is installed, but the old one could not be removed: %w", err)
		}
		return restart, nil
	}
	return false, errors.New("unknown kind of fix")
}

func (fr *fixRunner) remove(it FixItem) (restart bool, err error) {
	raw, err := fr.call("software.uninstall", map[string]string{"name": it.subject, "version": it.version})
	if err != nil {
		return false, err
	}
	var res struct {
		ExitCode int `json:"exitCode"`
	}
	_ = json.Unmarshal(raw, &res)
	return res.ExitCode == 3010 || res.ExitCode == 1641, nil
}

var (
	rePythonID  = regexp.MustCompile(`^Python\.Python\.3\.(\d+)$`)
	reFinalVers = regexp.MustCompile(`^\d+(\.\d+)*$`)
)

// currentPython asks winget for the newest finished Python 3; previews (3.16.0a3) do not count.
func (fr *fixRunner) currentPython() (string, error) {
	raw, err := fr.call("app.search", map[string]string{"q": "Python.Python.3.1"})
	if err != nil {
		return "", err
	}
	var res struct {
		Hits []struct {
			ID      string `json:"id"`
			Version string `json:"version"`
		} `json:"hits"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return "", errors.New("unexpected answer from winget")
	}
	best, id := 0, ""
	for _, h := range res.Hits {
		m := rePythonID.FindStringSubmatch(h.ID)
		if m == nil || !reFinalVers.MatchString(h.Version) {
			continue
		}
		if n, _ := strconv.Atoi(m[1]); n > best {
			best, id = n, h.ID
		}
	}
	if best <= 10 {
		return "", errors.New("winget on this PC does not list a current Python")
	}
	return id, nil
}

func (fr *fixRunner) systemUpdates(run *FixRun, at []int, result func(int, bool, error)) {
	ups, err := fr.up.pending()
	if err != nil {
		for _, i := range at {
			result(i, false, err)
		}
		return
	}
	var want []Patch
	var mine []int
	for _, i := range at {
		n := len(want)
		for _, u := range ups {
			if run.Items[i].subject == "*" || u.Title == run.Items[i].subject {
				want = append(want, u)
			}
		}
		if len(want) == n { // installed in the meantime, by Windows itself for example
			result(i, false, nil)
			continue
		}
		mine = append(mine, i)
	}
	if len(want) == 0 {
		return
	}
	restart, err := fr.up.install(want)
	for _, i := range mine {
		e := err
		if err != nil && len(mine) > 1 && strings.Contains(err.Error(), "could not be installed: ") && !strings.Contains(err.Error(), run.Items[i].subject) {
			e = nil // another update of the batch failed, not this one
		}
		result(i, restart, e)
	}
}

// verify compares the new scan with what the run claims, so a green tick means the finding is gone.
func (fr *fixRunner) verify(run *FixRun, v ScanView) {
	open := map[string]int{}
	version := map[string]string{}
	for _, f := range v.Findings {
		if f.Accepted || f.Severity == "info" {
			continue
		}
		if f.Kind == "cve" {
			open["software|"+f.Software]++
			version[f.Software] = f.Version
		} else if f.Step != nil {
			open[f.Step.ID]++
		}
	}
	fr.update(func(r *FixRun) {
		r.Checked = true
		for i := range r.Items {
			it := &r.Items[i]
			if it.Status != "ok" {
				continue
			}
			switch it.Do {
			case doProgram, doReplace, doRemove:
				n := open["software|"+it.subject]
				switch now := version[it.subject]; {
				case n == 0:
				case it.Do != doProgram:
					it.Status, it.Note = "left", "The PC says it was removed, but the scan still finds it."
				case now != "" && now != it.version:
					it.Status, it.Note = "left", fmt.Sprintf("Updated to %s, which still has %s.", now, plural(n, "known vulnerability"))
				case fr.up.goos == "linux":
					it.Status, it.Note = "left", "The newest package for this system is installed. Its number still matches, because Linux systems often fix a problem without changing the version."
				default:
					it.Status, it.Note = "left", "The update ran, but the scan still finds the old version. Close the program on the PC, or restart the PC, and scan again."
				}
			case doSetting:
				if fx, _ := proto.FixByID(it.subject); open[it.ID] > 0 && !fx.Restart {
					it.Status, it.Note = "left", "The change was made, but the scan still finds the problem. A policy on the PC may be setting it back."
				}
			default:
				if open[it.ID] > 0 {
					it.Status, it.Note = "left", "This was done, but the scan still finds the problem."
				}
			}
		}
	})
}
