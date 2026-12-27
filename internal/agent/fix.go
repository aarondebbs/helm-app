package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"
)

// One-click fixes for configuration findings. Only the fixed commands below can ever run: the console sends an
// identifier, never a command line. Anything that could lock the owner out (firewalls on a remote server, SSH
// settings, disk encryption) is deliberately not offered.

// WinFixes are PowerShell snippets keyed by scan check id.
var WinFixes = map[string]struct{ Does, Script string }{
	"firewall":      {"Turn Windows Firewall on for the domain, private and public profiles.", `Set-NetFirewallProfile -Profile Domain,Public,Private -Enabled True`},
	"av_realtime":   {"Turn Microsoft Defender real-time protection on.", `Set-MpPreference -DisableRealtimeMonitoring $false`},
	"av_signatures": {"Download the latest Defender definitions.", `Update-MpSignature`},
	"smb1":          {"Remove the obsolete SMBv1 protocol (finishes after a restart).", `Disable-WindowsOptionalFeature -Online -FeatureName SMB1Protocol -NoRestart | Out-Null`},
	"rdp":           {"Require Network Level Authentication for Remote Desktop.", `Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server\WinStations\RDP-Tcp' -Name UserAuthentication -Value 1`},
	"uac":           {"Turn User Account Control on (finishes after a restart).", `Set-ItemProperty -Path 'HKLM:\SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System' -Name EnableLUA -Value 1`},
	"guest":         {"Disable the built-in Guest account.", `Disable-LocalUser -Name 'Guest'`},
	"pw_length":     {"Require passwords of at least 8 characters from the next change on.", `& net.exe accounts /minpwlen:8 | Out-Null; if ($LASTEXITCODE -ne 0) { throw 'Windows refused the new password length.' }`},
	"pw_lockout":    {"Lock an account for 10 minutes after 10 wrong passwords.", `& net.exe accounts /lockoutthreshold:10 /lockoutduration:10 /lockoutwindow:10 | Out-Null; if ($LASTEXITCODE -ne 0) { throw 'Windows refused the new lockout rule.' }`},
	"wu_enabled": {"Turn the Windows Update service and automatic updates back on.", `Set-Service -Name wuauserv -StartupType Manual
$k = 'HKLM:\SOFTWARE\Policies\Microsoft\Windows\WindowsUpdate\AU'
if (Test-Path $k) { Remove-ItemProperty -Path $k -Name NoAutoUpdate -ErrorAction SilentlyContinue }`},
	"ps2": {"Remove the PowerShell 2.0 engine (finishes after a restart).", `Disable-WindowsOptionalFeature -Online -FeatureName MicrosoftWindowsPowerShellV2Root -NoRestart -WarningAction SilentlyContinue | Out-Null`},
	// Value 2 is the setting without a firmware lock, so it can be turned off again. Windows honours it from build 22621 on.
	"lsa": {"Run LSA as a protected process (finishes after a restart).", `if ([Environment]::OSVersion.Version.Build -lt 22621) { throw 'This needs Windows 11 22H2 or later.' }
Set-ItemProperty -Path 'HKLM:\SYSTEM\CurrentControlSet\Control\Lsa' -Name RunAsPPL -Value 2 -Type DWord`},
	"autologon": {"Turn automatic sign-in off and delete the stored password.", `$k = 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion\Winlogon'
Set-ItemProperty -Path $k -Name AutoAdminLogon -Value '0'
Remove-ItemProperty -Path $k -Name DefaultPassword -ErrorAction SilentlyContinue`},
}

// MacFixes and LinuxFixes are fixed argument vectors keyed by scan check id.
var MacFixes = map[string]struct {
	Does string
	Argv []string
}{
	"firewall":   {"Turn the macOS application firewall on.", []string{"/usr/libexec/ApplicationFirewall/socketfilterfw", "--setglobalstate", "on"}},
	"gatekeeper": {"Turn Gatekeeper on.", []string{"spctl", "--master-enable"}},
	"autoupdate": {"Turn on automatic update checks.", []string{"softwareupdate", "--schedule", "on"}},
	"guest":      {"Turn off the Guest account.", []string{"sysadminctl", "-guestAccount", "off"}},
}

