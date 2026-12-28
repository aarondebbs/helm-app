package agent

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"helm/internal/proto"
)

// Hardware health: what the disks and the battery say about their own condition. Windows and macOS can be asked with
// what they come with; Linux needs smartctl (smartmontools) for disks, which is only installed when the owner asks.

func (a *Agent) healthHandlers() map[string]handlerFn {
	return map[string]handlerFn{"health.check": a.cmdHealthCheck, "health.setup": a.cmdHealthSetup}
}

func (a *Agent) cmdHealthCheck(ctx context.Context, c *cmdCtx) (any, error) {
	if realUnix() {
		return unixHealth(ctx)
	}
	raw, err := a.psJSON(ctx, scriptHealth, nil, 2*time.Minute)
	if err != nil {
		return nil, err
	}
	return parseWinHealth(raw)
}

// cmdHealthSetup installs the tool that reads disk health on Linux.
func (a *Agent) cmdHealthSetup(ctx context.Context, c *cmdCtx) (any, error) {
	if !realLinux() {
		return nil, errors.New("this PC needs no extra tool to check its disks")
	}
	if !haveBin("smartctl") {
		if out, err := installPackages(ctx, c, []string{"--no-install-recommends", "smartmontools"}, []string{"smartmontools"}, []string{"smartmontools"}); err != nil {
			return nil, errors.New("smartmontools could not be installed: " + firstLines(lastLines(out, 4)+" "+err.Error(), 400))
		}
		if !haveBin("smartctl") {
			return nil, errors.New("smartmontools was installed, but smartctl is still missing")
		}
	}
	c.progress("Checking the disks")
	return unixHealth(ctx)
}

func ptr[T any](v T) *T { return &v }

func diskID(serial, fallback string) string {
	if s := strings.TrimSpace(serial); s != "" {
		return s
	}
	return fallback
}

// ---- SMART attributes of SATA drives ----

// The attributes that tell a failing drive apart: replaced, unreadable and uncorrectable sectors. Others, such as
// command timeouts (188), are left out because makers pack several numbers into them.
func (sm smartAttrs) into(d *proto.DiskHealth) {
	get := func(id int) *uint64 {
		if v, ok := sm[id]; ok {
			return ptr(v & 0xffffffff)
		}
		return nil
	}
	d.Realloc, d.Pending, d.Uncorrect = get(5), get(197), get(198)
	if r := get(187); r != nil && (d.Uncorrect == nil || *r > *d.Uncorrect) {
		d.Uncorrect = r
	}
}

type smartAttrs map[int]uint64 // attribute id -> raw value

// parseSmartTable reads the 512-byte attribute table that SATA drives return: a version, then 30 entries of 12 bytes.
func parseSmartTable(b []byte) smartAttrs {
	out := smartAttrs{}
	for i := 2; i+12 <= len(b) && i < 2+30*12; i += 12 {
		if id := int(b[i]); id != 0 {
			raw := append(append([]byte{}, b[i+5:i+11]...), 0, 0)
			out[id] = binary.LittleEndian.Uint64(raw)
		}
	}
	return out
}

// ---- Windows ----

const scriptHealth = `# helm:health
$ErrorActionPreference='SilentlyContinue'
$pred=@{}; foreach($p in @(Get-CimInstance -Namespace root/wmi -ClassName MSStorageDriver_FailurePredictStatus)){ $pred["$($p.InstanceName)".ToUpper()]=[bool]$p.PredictFailure }
$data=@{}; foreach($p in @(Get-CimInstance -Namespace root/wmi -ClassName MSStorageDriver_FailurePredictData)){ if($p.VendorSpecific){ $data["$($p.InstanceName)".ToUpper()]=[Convert]::ToBase64String([byte[]]$p.VendorSpecific) } }
$pnp=@{}; foreach($d in @(Get-CimInstance Win32_DiskDrive)){ $pnp["$($d.Index)"]="$($d.PNPDeviceID)".ToUpper()+'_0' }
$disks=@(foreach($d in @(Get-PhysicalDisk)){
  $r=$d | Get-StorageReliabilityCounter | Select-Object -First 1
  $k=$pnp["$($d.DeviceId)"]
  [pscustomobject]@{ number="$($d.DeviceId)"; model="$($d.FriendlyName)"; serial="$($d.SerialNumber)"; bus="$($d.BusType)"; media="$($d.MediaType)"; size=[uint64]$d.Size; health="$($d.HealthStatus)"
    wear=$r.Wear; temp=$r.Temperature; hours=$r.PowerOnHours; readErrors=$r.ReadErrorsUncorrected; writeErrors=$r.WriteErrorsUncorrected
    predict=$(if($k -and $pred.ContainsKey($k)){$pred[$k]}else{$null}); smart=$(if($k -and $data.ContainsKey($k)){$data[$k]}else{''}) }
})
$bat=''
if(@(Get-CimInstance Win32_Battery).Count -gt 0){
  $f=Join-Path $env:TEMP ('helm-battery-'+[guid]::NewGuid().ToString('N')+'.xml')
  $null = & "$env:SystemRoot\System32\powercfg.exe" /batteryreport /output $f /xml
  if(Test-Path $f){ $x=[IO.File]::ReadAllText($f); Remove-Item $f -Force; $m=[regex]::Match($x,'(?s)<Batteries>.*?</Batteries>'); if($m.Success){ $bat=$m.Value } }
}
ConvertTo-Json -InputObject ([pscustomobject]@{ disks=$disks; batteries=$bat }) -Compress -Depth 4
`

