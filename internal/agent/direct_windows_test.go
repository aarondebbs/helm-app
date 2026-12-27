package agent

import (
	"log"
	"os/exec"
	"strings"
	"testing"
)

// The opening in Windows Firewall exists only while it is needed. It needs administrator rights, which test machines have.
func TestDirectFirewallRule(t *testing.T) {
	var said strings.Builder
	a := &Agent{log: log.New(&said, "", 0)}
	show := func() string {
		out, _ := exec.Command("netsh", "advfirewall", "firewall", "show", "rule", "name="+directRule).CombinedOutput()
		return string(out)
	}
	undo := a.allowDirect(47810, 47829)
	got := show()
	if !strings.Contains(got, "47810-47829") {
		undo()
		if exec.Command("net", "session").Run() != nil {
			t.Skip("needs administrator rights")
		}
		t.Fatalf("no rule:\n%s\n%s", got, said.String())
	}
	if !strings.Contains(got, "100.64.0.0") || !strings.Contains(got, "LocalSubnet") || !strings.Contains(got, "UDP") {
		t.Errorf("the rule is not as narrow as it should be:\n%s", got)
	}
	undo()
	if got := show(); strings.Contains(got, "47810") {
		t.Errorf("the rule stayed:\n%s", got)
	}
}
