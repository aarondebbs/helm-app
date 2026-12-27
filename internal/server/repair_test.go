package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func reopen(t *testing.T, dir string) *Server {
	t.Helper()
	s, err := New(Config{DataDir: dir, Listen: "127.0.0.1:0", Dev: true, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func withAdmin(t *testing.T, dir string) *Server {
	t.Helper()
	s := reopen(t, dir)
	if _, err := s.st.SetAdmin("admin", "correct horse battery 1", ""); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDamagedFilesAreRepairedFromTheNewestBackup(t *testing.T) {
	dir := t.TempDir()
	s := withAdmin(t, dir)
	s.db.update(func(d *dbData) { d.Settings.OfflineMinutes = 42 })
	if _, err := s.makeBackup("backup"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	// a newer archive that is itself broken must be passed over
	os.WriteFile(filepath.Join(dir, "backups", "helm-backup-29990101-000000.zip"), []byte("junk"), 0o600)
	os.WriteFile(filepath.Join(dir, "state.json"), make([]byte, 4096), 0o600)
	os.WriteFile(filepath.Join(dir, "db.json"), []byte(`{"settings":{"offl`), 0o600)

	s2 := reopen(t, dir)
	if a := s2.st.admin(); a == nil || a.User != "admin" {
		t.Fatal("the administrator is gone")
	}
	if n := s2.db.settings().OfflineMinutes; n != 42 {
		t.Errorf("settings not restored: %d", n)
	}
	for _, f := range []string{"state.json", "db.json"} {
		if m, _ := filepath.Glob(filepath.Join(dir, f+".damaged-*")); len(m) != 1 {
			t.Errorf("%s: the damaged file was not kept: %v", f, m)
		}
	}
	s2.evalAlerts()
	n := 0
	s2.db.view(func(d *dbData) {
		for _, a := range d.Alerts {
			if a.Rule == RuleServer && a.Severity == "critical" && strings.Contains(a.Detail, "SD card") {
				n++
			}
		}
	})
	if n != 2 {
		t.Errorf("owner was told %d times, want one alert per file", n)
	}
	// the repair is not repeated at the next start
	s2.Close()
	reopen(t, dir)
	if m, _ := filepath.Glob(filepath.Join(dir, "*.damaged-*")); len(m) != 2 {
		t.Errorf("repaired again: %v", m)
	}
}

func TestDamagedStateWithoutBackupIsNeverReplacedByAnEmptyOne(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "state.json"), []byte("{"), 0o600)
	if _, err := New(Config{DataDir: dir, Dev: true, Version: "test"}); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("got %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "state.json")); string(b) != "{" {
		t.Error("the damaged file was touched")
	}
	// settings and history can start over
	dir = t.TempDir()
	os.WriteFile(filepath.Join(dir, "db.json"), nil, 0o600)
	reopen(t, dir)
}

func TestInterruptedWorkIsClosedAtStartUp(t *testing.T) {
	dir := t.TempDir()
	s := withAdmin(t, dir)
	old := time.Now().Add(-48 * time.Hour).UTC()
	s.db.update(func(d *dbData) {
		d.Runs = append(d.Runs, &Run{ID: "r1", Status: "running", Results: []RunResult{{Status: "ok"}, {Status: "running"}}}, &Run{ID: "r2", Status: "done"})
		d.Sessions = append(d.Sessions, &SessionRec{ID: "s1", Result: "active"}, &SessionRec{ID: "s2", Result: "ended"})
		d.Scans["a"] = &Scan{Status: "running", At: time.Now()}
		d.Scans["b"] = &Scan{Status: "running", At: time.Now(), Finished: old, HavePorts: true}
	})
	s.Close()
	s2 := reopen(t, dir)
	s2.db.view(func(d *dbData) {
		if r := d.Runs[0]; r.Status != "done" || r.Finished.IsZero() || r.Results[0].Status != "ok" || r.Results[1].Status != "error" || r.Results[1].Err == "" {
			t.Errorf("run: %+v", r)
		}
		if !d.Runs[1].Finished.IsZero() {
			t.Error("a finished run was touched")
		}
		if d.Sessions[0].Result != "interrupted" || d.Sessions[1].Result != "ended" {
			t.Errorf("sessions: %+v %+v", d.Sessions[0], d.Sessions[1])
		}
		if d.Scans["a"] != nil || d.Scans["b"].Status != "done" || !d.Scans["b"].At.Equal(old) {
			t.Errorf("scans: %+v %+v", d.Scans["a"], d.Scans["b"])
		}
	})
}

func TestNoFalseOfflineAlertAfterARestart(t *testing.T) {
	s := newTestServer(t)
	seen := time.Now().Add(-3 * time.Hour)
	_ = s.st.update(func(d *data) error {
		d.Devices["a"] = &Device{ID: "a", Name: "A", Approved: true, LastSeen: seen}
		d.Devices["b"] = &Device{ID: "b", Name: "B", Approved: true, LastSeen: seen}
		return nil
	})
	s.db.update(func(d *dbData) {
		d.AlertRules = []*AlertRule{{ID: "x", Name: "Mine", Kind: "offline", Minutes: 10, Enabled: true, Severity: "warning", Target: Target{All: true}}}
		// B was already reported before the restart
		d.Alerts = []*Alert{{ID: "1", Rule: RuleOffline, Key: "offline:b", Opened: seen}, {ID: "2", Rule: RuleCustom, Key: "custom:x:b", Opened: seen}}
	})
	open := func() string {
		s.evalAlerts()
		var k []string
		s.db.view(func(d *dbData) {
			for _, a := range d.Alerts {
				if a.Resolved.IsZero() {
					k = append(k, a.Key)
				}
			}
		})
		return strings.Join(k, " ")
	}
	s.upSince.Store(time.Now())
	if k := open(); k != "offline:b custom:x:b" {
		t.Fatalf("right after a restart: %s", k)
	}
	s.upSince.Store(time.Now().Add(-11 * time.Minute)) // past the rule's 10 minutes, not past the built-in 15
	if k := open(); k != "offline:b custom:x:b custom:x:a" {
		t.Fatalf("after 11 minutes: %s", k)
	}
	s.upSince.Store(time.Now().Add(-16 * time.Minute))
	if k := open(); !strings.Contains(k, "offline:a") {
		t.Fatalf("a PC that stays away must be reported: %s", k)
	}
}

func TestTimersDoNotRewriteTheDatabase(t *testing.T) {
	s := newTestServer(t)
	_ = s.st.update(func(d *data) error {
		d.Devices["a"] = &Device{ID: "a", Name: "A", Approved: true, LastSeen: time.Now().Add(-3 * time.Hour)}
		return nil
	})
	s.evalAlerts() // opens the offline alert: a real change
	s.db.flush()
	dirty := func() bool { s.db.mu.RLock(); defer s.db.mu.RUnlock(); return s.db.dirty }
	for i := 0; i < 3; i++ {
		s.runDueSchedules()
		s.runDueAppJobs()
		s.evalAlerts()
		s.sampleUptime()
		s.chatPurge()
		s.chatSeen("a")
		if dirty() {
			t.Fatal("an idle server wants to write its database")
		}
	}
	s.db.mu.Lock()
	s.db.lazy = time.Now().Add(-lazyWait)
	s.db.mu.Unlock()
	s.sampleUptime()
	if !dirty() {
		t.Error("uptime counters are never saved")
	}
	s.db.flush()
	s.sampleUptime()
	s.Close()
	b, _ := os.ReadFile(filepath.Join(s.cfg.DataDir, "db.json"))
	var d dbData
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	if c := d.Uptime["a"]; len(c) == 0 || c[0].Down+c[len(c)-1].Down < 5 {
		t.Errorf("the last counters were lost at shutdown: %+v", c)
	}
}

func TestPreUpdateBackupsAreListedAndPruned(t *testing.T) {
	s := withAdmin(t, t.TempDir())
	b, err := s.makeBackup("pre-update")
	if err != nil {
		t.Fatal(err)
	}
	if l := s.listBackups(); len(l) != 1 || l[0].Name != b.Name {
		t.Fatalf("list: %+v", l)
	}
	if _, ok := s.backupPath(b.Name); !ok {
		t.Error("cannot be downloaded or restored")
	}
	raw, _ := os.ReadFile(filepath.Join(s.backupDir(), b.Name))
	s.autoBackup() // must still make today's own backup
	for i := 0; i < 9; i++ {
		os.WriteFile(filepath.Join(s.backupDir(), "helm-pre-update-2020010"+string(rune('1'+i))+"-000000.zip"), raw, 0o600)
	}
	s.pruneBackups()
	n := map[string]int{}
	for _, x := range s.listBackups() {
		n[backupKind(x.Name)]++
	}
	if n["backup"] != 1 || n["pre-update"] != backupKeepOne {
		t.Errorf("kept %v", n)
	}
	if err := s.restoreBackup(raw); err != nil {
		t.Errorf("restore: %v", err)
	}
}

func TestBackupWithoutAdministratorIsRefused(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range []string{"state.json", "db.json"} {
		w, _ := zw.Create(n)
		w.Write([]byte("{}"))
	}
	zw.Close()
	if _, _, err := readBackup(buf.Bytes()); err == nil {
		t.Fatal("accepted")
	}
}

func TestUpdateGuard(t *testing.T) {
	quiet := log.New(io.Discard, "", 0)
	setup := func() (dir, exe string) {
		dir = t.TempDir()
		exe = filepath.Join(dir, "helm-server")
		os.WriteFile(exe, []byte("old"), 0o755)
		if err := installBinary(exe, []byte("new"), "2.0.0", func(p string) (string, error) {
			if b, _ := os.ReadFile(p); string(b) != "new" {
				t.Errorf("tried %q", b)
			}
			return "2.0.0", nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := (&updateMark{From: "1.0.0", To: "2.0.0", Exe: exe}).save(dir); err != nil {
			t.Fatal(err)
		}
		return
	}
	is := func(p, want string) {
		t.Helper()
		if b, _ := os.ReadFile(p); string(b) != want {
			t.Errorf("%s holds %q, want %q", filepath.Base(p), b, want)
		}
	}

	dir, exe := setup()
	is(exe, "new")
	is(exe+".prev", "old")
	if Guard(dir, "2.0.0", quiet) || Guard(dir, "2.0.0", quiet) {
		t.Fatal("gave up too early")
	}
	if !Guard(dir, "2.0.0", quiet) {
		t.Fatal("a version that keeps stopping was not undone")
	}
	is(exe, "old")
	is(exe+".failed", "new")
	if Guard(dir, "1.0.0", quiet) {
		t.Fatal("the version that was put back must simply start")
	}
	s := reopen(t, dir)
	s.evalAlerts()
	s.db.view(func(d *dbData) {
		if d.BadUpdate != "2.0.0" || len(d.Alerts) != 1 || d.Alerts[0].Rule != RuleServer {
			t.Errorf("owner not told: %q %+v", d.BadUpdate, d.Alerts)
		}
	})
	if readMark(dir) != nil {
		t.Error("mark still there")
	}

	// another version put in place by hand is left alone
	dir, exe = setup()
	if Guard(dir, "3.0.0", quiet) || readMark(dir) != nil {
		t.Error("the mark of another version was not dropped")
	}
	is(exe, "new")
}

func TestUpdateIsNotInstalledWhenItDoesNotRun(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "helm-server")
	os.WriteFile(exe, []byte("old"), 0o755)
	if err := installBinary(exe, []byte("\x7fELFnonsense"), "2.0.0", tryBinary); err == nil {
		t.Fatal("installed a program that does not run")
	}
	if err := installBinary(exe, []byte("#!/bin/sh\necho 1.9.9\n"), "2.0.0", tryBinary); err == nil {
		t.Fatal("installed a program that reports another version")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old" {
		t.Error("the running program was touched")
	}
	if l, _ := filepath.Glob(exe + ".*"); len(l) != 0 {
		t.Errorf("left behind: %v", l)
	}
	if err := installBinary(exe, []byte("#!/bin/sh\necho 2.0.0\n"), "v2.0.0", tryBinary); err != nil {
		t.Fatal(err)
	}
}

func TestWatchHealthy(t *testing.T) {
	s := newTestServer(t)
	ts := httptest.NewServer(s.Handler())
	addr := strings.TrimPrefix(ts.URL, "http://")
	if !watchHealthy(context.Background(), addr, 50*time.Millisecond, time.Second, 10*time.Millisecond) {
		t.Error("a healthy server was not recognised")
	}
	ts.Close()
	if watchHealthy(context.Background(), addr, 50*time.Millisecond, 200*time.Millisecond, 10*time.Millisecond) {
		t.Error("a server that does not answer passed")
	}
}
