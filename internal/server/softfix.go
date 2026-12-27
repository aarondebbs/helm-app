package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// handleUpdateSoftware updates one program on one PC so that the CVEs found in it go away. It never takes a command
// from the browser: Windows looks the program up in winget's own list of available upgrades, Linux looks it up in the
// pending package updates. If the vendor has not published a newer version the answer says so plainly.
// The console itself uses the fix runs in fixrun.go, which do not hold a request open.
func (s *Server) handleUpdateSoftware(w http.ResponseWriter, r *http.Request, sess *session) {
	id := r.PathValue("id")
	var req struct {
		Software string `json:"software"`
	}
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Software) == "" {
		writeErr(w, 400, "software is required")
		return
	}
	d, ok := s.st.device(id)
	if !ok || !d.Approved {
		writeErr(w, 404, "no such device")
		return
	}
	if _, err := s.updater(d, sess.User).update(req.Software, ""); err != nil {
		s.markNoFix(id, req.Software, err)
		writeErr(w, 409, plainError(err.Error()))
		return
	}
	s.markNoFix(id, req.Software, nil)
	s.record(r, "update_software", id, req.Software)
	remaining, rescanned := s.recheck(id, req.Software)
	writeJSON(w, 200, map[string]any{"ok": true, "rescanned": rescanned, "remaining": remaining})
}

var errNoUpdate = errors.New("no update published")

// noFixFor is how long "no update published" is believed before an update is offered and tried again.
const noFixFor = 7 * 24 * time.Hour

// markNoFix remembers that a program has no newer version, or forgets it after a successful update.
func (s *Server) markNoFix(id, software string, err error) {
	if err != nil && !errors.Is(err, errNoUpdate) {
		return
	}
	s.db.update(func(x *dbData) {
		if err == nil {
			delete(x.NoFix, id+"|"+software)
			return
		}
		if x.NoFix == nil {
			x.NoFix = map[string]time.Time{}
		}
		x.NoFix[id+"|"+software] = time.Now().UTC()
	})
}

// recheck rescans the PC and waits (up to four minutes) so the answer can say whether the vulnerabilities in the
// program are really gone, not just that an installer ran.
func (s *Server) recheck(id, software string) (remaining int, rescanned bool) {
	v, ok := s.rescan(id, "recheck", 4*time.Minute)
	if !ok {
		return 0, false
	}
	for _, f := range v.Findings {
		if f.Kind == "cve" && f.Software == software && !f.Accepted {
			remaining++
		}
	}
	return remaining, true
}

// rescan starts a scan that begins now, waits for it and returns what it found.
func (s *Server) rescan(id, actor string, max time.Duration) (ScanView, bool) {
	deadline := time.Now().Add(max)
	started := time.Now().UTC()
	for s.startScan(id, actor) != nil { // offline for a moment, or an older scan is still running
		if time.Now().After(deadline) {
			return ScanView{}, false
		}
		time.Sleep(3 * time.Second)
		started = time.Now().UTC()
	}
	for time.Now().Before(deadline) {
		var st string
		var fin time.Time
		s.db.view(func(x *dbData) {
			if sc := x.Scans[id]; sc != nil {
				st, fin = sc.Status, sc.Finished
			}
		})
		if st != "running" && !fin.Before(started) {
			if st == "failed" {
				return ScanView{}, false
			}
			return s.scanView(id)
		}
		time.Sleep(time.Second)
	}
	return ScanView{}, false
}

// matchingUpdates returns the pending updates that belong to the named program: the package itself and its
// sub-packages (openssl, openssl-libs, ...). Comparison ignores case.
func matchingUpdates(ups []Patch, name string) []Patch {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return nil
	}
	var out []Patch
	for _, u := range ups {
		id, title := strings.ToLower(u.ID), strings.ToLower(u.Title)
		switch {
		case id == want, strings.HasPrefix(id, want+"-"), strings.HasPrefix(id, want+"."), strings.HasPrefix(id, want+":"):
			out = append(out, u)
		case strings.HasPrefix(title, want+" "):
			out = append(out, u)
		}
	}
	return out
}