var LinuxFixes = map[string]struct {
	Does string
	Argv []string
}{
	"auto_updates": {"Install unattended-upgrades and turn it on, so security updates install on their own.", []string{"sh", "-c",
		`apt-get install -y unattended-upgrades && printf 'APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "1";\n' > /etc/apt/apt.conf.d/20auto-upgrades`}},
	"ntp": {"Turn on network time synchronisation.", []string{"timedatectl", "set-ntp", "true"}},
	"aslr": {"Turn address-space randomisation on, now and after a restart.", []string{"sh", "-c",
		`printf 'kernel.randomize_va_space = 2\n' > /etc/sysctl.d/60-helm-aslr.conf && sysctl -w kernel.randomize_va_space=2`}},
}

const fixWrap = `# helm:fix
$ErrorActionPreference = 'Stop'
try { %s; @{ ok = $true } | ConvertTo-Json -Compress } catch { @{ ok = $false; message = "$_" } | ConvertTo-Json -Compress }`

func (a *Agent) cmdFixApply(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct {
		ID string `json:"id"`
	}
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	switch {
	case realMac():
		f, ok := MacFixes[args.ID]
		if !ok {
			return nil, errors.New("there is no one-click fix for this setting on macOS")
		}
		return runFix(ctx, f.Argv)
	case realLinux():
		f, ok := LinuxFixes[args.ID]
		if !ok {
			return nil, errors.New("there is no one-click fix for this setting on Linux")
		}
		return runFix(ctx, f.Argv)
	}
	f, ok := WinFixes[args.ID]
	if !ok {
		return nil, errors.New("there is no one-click fix for this setting")
	}
	raw, err := a.psJSON(ctx, fmt.Sprintf(fixWrap, f.Script), nil, 5*time.Minute)
	if err != nil {
		return nil, err
	}
	if err := fixResult(raw); err != nil {
		return nil, err
	}
	return map[string]any{"fixed": args.ID}, nil
}

// A blocked port is one Windows Firewall rule with a fixed name, so the console can show it and take it away again.
// Programs on the PC itself, Helm's own Remote Desktop tunnel included, still reach the port.
const scriptPortBlock = `# helm:portblock
$ErrorActionPreference = 'Stop'
try {
  $port = [int]$env:HELM_A_PORT; $name = "Helm-Block-$port"
  Get-NetFirewallRule -Name $name -ErrorAction SilentlyContinue | Remove-NetFirewallRule
  if ($env:HELM_A_ON -eq '1') {
    if (@(Get-NetFirewallProfile | Where-Object { -not $_.Enabled }).Count -gt 0) { throw 'Windows Firewall is off for at least one kind of network, so a rule would not protect this PC. Turn the firewall on first.' }
    New-NetFirewallRule -Name $name -DisplayName "Helm Cloud: block port $port" -Direction Inbound -Action Block -Protocol TCP -LocalPort $port -Profile Any | Out-Null
  }
  @{ ok = $true } | ConvertTo-Json -Compress
} catch { @{ ok = $false; message = "$_" } | ConvertTo-Json -Compress }`

func (a *Agent) cmdPortBlock(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct {
		Port int  `json:"port"`
		On   bool `json:"on"`
	}
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	if args.Port < 1 || args.Port > 65535 {
		return nil, errors.New("bad port")
	}
	if realMac() || realLinux() {
		return nil, errors.New("blocking a port from the console works on Windows only")
	}
	on := "0"
	if args.On {
		on = "1"
	}
	raw, err := a.psJSON(ctx, scriptPortBlock, map[string]string{"HELM_A_PORT": strconv.Itoa(args.Port), "HELM_A_ON": on}, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	if err := fixResult(raw); err != nil {
		return nil, err
	}
	return map[string]any{"port": args.Port, "blocked": args.On}, nil
}

func fixResult(raw json.RawMessage) error {
	var r struct {
		OK      bool   `json:"ok"`
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &r) != nil {
		return errors.New("unexpected result from the fix")
	}
	if !r.OK {
		return errors.New(firstLines(r.Message, 400))
	}
	return nil
}

func fixAvailable(os, id string) bool {
	switch os {
	case "darwin":
		_, ok := MacFixes[id]
		return ok
	case "linux":
		_, ok := LinuxFixes[id]
		return ok
	}
	_, ok := WinFixes[id]
	return ok
}
