package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"helm/internal/proto"
)

// Disk encryption of the system drive: BitLocker on Windows, FileVault on a Mac; on Linux only the state is read.
//
// The rule that everything here follows: a PC must never end up locked by a key that only the PC knows. On Windows the
// recovery key is made first, sent to the server, and only when the server has it on disk does the encryption start. On
// a Mac the key exists only once macOS has turned FileVault on, so it stays in a file that only root can read until the
// server has it.

const escrowWait = 45 * time.Second

// diskFrame handles a TDisk frame from the server.
func (a *Agent) diskFrame(ctx context.Context, f proto.Frame) {
	switch f.Name {
	case proto.DiskStored:
		if ch, ok := a.escrows.Load(f.ID); ok {
			select {
			case ch.(chan string) <- f.Err:
			default:
			}
		}
	case proto.DiskAsk:
		go a.diskTell(ctx)
	case proto.DiskCheck:
		go func() {
			a.sendFrame(proto.Frame{T: proto.TDisk, Name: proto.DiskChecked, ID: f.ID, Msg: checkFileVaultKey(ctx, f.Msg)})
		}()
	}
}

// diskTell reports the state and every key the agent can read.
func (a *Agent) diskTell(ctx context.Context) {
	a.diskMu.Lock()
	defer a.diskMu.Unlock()
	r, err := a.diskState(ctx)
	if err != nil {
		a.log.Printf("disk encryption: %v", err)
		r = proto.DiskReport{State: proto.DiskUnknown, Why: err.Error()}
	}
	if len(r.Keys) == 0 {
		a.sendFrame(proto.Frame{T: proto.TDisk, Name: proto.DiskReportT, Data: mustJSON(r)})
		return
	}
	if err := a.escrow(ctx, r); err != nil {
		a.log.Printf("recovery key not stored: %v", err)
		return
	}
	if r.Kind == proto.DiskFileVault {
		_ = os.Remove(a.fileVaultPending()) // the server has it now
	}
}

