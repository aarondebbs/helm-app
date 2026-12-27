package server

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"helm/internal/proto"
)

const parserReport = "At C:\\ProgramData\\Helm\\tmp\\s-dnvub5t393vc.ps1:153 char:11\n+   if (\"$v2\" -eq 'Enabled') { Add-Check 'ps2' 'PowerShell 2.0 disabled ...\n+           ~~~~~~~~~~~~~~~~~~~\nThe string is missing the terminator: \".\n    + CategoryInfo          : ParserError: (:) [], ParentContainsErrorRecordException\n    + FullyQualifiedErrorId : TerminatorExpectedAtEndOfString"

func TestPlainErrors(t *testing.T) {
	runtime := "Get-HotFix : Cannot find the requested\r\nhotfix on the computer.\r\nAt C:\\ProgramData\\Helm\\tmp\\s-1.ps1:3 char:1\r\n+ Get-HotFix -Id x\r\n+ ~~~~~~~~\r\n    + CategoryInfo          : ObjectNotFound: (:) [Get-HotFix], ArgumentException\r\n    + FullyQualifiedErrorId : GetHotFixNoEntriesFound"
	for in, want := range map[string]string{
		parserReport:                                   parserText,
		runtime:                                        "Cannot find the requested hotfix on the computer.",
		"timed out waiting for the agent":              "The PC took too long to answer. It may be busy or asleep.",
		"Exception from HRESULT: 0x80072EE2":           "The PC could not reach Microsoft's update servers. Check its internet connection.",
		"winget is not installed on this PC":           "winget is not installed on this PC",
		"  the program is open on the PC. Close it.\n": "the program is open on the PC. Close it.",
	} {
		if got := plainError(in); got != want {
			t.Errorf("%.40q: got %q, want %q", in, got, want)
		}
	}
	for _, s := range []string{plainError(parserReport), scanError("scan.config", parserReport)} {
		if strings.Contains(s, "ps1") || strings.Contains(s, "~") || strings.Contains(s, "scan.") {
			t.Errorf("still technical: %q", s)
		}
	}
}

// A scan stored by an older server shows readable errors too, and keeps the report for the details.
func TestOldScanErrorsAreTidied(t *testing.T) {
	s := &Server{}
	sc := &Scan{Errors: []string{"scan.software: " + parserReport, "scan.config: timed out"}}
	stored := sc.Errors
	v := s.computeFindings(sc)
	if v.Errors[0] != "Installed programs: "+parserText || !strings.HasPrefix(v.Errors[1], "Settings: The PC took too long") {
		t.Errorf("errors: %q", v.Errors)
	}
	if len(v.ErrorDetails) != 2 || !strings.Contains(v.ErrorDetails[0], "TerminatorExpected") {
		t.Errorf("details: %q", v.ErrorDetails)
	}
	if !strings.HasPrefix(stored[0], "scan.software: At C:") {
		t.Error("the stored scan must not change while it is only read")
	}
	if again := s.computeFindings(sc); again.Errors[0] != v.Errors[0] {
		t.Errorf("a second look changes the text: %q", again.Errors[0])
	}
}

func TestHubTidiesErrors(t *testing.T) {
	h := &Hub{jobs: map[string]*Job{"j": {ID: "j", Status: "running", done: make(chan struct{})}}}
	h.finish("j", parserReport, nil)
	if j := h.jobs["j"]; j.Err != parserText || j.ErrRaw != parserReport {
		t.Errorf("%q / %q", j.Err, j.ErrRaw)
	}
	if got := errorRaw(jobError{"short", "long"}); got != "long" {
		t.Error(got)
	}
}

