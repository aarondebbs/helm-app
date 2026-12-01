package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestValidateRule(t *testing.T) {
	ok := AlertRule{Name: "Hot CPU", Kind: "metric", Metric: "cpu", Op: ">", Value: 90, ForMin: 10, Target: Target{All: true}}
	if msg := validateRule(&ok); msg != "" || ok.Severity != "warning" {
		t.Fatalf("good rule rejected: %q sev=%q", msg, ok.Severity)
	}
	bad := []AlertRule{
		{Kind: "metric", Metric: "cpu", Op: ">", Value: 90, Target: Target{All: true}},                                    // no name
		{Name: "x", Kind: "metric", Metric: "cpu", Op: ">", Value: 90},                                                    // no target
		{Name: "x", Kind: "metric", Metric: "gpu", Op: ">", Value: 90, Target: Target{All: true}},                         // unknown metric
		{Name: "x", Kind: "metric", Metric: "cpu", Op: "=", Value: 90, Target: Target{All: true}},                         // bad operator
		{Name: "x", Kind: "metric", Metric: "cpu", Op: ">", Value: 150, Target: Target{All: true}},                        // percent over 100
		{Name: "x", Kind: "offline", Minutes: 0, Target: Target{All: true}},                                               // no minutes
		{Name: "x", Kind: "software", Software: "a", Target: Target{All: true}},                                           // too short
		{Name: "x", Kind: "service", Target: Target{All: true}},                                                           // no service
		{Name: "x", Kind: "service", Service: "Spooler", Webhook: "ftp://x/y", Target: Target{All: true}},                 // bad webhook scheme
		{Name: "x", Kind: "service", Service: "Spooler", Webhook: "https://u:p@example.com/h", Target: Target{All: true}}, // credentials in link
		{Name: "x", Kind: "nope", Target: Target{All: true}},
	}
	for i, r := range bad {
		r := r
		if msg := validateRule(&r); msg == "" {
			t.Fatalf("bad rule %d accepted", i)
		}
	}
}

func TestHeldFor(t *testing.T) {
	now := time.Now()
	k := "test|held|" + randHex(4)
	if heldFor(k, true, 5, now) {
		t.Fatal("fired before it held long enough")
	}
	if !heldFor(k, true, 5, now.Add(6*time.Minute)) {
		t.Fatal("did not fire after holding long enough")
	}
	heldFor(k, false, 5, now.Add(7*time.Minute)) // clears
	if heldFor(k, true, 5, now.Add(8*time.Minute)) {
		t.Fatal("did not restart the timer after the condition cleared")
	}
	if !heldFor(k+"x", true, 0, now) {
		t.Fatal("a rule with no wait must fire at once")
	}
}

func TestRuleIDOfKey(t *testing.T) {
	if ruleIDOfKey("custom:abc123:dev1:C:") != "abc123" || ruleIDOfKey("offline:dev1") != "" {
		t.Fatal("rule id parsing")
	}
}

func TestWebhookGuardAndDelivery(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &got)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	rule := &AlertRule{Name: "Spooler"}
	body := webhookBody(rule, "Front desk", "opened", "warning", "text here", "detail")

	// by default a webhook may not reach this machine itself
	if err := postWebhook(context.Background(), srv.URL, body); err == nil || !strings.Contains(err.Error(), "not allowed") {
		t.Fatalf("loopback webhook was not refused: %v", err)
	}
	webhookAllowLoopback = true
	defer func() { webhookAllowLoopback = false }()
	if err := postWebhook(context.Background(), srv.URL, body); err != nil {
		t.Fatal(err)
	}
	if got["text"] != "text here" || got["content"] != "text here" || got["device"] != "Front desk" || got["event"] != "opened" {
		t.Fatalf("body: %v", got)
	}
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(500) }))
	defer bad.Close()
	if err := postWebhook(context.Background(), bad.URL, body); err == nil {
		t.Fatal("a 500 answer was treated as delivered")
	}
}

