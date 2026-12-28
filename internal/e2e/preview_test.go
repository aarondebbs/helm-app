package e2e

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"helm/internal/agent"
)

// Not a test. HELM_PREVIEW=<seconds> starts a console with a few live demo PCs and writes its address and a signed-in cookie
// to /tmp/preview.txt, so scripts/docshots.mjs (or a person) can look at the pages. Skipped unless the variable is set.
func TestPreviewConsole(t *testing.T) {
	secs := os.Getenv("HELM_PREVIEW")
	if secs == "" {
		t.Skip("set HELM_PREVIEW=<seconds> to run")
	}
	if os.Getenv("HELM_PREVIEW_NATIVE") != "" { // the agents behave as on a real Linux PC, with a real terminal
		t.Setenv("HELM_FIXTURES", "")
	}
	if v, err := os.ReadFile("../../VERSION"); err == nil {
		testVersion = strings.TrimSpace(string(v))
	}
	e := newEnv(t)
	e.login()
	for i := 0; i < 4; i++ {
		_, b := e.do("POST", "/api/tokens", map[string]any{"label": "demo", "hours": 1, "maxUses": 1})
		var tk struct{ Token string }
		_ = json.Unmarshal(b, &tk)
		a, err := agent.New(agent.Config{Server: e.ts.URL, EnrollToken: tk.Token, DataDir: t.TempDir(), Version: testVersion,
			AllowInsecure: true, ConsentMode: agent.ConsentPromptIfPresent, UpdatePubKey: e.pub}, log.New(io.Discard, "", 0))
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		go a.Run(ctx)
		time.Sleep(700 * time.Millisecond)
	}
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(300 * time.Millisecond) {
		_, b := e.do("GET", "/api/devices", nil)
		var ds []devView
		_ = json.Unmarshal(b, &ds)
		on := 0
		for _, d := range ds {
			if d.Online {
				on++
			}
		}
		if on == 4 {
			break
		}
	}
	_, b := e.do("GET", "/api/devices", nil)
	var ds []devView
	_ = json.Unmarshal(b, &ds)
	demo := []struct{ name, group, plan string }{
		{"RECEPTION-01", "Front office", "rmm-av"}, {"ACCOUNTS-02", "Front office", "everything"}, {"SRV-FILE02", "Servers", "self"}}
	for i, d := range demo {
		if i >= len(ds) {
			break
		}
		id := "/api/devices/" + ds[i].ID
		e.do("POST", id+"/approve", nil)
		e.do("POST", id+"/onboard", map[string]any{"planId": d.plan, "name": d.name, "group": d.group})
	}
	// a newer agent is being tried on the first PC
	parts := strings.Split(testVersion, ".")
	patch, _ := strconv.Atoi(parts[len(parts)-1])
	next := strings.Join(append(parts[:len(parts)-1:len(parts)-1], strconv.Itoa(patch+1)), ".")
	dir := filepath.Join(e.dataDir, "releases", "windows-amd64")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "latest.json"), []byte(`{"version":"`+testVersion+`","file":"agent.exe"}`), 0o644)
	e.do("GET", "/api/update", nil)
	e.do("PUT", "/api/update/rollout", map[string]any{"testPcs": []string{ds[0].ID}})
	_ = os.WriteFile(filepath.Join(dir, "latest.json"), []byte(`{"version":"`+next+`","file":"agent.exe"}`), 0o644)
	_ = os.WriteFile("/tmp/preview.txt", []byte(e.ts.URL+"\n"+e.cookie+"\n"), 0o600)
	d, _ := time.ParseDuration(secs + "s")
	time.Sleep(d)
}
