package e2e

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"helm/internal/agent"
)

// Everything for real, on a Windows machine that may be treated roughly: this agent as SYSTEM, its capture helper, the server
// and the viewer. The helper is killed, the cable is pulled, and the person's session leaves the screen; the session goes on each time.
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

	// The person's Windows session leaves the screen for a moment. The test machines sign in again at once, and signing out ends
	// them, so another session on the screen is tested with the stand-in PC (TestScreenFollowsTheWindowsSession).
	out, err = exec.Command("powershell", "-NoProfile", "-Command", `Add-Type -Name W -Namespace X -MemberDefinition '[DllImport("kernel32.dll")] public static extern uint WTSGetActiveConsoleSessionId(); [DllImport("wtsapi32.dll")] public static extern bool WTSDisconnectSession(System.IntPtr s, uint id, bool wait);'; $id=[X.W]::WTSGetActiveConsoleSessionId(); $id; [X.W]::WTSDisconnectSession([System.IntPtr]::Zero,$id,$true); Start-Sleep 2; [X.W]::WTSGetActiveConsoleSessionId(); query session`).CombinedOutput()
	t.Logf("switched %s %v", out, err)
	time.Sleep(12 * time.Second)
	v.stillOpen(t)
	seen := v.frames.Load()
	v.Refresh()
	until(t, "a picture after that", 30*time.Second, func() bool { return v.frames.Load() > seen })
}
