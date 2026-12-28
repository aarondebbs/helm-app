package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"helm/internal/proto"
)

// Self management. When the plan of this PC allows it, the agent looks after the PC without being told each time:
// it installs updates inside the maintenance window, applies the safe one-click fixes, removes active malware,
// quarantines what scans find, cuts the PC off the network on a strong sign of an attack, and keeps apps and key services
// healthy. The rules (a proto.SelfPolicy) arrive from the server and are kept on disk, so in "local" mode all of
// this keeps going while the server cannot be reached; in "connected" mode it only runs while the PC is online.
// Everything it does is reported to the server, and queued on the PC while the server is out of reach.

const (
	selfTickEvery   = 2 * time.Minute
	selfFixScanGap  = 6 * time.Hour
	selfFixRetry    = 24 * time.Hour
	selfEDREvery    = 10 * time.Minute
	selfAVEvery     = 30 * time.Minute
	selfIsoCooldown = 6 * time.Hour
	selfIsoMinutes  = 120
	selfMaxPending  = 200
)

type selfState struct {
	UpdatesDay string               `json:"updatesDay,omitempty"`
	UpkeepDay  string               `json:"upkeepDay,omitempty"`
	ScanDay    string               `json:"scanDay,omitempty"`
	FixScanAt  time.Time            `json:"fixScanAt,omitempty"`
	FixTried   map[string]time.Time `json:"fixTried,omitempty"`
	EDRAt      time.Time            `json:"edrAt,omitempty"`
	AVAt       time.Time            `json:"avAt,omitempty"`
	IsoAt      time.Time            `json:"isoAt,omitempty"`
}

type selfEngine struct {
	mu      sync.Mutex // guards pol, st, pending
	pol     proto.SelfPolicy
	st      selfState
	pending []proto.SelfEvent
	run     sync.Mutex // one pass at a time
	wake    chan struct{}
}

func newSelfEngine() *selfEngine { return &selfEngine{wake: make(chan struct{}, 1)} }

func (a *Agent) selfPath(name string) string { return filepath.Join(a.cfg.DataDir, name) }

func (a *Agent) selfLoad() {
	e := a.self
	e.mu.Lock()
	defer e.mu.Unlock()
	if b, err := os.ReadFile(a.selfPath("self-policy.json")); err == nil {
		_ = json.Unmarshal(b, &e.pol)
	}
	if b, err := os.ReadFile(a.selfPath("self-state.json")); err == nil {
		_ = json.Unmarshal(b, &e.st)
	}
	if b, err := os.ReadFile(a.selfPath("self-events.json")); err == nil {
		_ = json.Unmarshal(b, &e.pending)
	}
}

func (a *Agent) selfWrite(name string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	_ = os.MkdirAll(a.cfg.DataDir, 0o700)
	tmp := a.selfPath(name) + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, a.selfPath(name))
	}
}

