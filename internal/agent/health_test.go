package agent

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"helm/internal/proto"
)

func TestHealthSanitize(t *testing.T) {
	big, neg := 900, -4
	h := proto.Health{Disks: make([]proto.DiskHealth, 100), Batteries: []proto.BatteryHealth{{Capacity: &big, Cycles: &neg}}}
	h.Disks[0] = proto.DiskHealth{ID: "a\x00b", Model: strings.Repeat("x", 500), Verdict: "whatever"}
	h = h.Sanitize()
	ids := map[string]bool{}
	for _, d := range h.Disks {
		if ids[d.ID] {
			t.Fatalf("id %q twice", d.ID)
		}
		ids[d.ID] = true
	}
	if len(h.Disks) != 64 || h.Disks[0].ID != "ab" || len(h.Disks[0].Model) != 80 || h.Disks[0].Verdict != "" || *h.Batteries[0].Capacity != 100 || h.Batteries[0].Cycles != nil {
		t.Errorf("%+v", h.Disks[0])
	}
}

// TestHealthForReal asks the machine it runs on. The health-check workflow runs it on Windows, macOS and Linux.
func TestHealthForReal(t *testing.T) {
	if os.Getenv("HELM_REAL_HEALTH") == "" {
		t.Skip("set HELM_REAL_HEALTH=1 to ask this machine")
	}
	t.Setenv("HELM_FIXTURES", "") // the machine itself, not the stand-in PC of the other tests
	a, err := New(Config{Server: "https://helm.invalid", DataDir: t.TempDir()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &cmdCtx{a: a, progress: func(s string) { t.Log(s) }}
	if os.Getenv("HELM_REAL_HEALTH") == "setup" {
		if _, err := a.cmdHealthSetup(t.Context(), c); err != nil {
			t.Fatal(err)
		}
	}
	v, err := a.cmdHealthCheck(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.MarshalIndent(v, "", " ")
	t.Logf("%s", b)
	var h proto.Health
	if json.Unmarshal(b, &h) != nil || len(h.Disks) == 0 {
		t.Fatal("no disk found on this machine")
	}
	if os.Getenv("HELM_REAL_HEALTH") == "setup" && h.NeedsTool {
		t.Fatal("the tool is still missing after installing it")
	}
}
