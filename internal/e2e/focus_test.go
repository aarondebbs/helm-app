package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// The app in use reaches the console, is logged once however often the page asks, and leaves nothing in the PC's history.
func TestAppInUse(t *testing.T) {
	e := newEnv(t)
	e.login()
	id := e.enrolled(t)
	for i := 0; i < 3; i++ {
		st, b := e.do("POST", "/api/devices/"+id+"/focus", map[string]any{})
		if st != 200 || !strings.Contains(string(b), `"app":"Microsoft Excel"`) {
			t.Fatalf("%d %s", st, b)
		}
	}
	_, b := e.do("GET", "/api/audit", nil)
	if n := strings.Count(string(b), "app_in_use"); n != 1 {
		t.Errorf("the activity log has %d entries, want 1", n)
	}
	if strings.Contains(string(b), "Excel") {
		t.Error("the activity log names the app")
	}
	_, b = e.do("GET", "/api/devices/"+id+"/jobs", nil)
	var jobs []struct{ Name string }
	_ = json.Unmarshal(b, &jobs)
	for _, j := range jobs {
		if j.Name == "focus.get" {
			t.Error("the PC's history lists the question")
		}
	}
	if st, _ := e.do("POST", "/api/devices/"+id+"/cmd", map[string]any{"name": "focus.get"}); st != 400 {
		t.Errorf("the plain command way is open: %d", st)
	}
	csrf := e.csrf
	e.csrf = ""
	if st, _ := e.do("POST", "/api/devices/"+id+"/focus", map[string]any{}); st != 403 {
		t.Errorf("without the page's token: %d", st)
	}
	e.csrf = csrf
}