// setPolicy is called when the server sends the rules of this PC's plan.
func (a *Agent) setPolicy(p proto.SelfPolicy) {
	if p.Mode != "local" && p.Mode != "connected" {
		p.Mode = "local"
	}
	if p.Hours < 1 || p.Hours > 12 {
		p.Hours = 4
	}
	if p.StartHour < 0 || p.StartHour > 23 {
		p.StartHour = 2
	}
	e := a.self
	e.mu.Lock()
	e.pol = p
	e.mu.Unlock()
	a.selfWrite("self-policy.json", p)
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

func (a *Agent) selfPolicy() proto.SelfPolicy {
	a.self.mu.Lock()
	defer a.self.mu.Unlock()
	return a.self.pol
}

func (a *Agent) selfSave(f func(*selfState)) {
	e := a.self
	e.mu.Lock()
	f(&e.st)
	st := e.st
	e.mu.Unlock()
	a.selfWrite("self-state.json", st)
}

func (a *Agent) selfState() selfState {
	a.self.mu.Lock()
	defer a.self.mu.Unlock()
	st := a.self.st
	st.FixTried = map[string]time.Time{}
	for k, v := range a.self.st.FixTried {
		st.FixTried[k] = v
	}
	return st
}

// selfEmit records something self management did.
func (a *Agent) selfEmit(kind string, ok bool, detail string) {
	a.emit(proto.SelfEvent{Kind: kind, OK: ok, Detail: detail})
}

func (a *Agent) emit(ev proto.SelfEvent) {
	ev.At, ev.Detail = time.Now().Unix(), firstLines(ev.Detail, 400)
	e := a.self
	e.mu.Lock()
	e.pending = append(e.pending, ev)
	if len(e.pending) > selfMaxPending {
		e.pending = e.pending[len(e.pending)-selfMaxPending:]
	}
	p := append([]proto.SelfEvent(nil), e.pending...)
	e.mu.Unlock()
	a.selfWrite("self-events.json", p)
	a.log.Printf("on its own: %s: %s", ev.Kind, ev.Detail)
	a.selfFlush()
}

// selfFlush sends the queued events when the server is reachable.
func (a *Agent) selfFlush() {
	if !a.connected() {
		return
	}
	e := a.self
	e.mu.Lock()
	if len(e.pending) == 0 {
		e.mu.Unlock()
		return
	}
	batch := e.pending
	if len(batch) > 50 {
		batch = batch[:50]
	}
	rest := append([]proto.SelfEvent(nil), e.pending[len(batch):]...)
	sent := append([]proto.SelfEvent(nil), batch...)
	e.pending = rest
	e.mu.Unlock()
	a.sendFrame(proto.Frame{T: proto.TSelf, Data: mustJSON(sent)})
	a.selfWrite("self-events.json", rest)
}

func (a *Agent) connected() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.conn != nil
}

// selfLoop is started once and lives as long as the agent, across reconnects.
func (a *Agent) selfLoop(ctx context.Context) {
	a.selfLoad()
	select {
	case <-ctx.Done():
		return
	case <-time.After(90 * time.Second):
	}
	for {
		a.selfTick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-a.self.wake:
		case <-time.After(selfTickEvery):
		}
	}
}

func (a *Agent) selfTick(ctx context.Context) {
	a.selfFlush()
	p := a.selfPolicy()
	if !p.Enabled || (p.Mode != "local" && !a.connected()) {
		return
	}
	if !a.self.run.TryLock() {
		return
	}
	defer a.self.run.Unlock()
	rmm, av, edr := inList(p.Modules, "rmm"), inList(p.Modules, "av"), inList(p.Modules, "edr")
	step := func(name string, fn func()) {
		defer func() {
			if r := recover(); r != nil {
				a.log.Printf("self management %s: panic: %v", name, r)
			}
		}()
		if ctx.Err() == nil {
			fn()
		}
	}
	if p.Updates && rmm {
		step("updates", func() { a.selfUpdates(ctx, p) })
	}
	if p.Fixes && rmm {
		step("fixes", func() { a.selfFixes(ctx, p) })
	}
	if p.Threats && av {
		step("malware", func() { a.selfMalware(ctx) })
	}
	if p.Threats && edr {
		step("edr", func() { a.selfEDR(ctx) })
	}
	if p.Upkeep && rmm {
		step("upkeep", func() { a.selfUpkeep(ctx) })
	}
}