type wingetPkg struct {
	Name      string `json:"name"`
	ID        string `json:"id"`
	Version   string `json:"version"`
	Available string `json:"available"`
}

// softUpdater updates programs on one PC. It asks the PC for its lists of available updates once, so fixing twenty
// programs does not refresh them twenty times.
type softUpdater struct {
	goos    string
	call    func(name string, args any) (json.RawMessage, error)
	pkgs    []wingetPkg
	ups     []Patch
	gotPkgs bool
	gotUps  bool
}

func (s *Server) updater(d Device, actor string) *softUpdater {
	return &softUpdater{goos: s.deviceOS(d.ID), call: func(name string, args any) (json.RawMessage, error) {
		return s.callPatient(d.ID, name, args, actor)
	}}
}

// callPatient is callCmd for work that must take its turn: a PC installs one thing at a time, so when it is busy with
// another install or update this waits a few minutes for it.
func (s *Server) callPatient(id, name string, args any, actor string) (json.RawMessage, error) {
	var raw json.RawMessage
	if args != nil {
		raw, _ = json.Marshal(args)
	}
	for try := 0; ; try++ {
		out, err := s.callCmd(id, name, raw, actor)
		if err == nil || try >= 30 || !strings.Contains(err.Error(), "already running on this") {
			return out, err
		}
		time.Sleep(10 * time.Second)
	}
}

// update updates one program by the route that suits the operating system. restart tells that the update finishes
// only after a restart.
func (u *softUpdater) update(name, version string) (restart bool, err error) {
	switch u.goos {
	case "linux":
		return u.linux(name)
	case "darwin":
		return u.mac(name)
	}
	return u.winget(name, version)
}

func (u *softUpdater) pending() ([]Patch, error) {
	if u.gotUps {
		return u.ups, nil
	}
	raw, err := u.call("updates.check", nil)
	if err != nil {
		return nil, err
	}
	var res struct {
		Updates []Patch `json:"updates"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return nil, errors.New("unexpected answer from the update check")
	}
	u.ups, u.gotUps = res.Updates, true
	return u.ups, nil
}

// install installs pending system updates and reads the result: an update that failed is an error here, not a success.
func (u *softUpdater) install(ups []Patch) (restart bool, err error) {
	ids := make([]string, 0, len(ups))
	for _, p := range ups {
		ids = append(ids, p.ID)
	}
	raw, err := u.call("updates.install", map[string]any{"ids": ids, "reboot": false})
	if err != nil {
		return false, err
	}
	var res struct {
		Installed      int  `json:"installed"`
		ResultCode     int  `json:"resultCode"`
		RebootRequired bool `json:"rebootRequired"`
		Items          []struct {
			Title      string `json:"title"`
			ResultCode int    `json:"resultCode"`
		} `json:"items"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return false, errors.New("unexpected answer from the installer")
	}
	var bad []string
	for _, it := range res.Items {
		if it.ResultCode >= 4 { // Windows Update: 2 installed, 3 with errors, 4 failed, 5 aborted
			bad = append(bad, it.Title)
		}
	}
	if len(bad) > 0 {
		return res.RebootRequired, fmt.Errorf("%s could not be installed: %s", plural(len(bad), "update"), strings.Join(bad, "; "))
	}
	if res.ResultCode >= 4 {
		return res.RebootRequired, errors.New("the PC reported that the installation failed")
	}
	return res.RebootRequired, nil
}

func (u *softUpdater) linux(pkg string) (bool, error) {
	ups, err := u.pending()
	if err != nil {
		return false, err
	}
	if m := matchingUpdates(ups, pkg); len(m) > 0 {
		return u.install(m)
	}
	return false, fmt.Errorf("%w: no newer version of %s is available from this system's package sources; the fix may need a different repository or a newer OS release", errNoUpdate, pkg)
}

