package agent

import (
	"context"
	"encoding/json"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

// HELM_REAL_FIXES=1 applies the fixes to the machine this runs on and lets the real scan judge them. For throwaway
// machines only (the fix-check workflow): it changes password rules, the firewall and automatic sign-in.
func TestFixesForReal(t *testing.T) {
	if os.Getenv("HELM_REAL_FIXES") == "" {
		t.Skip("set HELM_REAL_FIXES=1 on a throwaway machine")
	}
	t.Setenv("HELM_FIXTURES", "") // the package's tests use sample data otherwise
	a := &Agent{}
	run := func(name string, args any) (json.RawMessage, error) {
		b, _ := json.Marshal(args)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		out, err := a.handlers()[name](ctx, &cmdCtx{args: b, progress: func(s string) { t.Log(s) }, pct: func(int, string) {}})
		if err != nil {
			return nil, err
		}
		raw, _ := json.Marshal(out)
		return raw, nil
	}
	checks := func() map[string]string {
		raw, err := run("scan.config", nil)
		if err != nil {
			t.Fatal(err)
		}
		var r struct {
			Checks []struct{ ID, Status, Detail string }
		}
		_ = json.Unmarshal(raw, &r)
		m := map[string]string{}
		for _, c := range r.Checks {
			m[c.ID] = c.Status
			t.Logf("%-14s %-5s %s", c.ID, c.Status, c.Detail)
		}
		return m
	}
	ids := []string{"auto_updates", "aslr"}
	if runtime.GOOS == "windows" {
		ids = []string{"firewall", "guest", "uac", "rdp", "pw_length", "pw_lockout", "wu_enabled", "autologon", "lsa", "ps2", "smb1"}
	}
	before := checks()
	if runtime.GOOS != "windows" { // the workflow breaks these first, so the fix has something to do
		for _, id := range ids {
			if before[id] == "pass" {
				t.Errorf("%s is already fine, so this proves nothing", id)
			}
		}
	}
	for _, id := range ids {
		if _, ok := before[id]; !ok {
			if runtime.GOOS != "windows" || id != "ps2" { // newer Windows no longer has PowerShell 2.0
				t.Errorf("%s: not checked on this machine", id)
			}
			continue
		}
		if _, err := run("fix.apply", map[string]string{"id": id}); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	after := checks()
	for _, id := range ids {
		if s, ok := after[id]; ok && s != "pass" && !(id == "rdp" && s == "warn") {
			t.Errorf("%s is %s after its fix (was %s)", id, s, before[id])
		}
	}
	if runtime.GOOS != "windows" {
		return
	}
	blocked := func() string {
		raw, err := run("scan.ports", nil)
		if err != nil {
			t.Fatal(err)
		}
		var ps []struct {
			Port    int
			Blocked bool
		}
		if err := json.Unmarshal(raw, &ps); err != nil {
			t.Fatalf("%v: %.300s", err, raw)
		}
		for _, p := range ps {
			if p.Port == 445 {
				if p.Blocked {
					return "blocked"
				}
				return "open"
			}
		}
		return "not listening"
	}
	for _, want := range []string{"blocked", "open"} {
		if _, err := run("port.block", map[string]any{"port": 445, "on": want == "blocked"}); err != nil {
			t.Fatalf("port rule (%s): %v", want, err)
		}
		if got := blocked(); got != want {
			t.Errorf("port 445 is %s, want %s", got, want)
		}
	}
}

// With winget on the machine: read its real tables, and check that updating something it does not know is not a success.
func TestWingetForReal(t *testing.T) {
	if os.Getenv("HELM_REAL_FIXES") == "" || runtime.GOOS != "windows" {
		t.Skip()
	}
	if findWinget() == "" {
		t.Skip("winget is not on this machine")
	}
	a := &Agent{}
	run := func(name string, args any) string {
		b, _ := json.Marshal(args)
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
		defer cancel()
		out, err := a.handlers()[name](ctx, &cmdCtx{args: b, progress: func(string) {}, pct: func(int, string) {}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, _ := json.Marshal(out)
		t.Logf("%s: %.3000s", name, raw)
		return string(raw)
	}
	run("winget.list", nil)
	if s := run("app.search", map[string]string{"q": "Python.Python.3.1"}); !strings.Contains(s, `"Python.Python.3.14"`) {
		t.Error("the search must find the current Python lines")
	}
	if s := run("winget.upgrade", map[string]any{"ids": []string{"Helm.DoesNotExist"}}); strings.Contains(s, `"exitCode":0`) {
		t.Error("an unknown package must not count as updated")
	}
}