type winDisk struct {
	Number, Model, Serial, Bus, Media, Health, Smart string
	Size                                             uint64
	Wear, Temp                                       *int
	Hours, ReadErrors, WriteErrors                   *uint64
	Predict                                          *bool
}

func parseWinHealth(raw []byte) (proto.Health, error) {
	h := proto.Health{Disks: []proto.DiskHealth{}, Batteries: []proto.BatteryHealth{}}
	var in struct {
		Disks     []winDisk
		Batteries string
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return h, errors.New("unexpected answer from Windows: " + err.Error())
	}
	for _, w := range in.Disks {
		serial := strings.TrimRight(strings.TrimSpace(w.Serial), ".")
		d := proto.DiskHealth{ID: diskID(serial, "disk"+w.Number), Model: w.Model, Serial: serial, Bus: w.Bus, Size: w.Size}
		switch strings.ToUpper(w.Media) {
		case "SSD", "HDD":
			d.Kind = strings.ToLower(w.Media)
		}
		nvme := strings.EqualFold(w.Bus, "NVMe")
		if nvme {
			d.Kind = "ssd"
		}
		if t, err := base64.StdEncoding.DecodeString(w.Smart); err == nil && len(t) > 0 {
			parseSmartTable(t).into(&d)
		}
		if nvme && w.Wear != nil { // other drives count this in ways that cannot be relied on
			d.Wear = w.Wear
		}
		if d.Realloc == nil && d.Uncorrect == nil && (w.ReadErrors != nil || w.WriteErrors != nil) {
			var n uint64
			for _, v := range []*uint64{w.ReadErrors, w.WriteErrors} {
				if v != nil {
					n += *v
				}
			}
			d.Uncorrect = &n
		}
		if w.Temp != nil && *w.Temp > 0 {
			d.Temp = w.Temp
		}
		if w.Hours != nil && *w.Hours > 0 {
			d.Hours = w.Hours
		}
		// Windows calls every disk healthy that does not complain, virtual ones and card readers too. That only counts
		// when the drive itself answered.
		answered := w.Predict != nil || d.Wear != nil || d.Realloc != nil || d.Pending != nil
		switch {
		case w.Predict != nil && *w.Predict, strings.EqualFold(w.Health, "Unhealthy"):
			d.Verdict = "failing"
		case strings.EqualFold(w.Health, "Warning"):
			d.Verdict = "warning"
		case answered:
			d.Verdict = "ok"
		}
		h.Disks = append(h.Disks, d)
	}
	h.Batteries = append(h.Batteries, parseBatteryReport(in.Batteries)...)
	return h, nil
}

// parseBatteryReport reads the <Batteries> part of powercfg /batteryreport /xml.
func parseBatteryReport(s string) []proto.BatteryHealth {
	var r struct {
		Battery []struct {
			ID     string `xml:"Id"`
			Serial string `xml:"SerialNumber"`
			Design string `xml:"DesignCapacity"`
			Full   string `xml:"FullChargeCapacity"`
			Cycles string `xml:"CycleCount"`
		} `xml:"Battery"`
	}
	if s == "" || xml.Unmarshal([]byte(s), &r) != nil {
		return nil
	}
	var out []proto.BatteryHealth
	for i, b := range r.Battery {
		x := proto.BatteryHealth{ID: diskID(b.Serial, "battery"+strconv.Itoa(i)), Model: strings.TrimSpace(b.ID)}
		x.Capacity = capacityPct(b.Full, b.Design)
		if n, err := strconv.Atoi(strings.TrimSpace(b.Cycles)); err == nil && n > 0 { // 0: the battery does not count
			x.Cycles = &n
		}
		out = append(out, x)
	}
	return out
}

// capacityPct is what a battery holds now as a percentage of what it held when new.
func capacityPct(full, design string) *int {
	f, err1 := strconv.ParseFloat(strings.TrimSpace(full), 64)
	d, err2 := strconv.ParseFloat(strings.TrimSpace(design), 64)
	if err1 != nil || err2 != nil || f <= 0 || d <= 0 {
		return nil
	}
	return ptr(min(100, int(math.Round(f/d*100))))
}
