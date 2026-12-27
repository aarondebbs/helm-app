package e2e

import (
	"strings"
	"testing"
	"time"
)

// The whole way: the console asks what can be done, sends the ids back, the PC carries the steps out and the scan
// afterwards decides what the result says. The stand-in PC never really changes, so its findings stay.
func TestApplyFixes(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	type step struct {
		ID, Do, Title string
		Safe          bool
	}
	type run struct {
		Status  string
		Checked bool
		Items   []struct{ ID, Status, Note string }
	}
	var v struct {
		Steps   []step
		Manual  []struct{ Title string }
		Run     *run
		Allowed bool
	}
	scanDone := func() bool {
		var sc struct{ Status string }
		e.json("GET", "/api/devices/"+id+"/scan", nil, &sc)
		return sc.Status == "done"
	}
	e.json("POST", "/api/devices/"+id+"/scan", nil, nil)
	for i := 0; i < 100 && !scanDone(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	e.json("GET", "/api/devices/"+id+"/fixes", nil, &v)
	safe := map[string]bool{}
	for _, s := range v.Steps {
		safe[s.ID] = s.Safe
	}
	for sid, want := range map[string]bool{"setting|firewall": true, "update|Demo Update (KB1)": true, "port|445": false, "restart|": false} {
		if got, ok := safe[sid]; !ok || got != want {
			t.Errorf("step %q: offered=%v safe=%v, want safe=%v (%+v)", sid, ok, got, want, v.Steps)
		}
	}
	if v.Run != nil || !v.Allowed || len(v.Manual) == 0 {
		t.Errorf("run=%v allowed=%v manual=%v", v.Run, v.Allowed, v.Manual)
	}
	for _, bad := range []any{[]string{}, []string{"setting|format_disk"}, []string{"setting|firewall", "remove|Helm"}} {
		if st := e.json("POST", "/api/devices/"+id+"/fixes", map[string]any{"steps": bad}, nil); st < 400 {
			t.Errorf("%v must be refused, got %d", bad, st)
		}
	}
	if st := e.json("POST", "/api/devices/"+id+"/fixes", map[string]any{"steps": []string{"update|Demo Update (KB1)", "port|445", "setting|firewall"}}, nil); st != 200 {
		t.Fatalf("start: %d", st)
	}
	if st := e.json("POST", "/api/devices/"+id+"/fixes", map[string]any{"steps": []string{"setting|firewall"}}, nil); st != 409 {
		t.Errorf("a second run at the same time must be refused: %d", st)
	}
	for i := 0; i < 300; i++ {
		v.Run = nil
		e.json("GET", "/api/devices/"+id+"/fixes", nil, &v)
		if v.Run != nil && v.Run.Status == "done" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if v.Run == nil || v.Run.Status != "done" || !v.Run.Checked || len(v.Run.Items) != 3 || v.Run.Items[0].ID != "setting|firewall" {
		t.Fatalf("run: %+v", v.Run)
	}
	for _, it := range v.Run.Items {
		if it.Status != "left" || it.Note == "" {
			t.Errorf("the scan still finds it, so the result must say so: %+v", it)
		}
	}
	_, b := e.do("GET", "/api/audit?limit=50", nil)
	if !strings.Contains(string(b), "fixes_started") || !strings.Contains(string(b), "fixes_finished") {
		t.Error("the activity log must show the run")
	}
}
