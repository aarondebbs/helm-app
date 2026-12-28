package e2e

import (
	"strings"
	"testing"
)

func TestHardwareHealth(t *testing.T) {
	t.Setenv("HELM_FAKE_HEALTH", "bad")
	e := newEnv(t)
	e.login()
	d := e.enrolled(t)
	if j := e.cmd(d, "health.check", map[string]any{}); j.Status != "ok" {
		t.Fatalf("%+v", j)
	}
	var v struct {
		Health struct {
			Disks []struct {
				Model, State string
				Why          []string
			}
			Batteries []struct {
				Capacity int
				State    string
			}
		}
	}
	if st := e.json("GET", "/api/devices/"+d, nil, &v); st != 200 {
		t.Fatal(st)
	}
	h := v.Health
	if len(h.Disks) != 2 || h.Disks[0].State != "ok" || h.Disks[1].State != "critical" || !strings.Contains(strings.Join(h.Disks[1].Why, " "), "24 worn-out sectors") {
		t.Errorf("disks: %+v", h.Disks)
	}
	if len(h.Batteries) != 1 || h.Batteries[0].Capacity != 63 || h.Batteries[0].State != "warning" {
		t.Errorf("batteries: %+v", h.Batteries)
	}
}