func inList(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// call runs one of the agent's own commands, the same code the console triggers.
func (a *Agent) selfCall(ctx context.Context, name string, args any) (json.RawMessage, error) {
	h := a.handlers()[name]
	if h == nil {
		return nil, fmt.Errorf("unknown command %q", name)
	}
	var raw json.RawMessage
	if args != nil {
		raw = mustJSON(args)
	}
	c := &cmdCtx{a: a, id: "self", args: raw, progress: func(string) {}, pct: func(int, string) {}}
	out, err := h(ctx, c)
	if err != nil {
		return nil, err
	}
	switch v := out.(type) {
	case nil:
		return json.RawMessage("null"), nil
	case json.RawMessage:
		return v, nil
	}
	return mustJSON(out), nil
}

// ---- updates ----

// inSelfWindow reports whether t is inside the maintenance window, including one that runs past midnight.
func inSelfWindow(p proto.SelfPolicy, t time.Time) bool {
	if len(p.Days) == 0 || p.Hours < 1 {
		return false
	}
	for back := 0; back <= 1; back++ {
		day := t.AddDate(0, 0, -back)
		start := time.Date(day.Year(), day.Month(), day.Day(), p.StartHour, 0, 0, 0, t.Location())
		if t.Before(start) || !t.Before(start.Add(time.Duration(p.Hours)*time.Hour)) {
			continue
		}
		for _, d := range p.Days {
			if d == int(day.Weekday()) {
				return true
			}
		}
	}
	return false
}

type selfPatch struct {
	ID         string   `json:"id"`
	Severity   string   `json:"severity"`
	Categories []string `json:"categories"`
}

func selfSecurityPatch(p selfPatch) bool {
	switch strings.ToLower(p.Severity) {
	case "critical", "important":
		return true
	}
	for _, c := range p.Categories {
		if strings.Contains(strings.ToLower(c), "security") {
			return true
		}
	}
	return false
}

func (a *Agent) selfUpdates(ctx context.Context, p proto.SelfPolicy) {
	now := time.Now()
	today := now.Format("2006-01-02")
	if a.selfState().UpdatesDay == today || !inSelfWindow(p, now) {
		return
	}
	raw, err := a.selfCall(ctx, "updates.check", nil)
	if err != nil {
		if !strings.Contains(err.Error(), "already running") { // busy: try again at the next pass
			a.selfSave(func(s *selfState) { s.UpdatesDay = today })
			a.selfEmit("updates", false, "Could not check for updates: "+err.Error())
		}
		return
	}
	a.selfSave(func(s *selfState) { s.UpdatesDay = today })
	var res struct {
		Updates []selfPatch `json:"updates"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return
	}
	var ids []string
	for _, u := range res.Updates {
		if !p.SecurityOnly || selfSecurityPatch(u) {
			ids = append(ids, u.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	out, err := a.selfCall(ctx, "updates.install", map[string]any{"ids": ids, "reboot": p.Reboot})
	if err != nil {
		a.selfEmit("updates", false, fmt.Sprintf("Installing %d update(s) failed: %v", len(ids), err))
		return
	}
	detail := fmt.Sprintf("Installed %d update(s).", len(ids))
	var r struct {
		RebootRequired bool `json:"rebootRequired"`
	}
	if json.Unmarshal(out, &r) == nil && r.RebootRequired {
		if p.Reboot {
			detail += " Restarting to finish."
		} else {
			detail += " A restart is needed (restarts are off for this plan)."
		}
	}
	a.selfEmit("updates", true, detail)
}

// ---- fixes ----

func (a *Agent) selfFixes(ctx context.Context, p proto.SelfPolicy) {
	st := a.selfState()
	if time.Since(st.FixScanAt) < selfFixScanGap {
		return
	}
	a.selfSave(func(s *selfState) { s.FixScanAt = time.Now() })
	raw, err := a.selfCall(ctx, "scan.config", nil)
	if err != nil {
		return
	}
	var res struct {
		Checks []struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Status string `json:"status"`
		} `json:"checks"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return
	}
	goos := helloOS()
	done := 0
	for _, c := range res.Checks {
		if c.Status != "fail" || !proto.AutoFixOn(goos, c.ID) || (len(p.FixIDs) > 0 && !inList(p.FixIDs, c.ID)) {
			continue
		}
		if time.Since(st.FixTried[c.ID]) < selfFixRetry {
			continue
		}
		a.selfSave(func(s *selfState) {
			if s.FixTried == nil {
				s.FixTried = map[string]time.Time{}
			}
			s.FixTried[c.ID] = time.Now()
		})
		if _, err := a.selfCall(ctx, "fix.apply", map[string]string{"id": c.ID}); err != nil {
			a.selfEmit("fixes", false, fmt.Sprintf("Could not fix \"%s\": %v", c.Title, err))
		} else {
			a.selfEmit("fixes", true, fmt.Sprintf("Fixed \"%s\".", c.Title))
		}
		if done++; done >= 3 { // a few at a time
			return
		}
	}
}

// ---- threats ----

func (a *Agent) selfMalware(ctx context.Context) {
	st := a.selfState()
	switch runtime.GOOS {
	case "windows":
		if time.Since(st.AVAt) < selfAVEvery {
			return
		}
		a.selfSave(func(s *selfState) { s.AVAt = time.Now() })
		out, err := secPS(ctx, 10*time.Minute, `$ErrorActionPreference='SilentlyContinue'
$t=@(Get-MpThreat | Where-Object { $_.IsActive })
if($t.Count -gt 0){ $n=($t | ForEach-Object { $_.ThreatName } | Select-Object -First 5) -join ', '; Remove-MpThreat; "$($t.Count)|$n" } else { "0|" }`)
		if err != nil {
			return
		}
		cnt, names, _ := strings.Cut(strings.TrimSpace(lastLine(out)), "|")
		if n, _ := strconv.Atoi(cnt); n > 0 {
			a.selfEmit("threats", true, fmt.Sprintf("Removed %d active threat(s): %s", n, names))
		}
	default:
		today := time.Now().Format("2006-01-02")
		if st.ScanDay == today || time.Now().Hour() < 1 || time.Now().Hour() >= 6 || !haveBin("clamscan") {
			return
		}
		a.selfSave(func(s *selfState) { s.ScanDay = today })
		raw, err := a.selfCall(ctx, "av.scan", map[string]any{"kind": "quick", "quarantine": true})
		if err != nil {
			a.selfEmit("threats", false, "The daily scan failed: "+err.Error())
			return
		}
		var res struct {
			Infected []string `json:"infected"`
		}
		if json.Unmarshal(raw, &res) == nil && len(res.Infected) > 0 {
			a.selfEmit("threats", true, fmt.Sprintf("The daily scan found %d infected file(s) and moved them to quarantine: %s", len(res.Infected), strings.Join(res.Infected, "; ")))
		}
	}
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexAny(s, "\r\n"); i >= 0 {
		return s[i+1:]
	}
	return s
}

// edrStrong is the bar for cutting a PC off the network on its own. One odd path is common (installers run from the
// Downloads folder), so it takes a process pretending to be a Windows one, a reverse shell, or two warning signs together.
func edrStrong(flags []string) bool {
	for _, f := range flags {
		if strings.HasPrefix(f, "named like a Windows process") || f == "looks like a reverse shell" {
			return true
		}
	}
	return len(flags) >= 2
}

func (a *Agent) selfEDR(ctx context.Context) {
	st := a.selfState()
	if time.Since(st.EDRAt) < selfEDREvery || time.Since(st.IsoAt) < selfIsoCooldown || isolationActive(a) {
		return
	}
	a.selfSave(func(s *selfState) { s.EDRAt = time.Now() })
	raw, err := a.selfCall(ctx, "edr.snapshot", nil)
	if err != nil {
		return
	}
	var snap struct {
		Processes []edrProc `json:"processes"`
	}
	if json.Unmarshal(raw, &snap) != nil {
		return
	}
	for _, pr := range snap.Processes {
		if !edrStrong(pr.Flags) {
			continue
		}
		a.selfSave(func(s *selfState) { s.IsoAt = time.Now() })
		what := fmt.Sprintf("%s (%s)", pr.Name, strings.Join(pr.Flags, "; "))
		if _, err := a.selfCall(ctx, "edr.isolate", map[string]int{"minutes": selfIsoMinutes}); err != nil {
			a.selfEmit("threats", false, "Strong sign of an attack from "+what+" but isolating the PC failed: "+err.Error())
		} else {
			a.selfEmit("threats", true, fmt.Sprintf("Isolated from the network for %d minutes after a strong sign of an attack: %s. Release it from the PC's Threat detection page once checked.", selfIsoMinutes, what))
		}
		return
	}
}

// ---- upkeep ----

var (
	winKeepServices   = []string{"mpssvc", "BFE", "WinDefend", "wscsvc", "EventLog", "Schedule", "Dnscache", "Winmgmt", "W32Time"}
	linuxKeepServices = []string{"ssh", "sshd", "cron", "crond", "chrony", "chronyd", "systemd-timesyncd", "clamav-freshclam", "fail2ban", "ufw", "tailscaled"}
	reTempSummary     = regexp.MustCompile(`^(\d+) (\d+)$`)
)

func (a *Agent) selfUpkeep(ctx context.Context) {
	now := time.Now()
	today := now.Format("2006-01-02")
	st := a.selfState()
	if st.UpkeepDay == today || now.Hour() < 1 || now.Hour() >= 6 {
		return
	}
	a.selfSave(func(s *selfState) { s.UpkeepDay = today })
	var did []string
	if runtime.GOOS == "windows" && findWinget() != "" {
		if _, err := a.selfCall(ctx, "winget.upgrade", map[string]any{"all": true}); err == nil {
			did = append(did, "updated apps")
		}
	}
	if names := a.restartKeyServices(ctx); len(names) > 0 {
		did = append(did, "restarted "+strings.Join(names, ", "))
	}
	if msg := a.cleanTemp(ctx); msg != "" {
		did = append(did, msg)
	}
	if len(did) > 0 {
		a.selfEmit("upkeep", true, "Upkeep: "+strings.Join(did, "; ")+".")
	}
}

// restartKeyServices starts the few services that should always run and are enabled but stopped. Only a fixed list is
// touched: plenty of services stop on purpose.
func (a *Agent) restartKeyServices(ctx context.Context) []string {
	var restarted []string
	switch runtime.GOOS {
	case "windows":
		list := "'" + strings.Join(winKeepServices, "','") + "'"
		out, err := secPS(ctx, 3*time.Minute, `$ErrorActionPreference='SilentlyContinue'
$r=@(); foreach($s in @(Get-Service -Name `+list+`)){ if($s.Status -eq 'Stopped' -and $s.StartType -eq 'Automatic'){ Start-Service -Name $s.Name; if((Get-Service -Name $s.Name).Status -eq 'Running'){ $r+=$s.Name } } }
$r -join ','`)
		if err == nil {
			for _, n := range strings.Split(strings.TrimSpace(lastLine(out)), ",") {
				if n = strings.TrimSpace(n); n != "" {
					restarted = append(restarted, n)
				}
			}
		}
	case "linux":
		if !haveBin("systemctl") {
			return nil
		}
		for _, u := range linuxKeepServices {
			if en, _ := secRun(ctx, 15*time.Second, "systemctl", "is-enabled", u); strings.TrimSpace(en) != "enabled" {
				continue
			}
			if act, _ := secRun(ctx, 15*time.Second, "systemctl", "is-active", u); strings.TrimSpace(act) == "active" {
				continue
			}
			if _, err := secRun(ctx, time.Minute, "systemctl", "restart", u); err == nil {
				restarted = append(restarted, u)
			}
		}
	}
	return restarted
}

// cleanTemp removes temporary files nobody has touched for two weeks (Windows), or old package caches and journal
// logs (Linux). It returns a short summary, or nothing when there was nothing to do.
func (a *Agent) cleanTemp(ctx context.Context) string {
	switch runtime.GOOS {
	case "windows":
		out, err := secPS(ctx, 20*time.Minute, `$ErrorActionPreference='SilentlyContinue'
$cut=(Get-Date).AddDays(-14); $n=0; $b=[int64]0
$dirs=@("$env:SystemRoot\Temp") + @(Get-ChildItem "$env:SystemDrive\Users" -Directory | ForEach-Object { Join-Path $_.FullName 'AppData\Local\Temp' })
foreach($d in $dirs){ if(Test-Path $d){ Get-ChildItem $d -Recurse -File -Force | Where-Object { $_.LastWriteTime -lt $cut } | ForEach-Object { $s=$_.Length; $p=$_.FullName; Remove-Item -LiteralPath $p -Force; if(-not (Test-Path -LiteralPath $p)){ $n++; $b+=$s } } } }
"$n $b"`)
		if err != nil {
			return ""
		}
		if m := reTempSummary.FindStringSubmatch(strings.TrimSpace(lastLine(out))); m != nil && m[1] != "0" {
			mb, _ := strconv.ParseInt(m[2], 10, 64)
			return fmt.Sprintf("cleared %s old temporary files (%d MB)", m[1], mb>>20)
		}
	case "linux":
		var did []string
		if haveBin("apt-get") {
			if _, err := secRun(ctx, 5*time.Minute, "apt-get", "-y", "autoclean"); err == nil {
				did = append(did, "package cache")
			}
		}
		if haveBin("journalctl") {
			if _, err := secRun(ctx, 5*time.Minute, "journalctl", "--vacuum-time=30d"); err == nil {
				did = append(did, "old logs")
			}
		}
		if len(did) > 0 {
			return "cleaned " + strings.Join(did, " and ")
		}
	}
	return ""
}
