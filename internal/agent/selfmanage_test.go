package agent

import (
	"io"
	"log"
	"testing"
	"time"

	"helm/internal/proto"
)

// The server and console list the one-click fixes from proto.Fixes; the agent holds the commands. They must agree.
func TestFixCatalogMatchesAgent(t *testing.T) {
	for _, f := range proto.Fixes {
		for _, os := range f.OS {
			if !fixAvailable(os, f.ID) {
				t.Errorf("proto lists fix %q for %s but the agent has no command for it", f.ID, os)
			}
		}
	}
	for id := range WinFixes {
		if !proto.FixOn("windows", id) {
			t.Errorf("agent has a Windows fix %q that proto does not list", id)
		}
	}
	for id := range MacFixes {
		if !proto.FixOn("darwin", id) {
			t.Errorf("agent has a macOS fix %q that proto does not list", id)
		}
	}
	for id := range LinuxFixes {
		if !proto.FixOn("linux", id) {
			t.Errorf("agent has a Linux fix %q that proto does not list", id)
		}
	}
}

func TestSelfWindow(t *testing.T) {
	p := proto.SelfPolicy{Days: []int{1}, StartHour: 22, Hours: 5} // Mondays 22:00 to 03:00
	at := func(day, h int) time.Time { return time.Date(2026, 11, 29+day, h, 30, 0, 0, time.Local) }
	for _, c := range []struct {
		t    time.Time
		want bool
	}{{at(1, 21), false}, {at(1, 22), true}, {at(1, 23), true}, {at(2, 2), true}, {at(2, 3), false}, {at(3, 23), false}} {
		if got := inSelfWindow(p, c.t); got != c.want {
			t.Errorf("%v: got %v want %v", c.t.Format("Mon 15:04"), got, c.want)
		}
	}
	if inSelfWindow(proto.SelfPolicy{Hours: 4}, at(1, 3)) {
		t.Fatal("no days means no window")
	}
}

func TestEDRStrongBar(t *testing.T) {
	for _, c := range []struct {
		flags []string
		want  bool
	}{
		{nil, false},
		{[]string{"runs from downloads"}, false}, // an installer: not enough to cut a PC off
		{[]string{"runs from downloads", "PowerShell with an encoded command"}, true},
		{[]string{"named like a Windows process but not in System32"}, true},
		{[]string{"looks like a reverse shell"}, true},
	} {
		if got := edrStrong(c.flags); got != c.want {
			t.Errorf("%v: got %v", c.flags, got)
		}
	}
}

func TestSelfPolicyPersistsAndEventsQueueOffline(t *testing.T) {
	dir := t.TempDir()
	a, err := New(Config{Server: "https://example.invalid", DataDir: dir, Version: "1.0.0"}, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	a.setPolicy(proto.SelfPolicy{Enabled: true, Mode: "local", Modules: []string{"rmm"}, Updates: true, Days: []int{0}, StartHour: 99, Hours: 99})
	p := a.selfPolicy()
	if p.StartHour != 2 || p.Hours != 4 {
		t.Fatalf("out-of-range window not repaired: %+v", p)
	}
	a.selfEmit("updates", true, "Installed 2 update(s).") // offline: must queue, not vanish
	if n := len(a.self.pending); n != 1 {
		t.Fatalf("event not queued: %d", n)
	}

	b, _ := New(Config{Server: "https://example.invalid", DataDir: dir, Version: "1.0.0"}, log.New(io.Discard, "", 0))
	b.selfLoad()
	if !b.selfPolicy().Enabled || len(b.self.pending) != 1 {
		t.Fatalf("policy and queue must survive a restart: %+v %d", b.selfPolicy(), len(b.self.pending))
	}
	// A PC whose plan has no self management is told so, and stops.
	b.setPolicy(proto.SelfPolicy{})
	if b.selfPolicy().Enabled {
		t.Fatal("switching the policy off did not stick")
	}
}

func TestSelfDoesNothingWhenOffOrDisconnected(t *testing.T) {
	a, _ := New(Config{Server: "https://example.invalid", DataDir: t.TempDir(), Version: "1.0.0"}, log.New(io.Discard, "", 0))
	a.setPolicy(proto.SelfPolicy{Enabled: true, Mode: "connected", Modules: []string{"rmm"}, Updates: true, Days: []int{0, 1, 2, 3, 4, 5, 6}, StartHour: 0, Hours: 12, Upkeep: true})
	a.selfTick(t.Context()) // "connected" mode and no connection: nothing may run
	if len(a.self.pending) != 0 || a.selfState().UpdatesDay != "" {
		t.Fatalf("connected mode acted while offline: %+v", a.selfState())
	}
}