// escrow sends a report with keys and returns only once the server has them safely on its disk.
func (a *Agent) escrow(ctx context.Context, r proto.DiskReport) error {
	id := randToken()
	ch := make(chan string, 1)
	a.escrows.Store(id, ch)
	defer a.escrows.Delete(id)
	a.sendFrame(proto.Frame{T: proto.TDisk, Name: proto.DiskReportT, ID: id, Data: mustJSON(r)})
	select {
	case msg := <-ch:
		if msg != "" {
			return errors.New(msg)
		}
		return nil
	case <-time.After(escrowWait):
		return errors.New("the server did not confirm that it stored the recovery key")
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *Agent) diskState(ctx context.Context) (proto.DiskReport, error) {
	switch {
	case realMac():
		return a.fileVaultState(ctx)
	case realLinux():
		return linuxDiskState(ctx)
	}
	return a.bitLocker(ctx, "state", nil)
}

func (a *Agent) cmdDiskEncrypt(ctx context.Context, c *cmdCtx) (any, error) {
	a.diskMu.Lock()
	defer a.diskMu.Unlock()
	switch {
	case realMac():
		return a.fileVaultOn(ctx)
	case realLinux():
		return nil, errors.New("an installed Linux system cannot be encrypted afterwards")
	}
	c.progress("Checking the PC...")
	before, err := a.bitLocker(ctx, "state", nil)
	if err != nil {
		return nil, err
	}
	if before.State != proto.DiskOff || !before.CanTurn {
		if before.Why != "" {
			return nil, errors.New(before.Why)
		}
		return nil, errors.New("the system drive is already encrypted, or encryption is under way")
	}
	c.progress("Making a recovery key...")
	r, err := a.bitLocker(ctx, "prepare", nil)
	if err != nil {
		return nil, err
	}
	if len(r.Keys) == 0 {
		return nil, errors.New("Windows did not make a recovery key, so nothing was encrypted")
	}
	c.progress("Storing the recovery key on the server...")
	if err := a.escrow(ctx, r); err != nil {
		a.dropKeys(newKeys(before, r))
		return nil, fmt.Errorf("nothing was encrypted: %w", err)
	}
	c.progress("Turning BitLocker on...")
	if r, err = a.bitLocker(ctx, "start", nil); err != nil {
		return nil, err
	}
	a.sendState(r)
	return map[string]string{"state": r.State}, nil
}

// cmdDiskRotate replaces the named recovery keys by a new one. The old ones are removed only after the server has the new.
func (a *Agent) cmdDiskRotate(ctx context.Context, c *cmdCtx) (any, error) {
	var args struct {
		IDs []string `json:"ids"`
	}
	if err := decode(c.args, &args); err != nil {
		return nil, err
	}
	for _, id := range args.IDs {
		if !reKeyID.MatchString(id) {
			return nil, errors.New("bad key ID")
		}
	}
	if len(args.IDs) == 0 {
		return nil, errors.New("no key given")
	}
	if realUnix() {
		return nil, errors.New("replacing a recovery key works on Windows only")
	}
	a.diskMu.Lock()
	defer a.diskMu.Unlock()
	before, err := a.bitLocker(ctx, "state", nil)
	if err != nil {
		return nil, err
	}
	if before.State != proto.DiskOn {
		return nil, errors.New("the system drive is not fully encrypted and protected at the moment")
	}
	r, err := a.bitLocker(ctx, "add", nil)
	if err != nil {
		return nil, err
	}
	added := newKeys(before, r)
	if len(added) == 0 {
		return nil, errors.New("Windows did not make a new recovery key")
	}
	if err := a.escrow(ctx, r); err != nil {
		a.dropKeys(added)
		return nil, fmt.Errorf("the recovery key was not replaced: %w", err)
	}
	if r, err = a.bitLocker(ctx, "drop", args.IDs); err != nil {
		return nil, fmt.Errorf("the new recovery key is stored, but the old one could not be removed: %w", err)
	}
	if err := a.escrow(ctx, r); err != nil { // tells the server which keys are left
		a.log.Printf("disk encryption: %v", err)
	}
	return map[string]bool{"replaced": true}, nil
}

var reKeyID = regexp.MustCompile(`^[0-9A-Fa-f-]{36}$`)

// newKeys returns the IDs of the keys in after that were not there before.
func newKeys(before, after proto.DiskReport) []string {
	old := map[string]bool{}
	for _, k := range before.Keys {
		old[k.ID] = true
	}
	var out []string
	for _, k := range after.Keys {
		if !old[k.ID] {
			out = append(out, strings.Trim(k.ID, "{}"))
		}
	}
	return out
}

// dropKeys takes keys away that the server never got. It must work although the connection has just been lost.
func (a *Agent) dropKeys(ids []string) {
	if len(ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := a.bitLocker(ctx, "drop", ids); err != nil {
		a.log.Printf("could not remove an unused recovery key: %v", err)
	}
}

// sendState reports the state alone. Without keys the report must not claim to list them all.
func (a *Agent) sendState(r proto.DiskReport) {
	r.Keys, r.All = nil, false
	a.sendFrame(proto.Frame{T: proto.TDisk, Name: proto.DiskReportT, Data: mustJSON(r)})
}

// ---- Windows ----

// scriptBitLocker works on Win32_EncryptableVolume, which every edition has, also Home with Device encryption. It ends
// with the state and the recovery keys, whatever it did before.
const scriptBitLocker = `# helm:bitlocker
$ErrorActionPreference = 'Stop'
$drive = $env:HELM_A_DRIVE; if (-not $drive) { $drive = $env:SystemDrive }
$act = $env:HELM_A_ACT
function Call($name, $a) {
  if ($a) { $r = Invoke-CimMethod -InputObject $script:v -MethodName $name -Arguments $a } else { $r = Invoke-CimMethod -InputObject $script:v -MethodName $name }
  if ($r.ReturnValue -ne 0) {
    $code = '0x{0:X8}' -f [uint32]$r.ReturnValue
    $text = try { ([ComponentModel.Win32Exception][int]("0x{0:X8}" -f [uint32]$r.ReturnValue)).Message } catch { '' }
    throw "Windows refused ($name, $code). $text"
  }
  $r
}
try {
  $out = @{ kind = 'bitlocker'; volume = $drive; state = 'unknown'; percent = 0; canTurn = $false; why = ''; failed = $false; all = $false; keys = @() }
  $script:v = $null
  try { $script:v = Get-CimInstance -Namespace 'root/cimv2/Security/MicrosoftVolumeEncryption' -ClassName Win32_EncryptableVolume -Filter "DriveLetter='$drive'" } catch { }
  if (-not $script:v) {
    $out.why = 'BitLocker is not available on this PC. On Windows Server it is a feature that has to be installed first.'
    @{ ok = $true; report = $out } | ConvertTo-Json -Compress -Depth 5; return
  }
  if ($act -eq 'prepare') {
    $have = @((Call 'GetKeyProtectors' @{ KeyProtectorType = [uint32]3 }).VolumeKeyProtectorID | Where-Object { $_ })
    if ($have.Count -eq 0) { Call 'ProtectKeyWithNumericalPassword' @{ FriendlyName = 'Helm Cloud' } | Out-Null }
  }
  if ($act -eq 'add') { Call 'ProtectKeyWithNumericalPassword' @{ FriendlyName = 'Helm Cloud' } | Out-Null }
  if ($act -eq 'drop') {
    $want = @($env:HELM_A_IDS -split ',' | ForEach-Object { "{$_}" })
    foreach ($id in @((Call 'GetKeyProtectors' @{ KeyProtectorType = [uint32]3 }).VolumeKeyProtectorID | Where-Object { $_ })) {
      if ($want -contains $id) { Call 'DeleteKeyProtector' @{ VolumeKeyProtectorID = $id } | Out-Null }
    }
  }
  if ($act -eq 'start') {
    $tpm = @((Call 'GetKeyProtectors' @{ KeyProtectorType = [uint32]1 }).VolumeKeyProtectorID | Where-Object { $_ })
    if ($tpm.Count -eq 0) { Call 'ProtectKeyWithTPM' $null | Out-Null }
    Call 'EncryptAfterHardwareTest' @{ EncryptionMethod = [uint32]0; EncryptionFlags = [uint32]1 } | Out-Null
  }
  $c = Call 'GetConversionStatus' $null
  $p = Call 'GetProtectionStatus' $null
  $out.percent = [int]$c.EncryptionPercentage
  switch ([int]$c.ConversionStatus) {
    0 { $out.state = 'off' }
    1 { if ([int]$p.ProtectionStatus -eq 1) { $out.state = 'on' } else { $out.state = 'paused' } }
    2 { $out.state = 'encrypting' }
    3 { $out.state = 'decrypting' }
    4 { $out.state = 'encrypting' }
    5 { $out.state = 'decrypting' }
  }
  if ($out.state -eq 'off') {
    $test = 0; try { $test = [int](Call 'GetHardwareTestStatus' $null).TestStatus } catch { }
    if ($test -eq 2) { $out.state = 'restart' }
    else {
      if ($test -eq 1) { $out.failed = $true }
      $sku = [int](Get-CimInstance Win32_OperatingSystem).OperatingSystemSKU
      $t = $null; try { $t = Get-Tpm } catch { }
      if (@(98, 99, 100, 101) -contains $sku) { $out.why = 'This PC runs Windows Home, which has no BitLocker. If the PC supports it, turn on Device encryption at the PC, under Settings, Privacy & security.' }
      elseif (-not $t -or -not $t.TpmPresent) { $out.why = 'This PC has no TPM security chip, or it is switched off in the BIOS.' }
      elseif (-not $t.TpmReady) { $out.why = 'The TPM security chip of this PC is not ready for use. Open tpm.msc at the PC to prepare it.' }
      else {
        $out.canTurn = $true
        if ($out.failed) { $out.why = 'Windows tested the TPM at the last restart and the test failed, so nothing was encrypted.' }
      }
    }
  }
  $keys = @()
  foreach ($id in @((Call 'GetKeyProtectors' @{ KeyProtectorType = [uint32]3 }).VolumeKeyProtectorID | Where-Object { $_ })) {
    $keys += @{ id = "$id"; key = "$((Call 'GetKeyProtectorNumericalPassword' @{ VolumeKeyProtectorID = $id }).NumericalPassword)" }
  }
  $out.keys = $keys; $out.all = $true
  @{ ok = $true; report = $out } | ConvertTo-Json -Compress -Depth 5
} catch { @{ ok = $false; message = "$_" } | ConvertTo-Json -Compress }`

// bitLocker runs the script. Its output holds recovery keys, so it must never become part of an error or the log.
func (a *Agent) bitLocker(ctx context.Context, act string, ids []string) (proto.DiskReport, error) {
	env := map[string]string{"HELM_A_ACT": act, "HELM_A_DRIVE": os.Getenv("HELM_TEST_DRIVE"), "HELM_A_IDS": strings.ToUpper(strings.Join(ids, ","))}
	if _, ok := fixtureFor(scriptBitLocker); ok {
		return parseBitLocker(fakeBitLocker(a, act, ids))
	}
	res, err := a.runScript(ctx, scriptOpts{shell: "powershell", script: scriptBitLocker, env: env, timeout: 90 * time.Second, internal: true})
	if err != nil {
		return proto.DiskReport{}, err
	}
	if res.TimedOut {
		return proto.DiskReport{}, errors.New("Windows did not answer in time")
	}
	return parseBitLocker(res.Stdout)
}

func parseBitLocker(out string) (proto.DiskReport, error) {
	var r struct {
		OK      bool             `json:"ok"`
		Message string           `json:"message"`
		Report  proto.DiskReport `json:"report"`
	}
	if json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(out, "\ufeff"))), &r) != nil {
		return proto.DiskReport{}, errors.New("BitLocker could not be read")
	}
	if !r.OK {
		return proto.DiskReport{}, errors.New(firstLines(r.Message, 400))
	}
	return r.Report, nil
}