func TestCustomRuleLifecycle(t *testing.T) {
	webhookAllowLoopback = true
	defer func() { webhookAllowLoopback = false }()
	var mu sync.Mutex
	var events []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		events = append(events, m["event"].(string)+":"+m["device"].(string))
		mu.Unlock()
	}))
	defer srv.Close()

	s := newTestServer(t)
	defer s.wg.Wait()
	_ = s.st.update(func(d *data) error {
		d.Devices["a"] = &Device{ID: "a", Name: "Reception", Approved: true, Group: "Front", LastSeen: time.Now().Add(-40 * time.Minute), CreatedAt: time.Now()}
		d.Devices["b"] = &Device{ID: "b", Name: "Warehouse", Approved: true, Group: "Back", LastSeen: time.Now().Add(-40 * time.Minute), CreatedAt: time.Now()}
		return nil
	})
	// the built-in offline rule would also fire; keep this test about the custom one
	s.db.update(func(d *dbData) {
		d.Settings.Rules[RuleOffline] = false
		d.AlertRules = append(d.AlertRules, &AlertRule{ID: "r1", Name: "Front desk offline", Enabled: true, Kind: "offline", Minutes: 30,
			Target: Target{Group: "Front"}, Severity: "critical", Webhook: srv.URL})
	})
	s.evalAlerts()
	s.evalAlerts() // no duplicates

	var open []Alert
	list := func() {
		open = nil
		s.db.view(func(d *dbData) {
			for _, a := range d.Alerts {
				if a.Resolved.IsZero() {
					open = append(open, *a)
				}
			}
		})
	}
	list()
	if len(open) != 1 || open[0].Rule != RuleCustom || open[0].DeviceName != "Reception" || open[0].Severity != "critical" {
		t.Fatalf("expected one custom alert for Reception only, got %+v", open)
	}
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	if len(events) != 1 || events[0] != "opened:Reception" {
		t.Fatalf("webhook events %v", events)
	}
	mu.Unlock()

	// switching the rule off resolves the alert and tells the webhook
	s.db.update(func(d *dbData) { d.AlertRules[0].Enabled = false })
	s.evalAlerts()
	list()
	if len(open) != 0 {
		t.Fatalf("alert should resolve when the rule is off: %+v", open)
	}
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 2 || events[1] != "resolved:Reception" {
		t.Fatalf("webhook events %v", events)
	}
}

func TestPrefsMerge(t *testing.T) {
	s := newTestServer(t)
	put := func(user, body string) int {
		req := httptest.NewRequest("PUT", "/api/prefs", strings.NewReader(body))
		rec := httptest.NewRecorder()
		s.handlePrefsPut(rec, req, &session{User: user})
		return rec.Code
	}
	get := func(user string) map[string]json.RawMessage {
		rec := httptest.NewRecorder()
		s.handlePrefsGet(rec, httptest.NewRequest("GET", "/api/prefs", nil), &session{User: user})
		var m map[string]json.RawMessage
		_ = json.Unmarshal(rec.Body.Bytes(), &m)
		return m
	}
	if c := put("a", `{"dashboard":{"widgets":[{"id":"needs"}]}}`); c != 200 {
		t.Fatalf("put: %d", c)
	}
	if c := put("a", `{"look":{"template":"ink"}}`); c != 200 {
		t.Fatalf("put 2: %d", c)
	}
	m := get("a")
	if len(m) != 2 || !strings.Contains(string(m["dashboard"]), "needs") || !strings.Contains(string(m["look"]), "ink") {
		t.Fatalf("merge lost a key: %v", m)
	}
	if len(get("b")) != 0 {
		t.Fatal("another user can see the preferences")
	}
	if c := put("a", `{"secret":1}`); c != 400 {
		t.Fatalf("unknown key accepted: %d", c)
	}
	if c := put("a", `{"look":"`+strings.Repeat("x", 3000)+`"}`); c != 400 {
		t.Fatalf("oversized value accepted: %d", c)
	}
	put("a", `{"dashboard":null}`)
	if m := get("a"); len(m) != 1 || m["dashboard"] != nil {
		t.Fatalf("null did not remove the key: %v", m)
	}
}

func TestPrefsAcceptDashboards(t *testing.T) {
	if prefKeys["dashboards"] < 16<<10 {
		t.Fatalf("dashboards setting is capped too low: %d", prefKeys["dashboards"])
	}
}
