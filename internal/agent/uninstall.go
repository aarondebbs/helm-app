package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// software.uninstall removes a program that appears in the installed-software list, by the name shown there.
// On Windows it reads the program's own uninstall entry (the one Settings, Apps uses) and runs it silently;
// when the entry has no silent command it falls back to winget. On Linux it removes the package of that name.

const scriptUninstallProgram = `# helm:uninstallprogram
$ErrorActionPreference='SilentlyContinue'
$want = $env:HELM_A_NAME; $ver = $env:HELM_A_VERSION
$keys = @('HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*','HKLM:\SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*')
foreach ($h in (Get-ChildItem Registry::HKEY_USERS | Where-Object { $_.PSChildName -match '^S-1-5-21-[0-9-]+$' })) {
  $keys += "Registry::HKEY_USERS\$($h.PSChildName)\SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\*"
}
function Find-Entry {
  foreach ($k in $keys) {
    foreach ($i in (Get-ItemProperty $k)) {
      if ("$($i.DisplayName)" -ieq $want -and (-not $ver -or "$($i.DisplayVersion)" -eq $ver)) { return $i }
    }
  }
  return $null
}
$e = Find-Entry
if (-not $e) { ConvertTo-Json -Compress @{ ok = $true; method = 'none'; note = 'Not installed any more.' }; exit 0 }
$guid = $null
if ($e.PSChildName -match '^\{[0-9A-Fa-f-]{36}\}$') { $guid = $e.PSChildName }
elseif ("$($e.UninstallString)" -match 'msiexec' -and "$($e.UninstallString)" -match '(\{[0-9A-Fa-f-]{36}\})') { $guid = $Matches[1] }
$method = ''; $file = ''; $argv = ''
if ($guid) { $method = 'msi'; $file = 'msiexec.exe'; $argv = "/x $guid /qn /norestart" }
elseif ("$($e.QuietUninstallString)") { $method = 'quiet'; $file = 'cmd.exe'; $argv = '/c "' + "$($e.QuietUninstallString)" + '"' }
else { ConvertTo-Json -Compress @{ ok = $false; fallback = $true; method = 'none'; error = 'This program has no silent uninstaller.' }; exit 0 }
$p = Start-Process -FilePath $file -ArgumentList $argv -PassThru -WindowStyle Hidden
if (-not $p.WaitForExit(1200000)) { & taskkill.exe /PID $p.Id /T /F | Out-Null; ConvertTo-Json -Compress @{ ok = $false; method = $method; error = 'The uninstaller did not finish in 20 minutes.' }; exit 0 }
$code = $p.ExitCode
Start-Sleep -Seconds 2
$gone = -not (Find-Entry)
$okCode = ($code -eq 0 -or $code -eq 3010 -or $code -eq 1641)
if ($gone -or $okCode) {
  $note = ''; if ($code -eq 3010 -or $code -eq 1641) { $note = 'Restart the PC to finish removing it.' }
  ConvertTo-Json -Compress @{ ok = $true; method = $method; exitCode = $code; note = $note }
} else {
  ConvertTo-Json -Compress @{ ok = $false; method = $method; exitCode = $code; error = "The uninstaller exited with code $code and the program is still installed." }
}
`

type uninstallResult struct {
	OK       bool   `json:"ok"`
	Fallback bool   `json:"fallback"`
	Method   string `json:"method"`
	ExitCode int    `json:"exitCode"`
	Note     string `json:"note"`
	Error    string `json:"error"`
}

func cleanProgramName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 200 {
		return "", errors.New("the program needs a name")
	}
	for _, r := range s {
		if r < 32 || r == 127 {
			return "", errors.New("the program name has odd characters")
		}
	}
	return s, nil
}

func (a *Agent) cmdSoftwareUninstall(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	}
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	name, err := cleanProgramName(args.Name)
	if err != nil {
		return nil, err
	}
	if len(args.Version) > 80 {
		return nil, errors.New("bad version")
	}
	if !a.updMu.TryLock() {
		return nil, errors.New("another install or update is already running on this PC")
	}
	defer a.updMu.Unlock()
	c.progress("Removing " + name + "…")
	raw, err := a.psJSON(ctx, scriptUninstallProgram, map[string]string{"HELM_A_NAME": name, "HELM_A_VERSION": args.Version}, 25*time.Minute)
	if err != nil {
		return nil, err
	}
	var res uninstallResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, errors.New("unexpected answer from the uninstaller")
	}
	if res.Fallback {
		exe, werr := a.wingetPath()
		if werr != nil {
			return nil, fmt.Errorf("%s winget is not available either, so remove it on the PC from Settings, Apps", res.Error)
		}
		c.progress("Removing " + name + " with winget…")
		out, code, _ := a.runWinget(ctx, exe, []string{"uninstall", "--name", name, "--exact", "--silent", "--accept-source-agreements", "--disable-interactivity"}, 25*time.Minute, nil)
		if code != 0 {
			return nil, fmt.Errorf("could not remove %s silently (winget code %d): %s", name, code, firstLines(lastLines(strings.Join(cleanWingetOutput(out), "\n"), 3), 300))
		}
		return map[string]any{"removed": true, "method": "winget"}, nil
	}
	if !res.OK {
		return nil, errors.New(res.Error)
	}
	return map[string]any{"removed": true, "method": res.Method, "note": res.Note}, nil
}