// mac fixes a program on a Mac: through Homebrew when the program came from there, otherwise through Apple's own
// updates (Safari, macOS itself and other Apple software). Apps installed by other means update themselves.
func (u *softUpdater) mac(name string) (bool, error) {
	restart, err := u.winget(name, "") // on a Mac this slot is Homebrew
	if err == nil {
		return restart, nil
	}
	brewMissing := strings.Contains(err.Error(), "Homebrew is not installed")
	if !errors.Is(err, errNoUpdate) && !brewMissing {
		return false, err
	}
	lookup := name
	if l := strings.ToLower(name); l == "macos" || l == "mac os x" || l == "os x" {
		lookup = "macOS"
	}
	ups, err := u.pending()
	if err != nil {
		return false, err
	}
	if m := matchingUpdates(ups, lookup); len(m) > 0 {
		return u.install(m)
	}
	return false, fmt.Errorf("%w: %s is not managed by Homebrew and Apple has no update for it. Update it with its own updater or the App Store, or remove it", errNoUpdate, name)
}

func (u *softUpdater) winget(name, version string) (bool, error) {
	if !u.gotPkgs {
		raw, err := u.call("winget.list", nil)
		if err != nil {
			return false, err
		}
		var list struct {
			Packages []wingetPkg `json:"packages"`
		}
		if json.Unmarshal(raw, &list) != nil && json.Unmarshal(raw, &list.Packages) != nil {
			return false, errors.New("unexpected answer from winget")
		}
		u.pkgs, u.gotPkgs = list.Packages, true
	}
	p := pickPackage(u.pkgs, name, version, u.goos == "darwin")
	if p == nil && hasUpgrade(u.pkgs, name, version, u.goos == "darwin") {
		return false, errors.New("a newer version exists, but winget did not show its full name. Update it from the Updates page of this PC")
	}
	if p == nil {
		return false, fmt.Errorf("%w: winget has no newer version of %s", errNoUpdate, name)
	}
	raw, err := u.call("winget.upgrade", map[string]any{"ids": []string{p.ID}})
	if err != nil {
		return false, err
	}
	var res struct {
		Results []struct {
			ExitCode int64  `json:"exitCode"`
			Tail     string `json:"tail"`
		} `json:"results"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return false, errors.New("unexpected answer from the update")
	}
	restart := false
	for _, r := range res.Results {
		again, err := wingetOutcome(uint32(r.ExitCode), r.Tail)
		if err != nil {
			return false, err
		}
		restart = restart || again
	}
	return restart, nil
}

// pickPackage finds the package that belongs to a program in the list of available upgrades. The exact name wins. After
// that only a name winget cut short, or the same name with another version or architecture in it, counts: "Git" must
// never be updated for "Git Extensions", nor Python 3.12 for Python 3.4.
func pickPackage(list []wingetPkg, name, version string, loose bool) *wingetPkg {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return nil
	}
	ok := func(p wingetPkg) bool { return p.ID != "" && p.Available != "" && !strings.Contains(p.ID, "…") }
	for i, p := range list {
		if ok(p) && strings.ToLower(p.Name) == want {
			return &list[i]
		}
	}
	for i, p := range list {
		n := strings.ToLower(p.Name)
		if !ok(p) {
			continue
		}
		if cut, short := strings.CutSuffix(n, "…"); short && len(cut) >= 8 && strings.HasPrefix(want, cut) {
			return &list[i]
		}
		if loose && (strings.HasPrefix(want, n+" ") || strings.HasPrefix(n, want+" ")) {
			return &list[i]
		}
		if k := softwareKey(name); k != "" && k == softwareKey(p.Name) && (version == "" || cmpVer(cleanVersion(version), cleanVersion(p.Version)) == 0) {
			return &list[i]
		}
	}
	return nil
}

// hasUpgrade says whether a newer version is listed at all, also when winget cut its id short and it cannot be started.
func hasUpgrade(list []wingetPkg, name, version string, loose bool) bool {
	full := make([]wingetPkg, len(list))
	for i, p := range list {
		p.ID = strings.ReplaceAll(p.ID, "…", "")
		full[i] = p
	}
	return pickPackage(full, name, version, loose) != nil
}

// winget goes on without a source it cannot reach and only says so in a line that ends with the source's name, in the
// language of the PC. A list made that way does not show what is missing.
var reSourceFailed = regexp.MustCompile(`[:：]\s*winget\b`)

// parseUpgrades reads the answer to "winget.list". ok is false when the list may be incomplete.
func parseUpgrades(raw json.RawMessage) (list []wingetPkg, ok bool) {
	var res struct {
		Packages []wingetPkg `json:"packages"`
		ExitCode int64       `json:"exitCode"`
		Raw      string      `json:"raw"`
	}
	if json.Unmarshal(raw, &res) != nil || reSourceFailed.MatchString(res.Raw) {
		return nil, false
	}
	switch uint32(res.ExitCode) {
	case 0, 0x8A150014, 0x8A15002B: // nothing to upgrade is an answer too
		return res.Packages, true
	}
	return nil, false
}

// noUpgrade reports that this scan looked for a newer version of a program and there is none for this PC.
func (sc *Scan) noUpgrade(goos string, sw SoftwareItem) bool {
	name := sw.Name
	switch goos {
	case "windows":
		return sc.HaveUpgrades && !hasUpgrade(sc.Upgrades, name, sw.Version, false)
	case "linux":
		return sc.HavePatches && len(matchingUpdates(sc.Patches, name)) == 0
	case "darwin":
		if l := strings.ToLower(name); l == "macos" || l == "mac os x" || l == "os x" {
			name = "macOS"
		}
		return sc.HaveUpgrades && sc.HavePatches && !hasUpgrade(sc.Upgrades, name, "", true) && len(matchingUpdates(sc.Patches, name)) == 0
	}
	return false
}

// wingetOutcome turns winget's exit code into a plain answer.
func wingetOutcome(code uint32, tail string) (restart bool, err error) {
	switch code {
	case 0:
		return false, nil
	case 0x8A150109, 0x8A15010B, 3010, 1641: // finishes after a restart
		return true, nil
	case 0x8A15002B, 0x8A15004F: // no applicable upgrade; not newer than what is installed
		return false, fmt.Errorf("%w: winget has no newer version that fits this PC", errNoUpdate)
	case 0x8A15008E:
		return false, errors.New("the new version uses a different installer, so the program has to be removed and installed again")
	case 0x8A150101, 0x8A150103, 0x8A150111:
		return false, errors.New("the program is open on the PC. Close it there and try again")
	case 0x8A150102:
		return false, errors.New("another installation is running on the PC. Try again in a few minutes")
	case 0x8A150105:
		return false, errors.New("the PC's disk is full")
	case 0x8A150107:
		return false, errors.New("the PC has no internet connection")
	case 0x8A15010A:
		return false, errors.New("the PC has to restart before this can be installed. Restart it and try again")
	case 0x8A15010C:
		return false, errors.New("someone at the PC cancelled the installation")
	case 0x8A15010F:
		return false, errors.New("a policy on the PC does not allow this installation")
	}
	msg := fmt.Sprintf("the installer failed (code 0x%X)", code)
	if t := firstLine(lastLine(tail), 200); t != "" {
		msg += ": " + t
	}
	return false, errors.New(msg)
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return strings.TrimSpace(s[strings.LastIndexByte(s, '\n')+1:])
}

// patchVulnerablePrograms updates every program with an open, fixable vulnerability on a PC. Programs already known
// to have no published update are skipped, and a run is capped so one PC cannot hold the window for hours.
func (s *Server) patchVulnerablePrograms(d Device) (done int, notes []string) {
	v, ok := s.scanView(d.ID)
	if !ok {
		return 0, nil
	}
	u := s.updater(d, "patch-window")
	seen := map[string]bool{}
	for _, f := range v.Findings {
		if f.Step == nil || f.Step.Do != doProgram || f.Accepted || seen[f.Software] {
			continue
		}
		seen[f.Software] = true
		if len(seen) > 8 {
			break
		}
		_, err := u.update(f.Software, f.Version)
		s.markNoFix(d.ID, f.Software, err)
		switch {
		case err == nil:
			done++
		case errors.Is(err, errNoUpdate):
			notes = append(notes, f.Software+": no update published")
		default:
			notes = append(notes, f.Software+": "+plainError(err.Error()))
		}
	}
	return done, notes
}
