package server

import (
	"testing"

	"helm/internal/proto"
)

func TestScriptsRunOnlyOnTheirSystem(t *testing.T) {
	on := func(os string) Device { return Device{Hello: &proto.Hello{OS: os}} }
	for _, c := range []struct {
		shell, os string
		runs      bool
	}{
		{"powershell", "windows", true}, {"cmd", "windows", true}, {"bash", "windows", false},
		{"powershell", "linux", false}, {"cmd", "darwin", false}, {"bash", "linux", true}, {"bash", "darwin", true},
	} {
		if got := wrongSystem(on(c.os), scriptOS(cleanShell(c.shell))) == ""; got != c.runs {
			t.Errorf("%s on %s: runs=%v", c.shell, c.os, got)
		}
	}
	// a script saved before 2.0.7 has no system and keeps running everywhere
	if wrongSystem(on("linux"), "") != "" || wrongSystem(on("windows"), "") != "" || wrongSystem(Device{}, "windows") != "" {
		t.Error("an old script, or a PC whose system is not known, was skipped")
	}
	if cleanShell("") != "powershell" || cleanShell("rm -rf") != "powershell" || cleanShell("bash") != "bash" {
		t.Error("cleanShell")
	}
}