// ---- macOS ----

func (a *Agent) fileVaultPending() string { return filepath.Join(a.cfg.DataDir, "filevault-key.plist") }

var reFVKey = regexp.MustCompile(`<key>RecoveryKey</key>\s*<string>([^<]+)</string>`)

// parseFVPlist takes the recovery key out of the file that fdesetup writes.
func parseFVPlist(b []byte) string {
	m := reFVKey.FindSubmatch(b)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(string(m[1])))
}

// parseFVStatus reads "fdesetup status" and "fdesetup showdeferralinfo".
func parseFVStatus(status, deferral string) (state string, pct int) {
	switch {
	case strings.Contains(status, "Decryption in progress"):
		state = proto.DiskDecrypting
	case strings.Contains(status, "Encryption in progress"):
		state = proto.DiskEncrypting
	case strings.Contains(status, "FileVault is On"):
		return proto.DiskOn, 100
	case strings.Contains(status, "FileVault is Off"):
		if d := strings.TrimSpace(deferral); strings.Contains(status, "Deferred enablement") || (d != "" && !strings.Contains(strings.ToLower(d), "not found")) {
			return proto.DiskWaiting, 0
		}
		return proto.DiskOff, 0
	default:
		return proto.DiskUnknown, 0
	}
	if m := regexp.MustCompile(`Percent completed = (\d+)`).FindStringSubmatch(status); m != nil {
		_, _ = fmt.Sscan(m[1], &pct)
	}
	return state, pct
}

// checkFileVaultKey asks macOS whether a key someone typed into the console opens this Mac. The key goes in through
// standard input, so it does not show up in the list of processes.
func checkFileVaultKey(ctx context.Context, key string) string {
	k, ok := proto.CleanDiskKey(proto.DiskFileVault, proto.DiskKey{Key: key})
	if !ok {
		return "false"
	}
	if !realMac() {
		return "unknown"
	}
	return askFileVault(ctx, k.Key)
}