// What nobody publishes an update for is shown but does not lower the score.
func TestNoUpdateIsNotScored(t *testing.T) {
	s := &Server{cve: newCVEEngine(t.TempDir(), nil)}
	s.cve.products["7-zip:7-zip"] = &cveProduct{Fetched: time.Now(), CVEs: []CVERec{{ID: "CVE-1", Score: 9.8, Sev: "critical", KEV: true, R: []CPERange{{Ver: "*", EE: "23.0"}}}}}
	soft := []SoftwareItem{{Name: "7-Zip 22.01 (x64)", Version: "22.01"}}
	scan := func(ups []wingetPkg, have bool) ScanView {
		return s.computeFindings(&Scan{Software: soft, Upgrades: ups, HaveUpgrades: have, HaveSoftware: true, HavePatches: true})
	}
	// this server has no device list, so test the lookup and the score apart
	unknown := scan(nil, false)
	if unknown.Score != 80 || unknown.Findings[0].Unscored {
		t.Errorf("when it is not known, it counts: %d %+v", unknown.Score, unknown.Findings)
	}
	up := []wingetPkg{{Name: "7-Zip 22.01 (x64)", ID: "7zip.7zip", Version: "22.01", Available: "24.09"}}
	cut := []wingetPkg{{Name: "7-Zip 22.01 (x64)", ID: "7zip.7z…", Version: "22.01", Available: "24.09"}}
	other := []wingetPkg{{Name: "Git", ID: "Git.Git", Version: "2.1", Available: "2.2"}}
	for _, c := range []struct {
		goos string
		sc   Scan
		none bool
	}{
		{"windows", Scan{Upgrades: up, HaveUpgrades: true}, false},
		{"windows", Scan{Upgrades: cut, HaveUpgrades: true}, false},
		{"windows", Scan{Upgrades: other, HaveUpgrades: true}, true},
		{"windows", Scan{HaveUpgrades: true}, true},
		{"windows", Scan{Upgrades: other}, false}, // winget did not answer
		{"linux", Scan{HavePatches: true, Patches: []Patch{{ID: "7-zip 22.01 (x64)"}}}, false},
		{"linux", Scan{HavePatches: true}, true},
		{"linux", Scan{}, false},
		{"darwin", Scan{HaveUpgrades: true, HavePatches: true}, true},
		{"darwin", Scan{HavePatches: true}, false},
	} {
		if got := c.sc.noUpgrade(c.goos, soft[0]); got != c.none {
			t.Errorf("%s %+v: none=%v", c.goos, c.sc.Upgrades, got)
		}
	}
}

func TestParseUpgrades(t *testing.T) {
	for in, ok := range map[string]bool{
		`{"packages":[{"name":"Git","id":"Git.Git","available":"2"}],"exitCode":0,"raw":"Name Id\nGit Git.Git 1 2 winget"}`: true,
		`{"packages":[],"exitCode":2316632084,"raw":"No installed package found matching input criteria."}`:                 true,
		`{"packages":[],"exitCode":0,"raw":"Failed when searching source; results will not be included: winget"}`:           false,
		`{"packages":[],"exitCode":2316632079,"raw":""}`:                                                                    false,
		`nonsense`: false,
	} {
		if _, got := parseUpgrades(json.RawMessage(in)); got != ok {
			t.Errorf("%s: %v", in, got)
		}
	}
}

func TestScoreLeavesOutWhatHasNoUpdate(t *testing.T) {
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_ = st.update(func(d *data) error {
		d.Devices["d1"] = &Device{ID: "d1", Approved: true, Hello: &proto.Hello{OS: "windows"}}
		return nil
	})
	s := &Server{st: st, cve: newCVEEngine(t.TempDir(), nil)}
	bad := []CVERec{{ID: "CVE-1", Score: 9.8, Sev: "critical", R: []CPERange{{Ver: "*", EE: "23.0"}}}}
	s.cve.products["7-zip:7-zip"] = &cveProduct{Fetched: time.Now(), CVEs: bad}
	s.cve.products["python:python"] = &cveProduct{Fetched: time.Now(), CVEs: bad}
	view := func(sw SoftwareItem, ups ...wingetPkg) (ScanView, Finding) {
		v := s.computeFindings(&Scan{DeviceID: "d1", Software: []SoftwareItem{sw}, HaveSoftware: true, Upgrades: ups, HaveUpgrades: true})
		if len(v.Findings) != 1 {
			t.Fatalf("findings of %s: %+v", sw.Name, v.Findings)
		}
		return v, v.Findings[0]
	}
	zip := SoftwareItem{Name: "7-Zip 22.01 (x64)", Version: "22.01"}
	v, f := view(zip)
	if v.Score != 100 || !f.Unscored || v.Counts["critical"] != 1 || f.Step == nil || f.Step.Do != doRemove {
		t.Errorf("no update: score %d, counts %v, %+v", v.Score, v.Counts, f)
	}
	v, f = view(zip, wingetPkg{Name: zip.Name, ID: "7zip.7zip", Version: "22.01", Available: "24.09"})
	if v.Score != 88 || f.Unscored || f.Step == nil || f.Step.Do != doProgram {
		t.Errorf("with an update: score %d, %+v", v.Score, f)
	}
	v, f = view(SoftwareItem{Name: "Python 3.4.3", Version: "3.4.3150"})
	if v.Score != 88 || f.Unscored || f.Step == nil || f.Step.Do != doReplace {
		t.Errorf("an old Python can be replaced, so it counts: score %d, %+v", v.Score, f)
	}
}
