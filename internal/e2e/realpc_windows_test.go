package e2e

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"helm/internal/agent"
)

// Everything for real, on a Windows machine that may be treated roughly: this agent as SYSTEM, its capture helper, the server
// and the viewer. The helper is killed, the cable is pulled, and the person signs out; the session goes on each time.
func TestRealScreenGoesOn(t *testing.T) {
	if os.Getenv("HELM_REAL_PC") == "" {
		t.Skip("HELM_REAL_PC is not set")
	}
	e := newEnv(t)
	e.login()
	e.consent = agent.ConsentUnattended
	cable := newWire(t, e.ts.URL)
	id := e.enrolled(t)
	v := e.watch(t, id, cable.url())
	until(t, "a picture", 40*time.Second, func() bool { return v.frames.Load() > 0 })
	next := int32(0)
	again := func(what string, wait time.Duration) {
		t.Helper()
		next++
		start := time.Now()
		until(t, what+": noticed", wait, func() bool { return v.breaks.Load() >= next })
		noticed := time.Since(start)
		seen := v.frames.Load()
		until(t, what+": a picture again", 60*time.Second, func() bool { return v.backs.Load() >= next && v.frames.Load() > seen })
		v.stillOpen(t)
		t.Logf("%s: noticed after %s, picture after %s", what, noticed.Round(10*time.Millisecond), time.Since(start).Round(10*time.Millisecond))
		time.Sleep(3 * time.Second)
		v.stillOpen(t)
	}
	out, err := exec.Command("powershell", "-NoProfile", "-Command", `Get-CimInstance Win32_Process | Where-Object { $_.CommandLine -match ' helper --addr ' -and $_.CommandLine -notmatch '--focus' -and $_.ProcessId -ne $PID } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force; $_.ProcessId }`).CombinedOutput()
	t.Logf("killed %s %v", out, err)
	again("the helper was killed", 10*time.Second)

	cable.pull()
	time.AfterFunc(4*time.Second, cable.plug)
	again("the cable was pulled", 10*time.Second)

	if os.Getenv("HELM_REAL_PC") == "signout" {
		out, err = exec.Command("query", "session").CombinedOutput()
		t.Logf("%s %v", out, err)
		out, err = exec.Command("powershell", "-NoProfile", "-Command", `Add-Type -Name W -Namespace X -MemberDefinition '[DllImport("kernel32.dll")] public static extern uint WTSGetActiveConsoleSessionId(); [DllImport("wtsapi32.dll")] public static extern bool WTSLogoffSession(System.IntPtr s, uint id, bool wait);'; $id=[X.W]::WTSGetActiveConsoleSessionId(); $id; [X.W]::WTSLogoffSession([System.IntPtr]::Zero,$id,$false)`).CombinedOutput()
		t.Logf("signed out %s %v", out, err)
		again("the person signed out", 60*time.Second)
	}
}
