package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCleanVersion(t *testing.T) {
	for in, want := range map[string]string{"ad 9.0.4": "9.0.4", "v1.2": "1.2", "3.4.3150": "3.4.3150", " 22.01 ": "22.01", "": "", "unknown": "unknown"} {
		if got := cleanVersion(in); got != want {
			t.Errorf("cleanVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

// The findings from a real PC: AnyDesk registers "ad 9.8.5", and two of the CVEs were about other systems.
const anydeskFixture = `{"totalResults":3,"vulnerabilities":[
 {"cve":{"id":"CVE-2017-14397","vulnStatus":"Analyzed","metrics":{"cvssMetricV31":[{"cvssData":{"baseScore":9.8,"baseSeverity":"CRITICAL"}}]},
   "configurations":[{"nodes":[{"operator":"OR","cpeMatch":[{"vulnerable":true,"criteria":"cpe:2.3:a:anydesk:anydesk:*:*:*:*:*:*:*:*","versionEndExcluding":"3.6.1"}]}]}]}},
 {"cve":{"id":"CVE-2020-13160","vulnStatus":"Analyzed","metrics":{"cvssMetricV31":[{"cvssData":{"baseScore":9.8,"baseSeverity":"CRITICAL"}}]},
   "configurations":[{"operator":"AND","nodes":[
     {"operator":"OR","cpeMatch":[{"vulnerable":true,"criteria":"cpe:2.3:a:anydesk:anydesk:*:*:*:*:*:*:*:*","versionEndExcluding":"5.5.3"}]},
     {"operator":"OR","cpeMatch":[{"vulnerable":false,"criteria":"cpe:2.3:o:freebsd:freebsd:-:*:*:*:*:*:*:*"},{"vulnerable":false,"criteria":"cpe:2.3:o:linux:linux_kernel:-:*:*:*:*:*:*:*"}]}]}]}},
 {"cve":{"id":"CVE-2025-27918","vulnStatus":"Analyzed","metrics":{"cvssMetricV31":[{"cvssData":{"baseScore":9.8,"baseSeverity":"CRITICAL"}}]},
   "configurations":[{"nodes":[{"operator":"OR","cpeMatch":[
     {"vulnerable":true,"criteria":"cpe:2.3:a:anydesk:anydesk:*:*:*:*:*:windows:*:*","versionEndExcluding":"9.0.5"},
     {"vulnerable":true,"criteria":"cpe:2.3:a:anydesk:anydesk:*:*:*:*:*:linux:*:*","versionEndExcluding":"7.0.0"}]}]}]}}]}`

func TestAnyDeskMatches(t *testing.T) {
	recs, _, err := parseCVEPage([]byte(anydeskFixture), "anydesk", "anydesk")
	if err != nil || len(recs) != 3 {
		t.Fatalf("%v %+v", err, recs)
	}
	e := newCVEEngine(t.TempDir(), nil)
	e.products["anydesk:anydesk"] = &cveProduct{Fetched: time.Now(), CVEs: recs}
	for _, c := range []struct{ raw, goos, want string }{
		{"ad 9.8.5", "windows", ""},
		{"ad 9.0.4", "windows", "CVE-2025-27918"},
		{"5.0.0", "windows", "CVE-2025-27918"},
		{"5.0.0", "linux", "CVE-2020-13160 CVE-2025-27918"},
		{"8.0.0", "linux", ""},
		{"3.0.0", "windows", "CVE-2017-14397 CVE-2025-27918"},
	} {
		v, p, ver, _ := e.resolveSoftware(SoftwareItem{Name: "AnyDesk", Version: c.raw})
		got, _ := e.matchCVEs(v, p, ver, c.goos)
		var ids []string
		for _, r := range got {
			ids = append(ids, r.ID)
		}
		if s := strings.Join(ids, " "); s != c.want {
			t.Errorf("AnyDesk %s on %s: got %q want %q", c.raw, c.goos, s, c.want)
		}
	}
}

func TestOldCVECacheIsRefreshed(t *testing.T) {
	dir := t.TempDir()
	e := newCVEEngine(dir, nil)
	e.products["a:b"] = &cveProduct{Fetched: time.Now(), CVEs: []CVERec{{ID: "CVE-1"}}}
	e.dirty = true
	e.saveLocked()
	if e2 := newCVEEngine(dir, nil); e2.products["a:b"].Fetched.IsZero() {
		t.Error("a cache of this version must be kept")
	}
	b, _ := json.Marshal(map[string]any{"products": e.products})
	if err := os.WriteFile(e.path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if e3 := newCVEEngine(dir, nil); !e3.products["a:b"].Fetched.IsZero() || len(e3.products["a:b"].CVEs) != 1 {
		t.Error("an older cache must stay usable and be downloaded again")
	}
}

func TestPickPackage(t *testing.T) {
	list := []wingetPkg{
		{Name: "Git", ID: "Git.Git", Version: "2.43.0", Available: "2.44.0"},
		{Name: "Python 3.12.1 (64-bit)", ID: "Python.Python.3.12", Version: "3.12.1", Available: "3.12.9"},
		{Name: "7-Zip 22.01 (x64 edition)", ID: "7zip.7zip", Version: "22.01", Available: "24.08"},
		{Name: "Microsoft Visual Studio C…", ID: "Microsoft.VisualStudioCode", Version: "1.80", Available: "1.99"},
		{Name: "Cut Off", ID: "Some.Very…", Version: "1", Available: "2"},
	}
	for _, c := range []struct{ name, version, want string }{
		{"Git", "2.43.0", "Git.Git"},
		{"Git Extensions 3.5", "3.5", ""},
		{"Python 3.4.3", "3.4.3150", ""},
		{"Python 3.12.1 (64-bit)", "3.12.1150.0", "Python.Python.3.12"},
		{"7-Zip 22.01 (x64)", "22.01", "7zip.7zip"},
		{"Microsoft Visual Studio Code (User)", "1.80", "Microsoft.VisualStudioCode"},
		{"Cut Off", "1", ""},
		{"", "", ""},
	} {
		got := ""
		if p := pickPackage(list, c.name, c.version, false); p != nil {
			got = p.ID
		}
		if got != c.want {
			t.Errorf("%q: got %q want %q", c.name, got, c.want)
		}
	}
}

func TestWingetOutcome(t *testing.T) {
	if r, err := wingetOutcome(0, ""); r || err != nil {
		t.Error("0 is success")
	}
	if r, err := wingetOutcome(0x8A150109, ""); !r || err != nil {
		t.Error("restart to finish is a success that needs a restart")
	}
	if _, err := wingetOutcome(0x8A15002B, ""); !errors.Is(err, errNoUpdate) {
		t.Error("no applicable update")
	}
	if _, err := wingetOutcome(1603, "x\nInstaller failed with exit code: 1603"); err == nil || !strings.Contains(err.Error(), "1603") {
		t.Errorf("a failed installer must be an error: %v", err)
	}
	// Go reports a Windows exit code as a positive or a negative number, depending on its size
	neg := int64(int32(-1978335189))
	if _, err := wingetOutcome(uint32(neg), ""); !errors.Is(err, errNoUpdate) {
		t.Error("negative form of 0x8A15002B")
	}
}

func finding(kind, key, software, version string) Finding {
	return Finding{Kind: kind, Key: key, Severity: "high", Title: key, Software: software, Version: version}
}

func TestPlanSteps(t *testing.T) {
	sc := &Scan{Build: 26100, Checks: []ConfigCheck{{ID: "firewall", Status: "fail"}, {ID: "rdp", Status: "warn"}, {ID: "av_realtime", Status: "warn"}, {ID: "lsa", Status: "warn"}, {ID: "bitlocker", Status: "fail"}, {ID: "reboot", Status: "warn"}}}
	mk := func() []Finding {
		fs := []Finding{finding("cve", "cve:1|AnyDesk", "AnyDesk", "ad 9.0.4"), finding("cve", "cve:2|Python 3.4.3", "Python 3.4.3", "3.4.3150"), finding("cve", "cve:3|Old", "Old", "1"),
			finding("port", "port:445", "", ""), finding("patch", "patch:KB1", "", ""), finding("patch", "patch:packages", "", "")}
		fs[2].NoFix = true
		for _, c := range sc.Checks {
			fs = append(fs, finding("config", "cfg:"+c.ID, "", ""))
		}
		return fs
	}
	got := func(fs []Finding) string {
		var o []string
		for _, f := range fs {
			if f.Step == nil {
				o = append(o, "-")
				continue
			}
			s := f.Step.ID
			if f.Step.Safe {
				s += "+"
			}
			o = append(o, s)
		}
		return strings.Join(o, " ")
	}
	win := mk()
	planSteps(sc, "windows", win)
	if g, want := got(win), "program|AnyDesk|ad 9.0.4+ replace|Python 3.4.3|3.4.3150 remove|Old|1 port|445 update|KB1+ update|*+ setting|firewall+ rdpoff| - setting|lsa - restart|"; g != want {
		t.Errorf("windows:\n got %s\nwant %s", g, want)
	}
	lin := mk()
	planSteps(sc, "linux", lin)
	if g, want := got(lin), "program|AnyDesk|ad 9.0.4+ program|Python 3.4.3|3.4.3150+ - - update|KB1+ update|*+ - - - - - restart|"; g != want {
		t.Errorf("linux:\n got %s\nwant %s", g, want)
	}
	sc.Build = 19045
	w10 := mk()
	planSteps(sc, "windows", w10)
	if w10[9].Step != nil {
		t.Error("LSA protection must not be offered before Windows 11 22H2")
	}
}

// fakePC answers the runner's commands and remembers them.
type fakePC struct {
	log    []string
	answer map[string]string
	fail   map[string]error
}

func (p *fakePC) call(name string, args any) (json.RawMessage, error) {
	b, _ := json.Marshal(args)
	p.log = append(p.log, name+" "+string(b))
	if e := p.fail[name]; e != nil {
		return nil, e
	}
	if a, ok := p.answer[name]; ok {
		return json.RawMessage(a), nil
	}
	return json.RawMessage(`{"ok":true}`), nil
}

func runOn(p *fakePC, after ScanView, items ...FixItem) (*FixRun, map[string]error) {
	run := &FixRun{Items: items}
	marks := map[string]error{}
	fr := &fixRunner{call: p.call, up: &softUpdater{goos: "windows", call: p.call},
		scan: func() (ScanView, bool) { return after, true }, noFix: func(s string, err error) { marks[s] = err },
		update: func(f func(*FixRun)) { f(run) }}
	fr.run(run)
	return run, marks
}

func statuses(r *FixRun) string {
	var o []string
	for _, i := range r.Items {
		o = append(o, i.Status)
	}
	return strings.Join(o, " ")
}

func TestFixRun(t *testing.T) {
	p := &fakePC{answer: map[string]string{
		"winget.list":     `{"packages":[{"name":"Good","id":"A.Good","version":"1","available":"2"},{"name":"Broken","id":"A.Broken","version":"1","available":"2"},{"name":"Still","id":"A.Still","version":"1","available":"2"}]}`,
		"winget.upgrade":  `{"results":[{"id":"x","exitCode":0,"tail":""}]}`,
		"updates.check":   `{"updates":[{"id":"u1","title":"KB1"},{"id":"u2","title":"KB2"}]}`,
		"updates.install": `{"installed":2,"resultCode":3,"rebootRequired":true,"items":[{"title":"KB1","resultCode":2},{"title":"KB2","resultCode":4}]}`,
	}}
	prog := func(n string) FixItem {
		return FixItem{ID: "program|" + n + "|1", Do: doProgram, Title: n, subject: n, version: "1"}
	}
	after := ScanView{Findings: []Finding{finding("cve", "cve:9|Still", "Still", "2")}}
	run, marks := runOn(p, after,
		FixItem{ID: "setting|firewall", Do: doSetting, subject: "firewall"}, FixItem{ID: "setting|smb1", Do: doSetting, subject: "smb1"},
		prog("Good"), prog("Unknown"), prog("Still"),
		FixItem{ID: "update|KB1", Do: doUpdate, subject: "KB1"}, FixItem{ID: "update|KB2", Do: doUpdate, subject: "KB2"}, FixItem{ID: "update|KB3", Do: doUpdate, subject: "KB3"},
		FixItem{ID: "restart|", Do: doRestart})
	if g := statuses(run); g != "ok restart ok nofix left restart error ok ok" {
		t.Errorf("statuses: %s\n%+v", g, run.Items)
	}
	if !run.Checked || !strings.Contains(run.Items[4].Note, "1 known vulnerability") {
		t.Errorf("verification: %+v", run.Items[4])
	}
	if marks["Good"] != nil || !errors.Is(marks["Unknown"], errNoUpdate) {
		t.Errorf("no-update marks: %v", marks)
	}
	count := 0
	for _, l := range p.log {
		if strings.HasPrefix(l, "winget.list") || strings.HasPrefix(l, "updates.install") {
			count++
		}
	}
	if count != 2 {
		t.Errorf("the lists are read once and updates install in one go: %v", p.log)
	}
	if last := p.log[len(p.log)-1]; !strings.HasPrefix(last, "power ") || !strings.Contains(last, `"restart"`) {
		t.Errorf("the restart comes last: %v", p.log)
	}
}

func TestFixRunInstallerFailure(t *testing.T) {
	p := &fakePC{answer: map[string]string{"winget.list": `{"packages":[{"name":"X","id":"A.X","version":"1","available":"2"}]}`,
		"winget.upgrade": fmt.Sprintf(`{"results":[{"exitCode":%d,"tail":"app in use"}]}`, 0x8A150101)}}
	run, marks := runOn(p, ScanView{}, FixItem{Do: doProgram, subject: "X", version: "1"})
	if run.Items[0].Status != "error" || !strings.Contains(run.Items[0].Note, "open on the PC") || run.Checked {
		t.Errorf("a failed installer must not count as fixed: %+v", run)
	}
	if e := marks["X"]; e == nil || errors.Is(e, errNoUpdate) {
		t.Errorf("a failure is not the same as no update: %v", e)
	}
}

func TestReplacePython(t *testing.T) {
	hits := `{"hits":[{"id":"Python.Python.3.9","version":"3.9.13"},{"id":"Python.Python.3.15","version":"3.15.3"},{"id":"Python.Python.3.16","version":"3.16.0a3"},{"id":"Python.Python.3.14","version":"3.14.9"}]}`
	item := FixItem{Do: doReplace, subject: "Python 3.4.3", version: "3.4.3150"}
	p := &fakePC{answer: map[string]string{"app.search": hits}}
	run, _ := runOn(p, ScanView{}, item)
	if run.Items[0].Status != "ok" || !strings.Contains(strings.Join(p.log, "\n"), `winget.install {"id":"Python.Python.3.15"}`) || !strings.Contains(p.log[2], `"Python 3.4.3"`) {
		t.Errorf("%+v\n%v", run.Items, p.log)
	}
	p = &fakePC{answer: map[string]string{"app.search": hits}, fail: map[string]error{"winget.install": errors.New("no internet")}}
	run, _ = runOn(p, ScanView{}, item)
	for _, l := range p.log {
		if strings.HasPrefix(l, "software.uninstall") {
			t.Error("the old Python must stay when the new one could not be installed")
		}
	}
	if run.Items[0].Status != "error" {
		t.Errorf("%+v", run.Items)
	}
}
