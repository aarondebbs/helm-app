//go:build !windows

package agent

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"helm/internal/proto"
)

func unixHealth(ctx context.Context) (any, error) {
	if realMac() {
		return macHealth(ctx)
	}
	return linuxHealth(ctx), nil
}

// ---- Linux ----

func smartctlPath() string {
	for _, p := range []string{"/usr/sbin/smartctl", "/usr/bin/smartctl", "/sbin/smartctl", "/usr/local/sbin/smartctl"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func linuxHealth(ctx context.Context) proto.Health {
	h := proto.Health{Disks: []proto.DiskHealth{}, Batteries: sysBatteries("/sys/class/power_supply")}
	tool := smartctlPath()
	ents, _ := os.ReadDir("/sys/block")
	for _, e := range ents {
		n := e.Name()
		if strings.HasPrefix(n, "mmcblk") {
			if !strings.Contains(n, "boot") {
				h.Disks = append(h.Disks, sysMMC("/sys/block/"+n, n))
			}
			continue
		}
		if !strings.HasPrefix(n, "sd") && !strings.HasPrefix(n, "nvme") && !strings.HasPrefix(n, "hd") && !strings.HasPrefix(n, "vd") && !strings.HasPrefix(n, "xvd") {
			continue // loop, ram, dm, md, zram, cd drives
		}
		d := sysDisk("/sys/block/"+n, n)
		if d.Size == 0 {
			continue // an empty card reader
		}
		virtual := strings.HasPrefix(n, "vd") || strings.HasPrefix(n, "xvd") || virtualDisk(d.Model)
		if virtual {
			d.Bus, d.Kind = "Virtual", ""
		}
		if !virtual && tool == "" {
			h.NeedsTool = true
		}
		if !virtual && tool != "" {
			// smartctl puts findings about the drive in its exit code, so the output counts, not the code
			if out, _ := lrun(ctx, time.Minute, nil, tool, "-j", "-a", "/dev/"+n); out != "" {
				parseSmartctl([]byte(out), &d)
			}
		}
		h.Disks = append(h.Disks, d)
	}
	return h
}

// virtualDisk recognises the disks of virtual machines, which have no condition to report.
func virtualDisk(model string) bool {
	m := strings.ToLower(model)
	for _, w := range []string{"virtual", "vbox", "vmware", "qemu"} {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
}

func sysDisk(dir, name string) proto.DiskHealth {
	d := proto.DiskHealth{Model: strings.TrimSpace(readFile(dir + "/device/model")), Serial: readFile(dir + "/device/serial")}
	if d.Model == "" {
		d.Model = name
	}
	d.ID = diskID(d.Serial, name)
	blocks, _ := strconv.ParseUint(readFile(dir+"/size"), 10, 64)
	d.Size = blocks * 512
	switch readFile(dir + "/queue/rotational") {
	case "0":
		d.Kind = "ssd"
	case "1":
		d.Kind = "hdd"
	}
	if strings.HasPrefix(name, "nvme") {
		d.Bus, d.Kind = "NVMe", "ssd"
	}
	return d
}

// sysMMC reads built-in flash memory (eMMC). SD cards show up the same way but do not tell anything about their wear.
func sysMMC(dir, name string) proto.DiskHealth {
	d := sysDisk(dir, name)
	if m := readFile(dir + "/device/name"); m != "" {
		d.Model = m
	}
	d.Kind, d.Bus = "ssd", readFile(dir+"/device/type")
	worst := int64(0)
	for _, f := range strings.Fields(readFile(dir + "/device/life_time")) { // steps of 10%: 0x01 is 0 to 10% used
		if v, err := strconv.ParseInt(f, 0, 64); err == nil && v > worst {
			worst = v
		}
	}
	if worst > 0 {
		d.Wear, d.Verdict = ptr(int(min(worst-1, 10)*10)), "ok"
	}
	switch v, _ := strconv.ParseInt(readFile(dir+"/device/pre_eol_info"), 0, 64); v {
	case 1:
		d.Verdict = "ok"
	case 2:
		d.Verdict = "warning"
	case 3:
		d.Verdict = "failing"
	}
	return d
}

// parseSmartctl adds what smartctl -j -a says about a drive.
func parseSmartctl(b []byte, d *proto.DiskHealth) {
	var r struct {
		Device struct{ Protocol string }
		Model  string                 `json:"model_name"`
		Serial string                 `json:"serial_number"`
		Rate   *int                   `json:"rotation_rate"`
		Status *struct{ Passed bool } `json:"smart_status"`
		ATA    struct {
			Table []struct {
				ID  int
				Raw struct{ Value uint64 }
			}
		} `json:"ata_smart_attributes"`
		NVMe *struct {
			Critical int     `json:"critical_warning"`
			Spare    *int    `json:"available_spare"`
			Used     *int    `json:"percentage_used"`
			Media    *uint64 `json:"media_errors"`
		} `json:"nvme_smart_health_information_log"`
		Temp  struct{ Current *int }  `json:"temperature"`
		Hours struct{ Hours *uint64 } `json:"power_on_time"`
	}
	if json.Unmarshal(b, &r) != nil {
		return
	}
	if r.Model != "" {
		d.Model = r.Model
	}
	if r.Serial != "" {
		d.Serial, d.ID = r.Serial, r.Serial
	}
	if r.Rate != nil {
		d.Kind = "hdd"
		if *r.Rate == 0 {
			d.Kind = "ssd"
		}
	}
	if d.Bus == "" {
		d.Bus = map[string]string{"ATA": "SATA", "NVMe": "NVMe", "SCSI": "SCSI"}[r.Device.Protocol]
	}
	if len(r.ATA.Table) > 0 {
		sm := smartAttrs{}
		for _, a := range r.ATA.Table {
			sm[a.ID] = a.Raw.Value
		}
		sm.into(d)
	}
	if n := r.NVMe; n != nil {
		d.Critical, d.Spare, d.Wear, d.Uncorrect = n.Critical, n.Spare, n.Used, n.Media
	}
	d.Temp, d.Hours = r.Temp.Current, r.Hours.Hours
	if r.Status != nil {
		d.Verdict = "ok"
		// an NVMe drive also "fails" this check when it is only too warm (bit 1)
		if !r.Status.Passed && (r.NVMe == nil || r.NVMe.Critical&^2 != 0) {
			d.Verdict = "failing"
		}
	}
}

// sysBatteries reads the PC's own batteries, not those of mice and headsets.
func sysBatteries(root string) []proto.BatteryHealth {
	out := []proto.BatteryHealth{}
	dirs, _ := filepath.Glob(root + "/*")
	for _, p := range dirs {
		if readFile(p+"/type") != "Battery" || readFile(p+"/scope") == "Device" || readFile(p+"/present") == "0" {
			continue
		}
		b := proto.BatteryHealth{ID: diskID(readFile(p+"/serial_number"), filepath.Base(p)), Model: readFile(p + "/model_name")}
		for _, k := range []string{"energy", "charge"} {
			if b.Capacity == nil {
				b.Capacity = capacityPct(readFile(p+"/"+k+"_full"), readFile(p+"/"+k+"_full_design"))
			}
		}
		if n, err := strconv.Atoi(readFile(p + "/cycle_count")); err == nil && n > 0 {
			b.Cycles = &n
		}
		out = append(out, b)
	}
	return out
}

// ---- macOS ----

func macHealth(ctx context.Context) (proto.Health, error) {
	h := proto.Health{Disks: []proto.DiskHealth{}, Batteries: []proto.BatteryHealth{}}
	out, err := lrun(ctx, time.Minute, nil, "diskutil", "list", "-plist", "physical")
	if err != nil {
		return h, err
	}
	for _, name := range plistValues(out)["WholeDisks"] {
		if !regexp.MustCompile(`^disk\d+$`).MatchString(name) {
			continue
		}
		if info, err := lrun(ctx, time.Minute, nil, "diskutil", "info", "-plist", name); err == nil {
			h.Disks = append(h.Disks, parseDiskutil(info, name))
		}
	}
	if out, err := lrun(ctx, time.Minute, nil, "system_profiler", "SPPowerDataType", "-json"); err == nil {
		h.Batteries = append(h.Batteries, parseMacPower([]byte(out))...)
	}
	return h, nil
}

// plistValues flattens an XML property list: every key with the simple values that follow it, at any depth.
func plistValues(s string) map[string][]string {
	out := map[string][]string{}
	dec := xml.NewDecoder(strings.NewReader(s))
	dec.Strict = false
	key := ""
	for {
		t, err := dec.Token()
		if err != nil {
			return out
		}
		el, ok := t.(xml.StartElement)
		if !ok {
			continue
		}
		switch el.Name.Local {
		case "key", "string", "integer", "real":
			var v string
			if dec.DecodeElement(&v, &el) != nil {
				return out
			}
			if el.Name.Local == "key" {
				key = v
			} else {
				out[key] = append(out[key], strings.TrimSpace(v))
			}
		case "true", "false":
			out[key] = append(out[key], el.Name.Local)
		}
	}
}

func parseDiskutil(s, name string) proto.DiskHealth {
	v := plistValues(s)
	get := func(k string) string {
		if len(v[k]) > 0 {
			return v[k][0]
		}
		return ""
	}
	num := func(k string) *int {
		if n, err := strconv.Atoi(get(k)); err == nil {
			return &n
		}
		return nil
	}
	d := proto.DiskHealth{ID: name, Model: firstNonEmpty(get("MediaName"), get("IORegistryEntryName"), name), Bus: get("BusProtocol")}
	d.Size, _ = strconv.ParseUint(firstNonEmpty(get("TotalSize"), get("Size")), 10, 64)
	switch get("SolidState") {
	case "true":
		d.Kind = "ssd"
	case "false":
		d.Kind = "hdd"
	}
	switch get("SMARTStatus") {
	case "Verified":
		d.Verdict = "ok"
	case "Failing":
		d.Verdict = "failing"
	default: // "Not Supported": most USB drives
		return d
	}
	d.Wear, d.Spare = num("PERCENTAGE_USED"), num("AVAILABLE_SPARE")
	if n := num("MEDIA_ERRORS_0"); n != nil && *n >= 0 {
		d.Uncorrect = ptr(uint64(*n))
	}
	if n := num("POWER_ON_HOURS_0"); n != nil && *n > 0 {
		d.Hours = ptr(uint64(*n))
	}
	if n := num("TEMPERATURE"); n != nil && *n > 273 { // Kelvin
		d.Temp = ptr(*n - 273)
	}
	return d
}

func parseMacPower(b []byte) []proto.BatteryHealth {
	var r struct {
		Items []struct {
			Health map[string]any `json:"sppower_battery_health_info"`
			Model  map[string]any `json:"sppower_battery_model_info"`
		} `json:"SPPowerDataType"`
	}
	if json.Unmarshal(b, &r) != nil {
		return nil
	}
	var out []proto.BatteryHealth
	for _, it := range r.Items {
		if it.Health == nil {
			continue
		}
		x := proto.BatteryHealth{ID: diskID(str(it.Model, "sppower_battery_serial_number"), "battery"), Model: str(it.Model, "sppower_battery_device_name")}
		if n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(str(it.Health, "sppower_battery_health_maximum_capacity")), "%")); err == nil && n > 0 {
			x.Capacity = &n
		}
		if n, err := strconv.Atoi(str(it.Health, "sppower_battery_cycle_count")); err == nil && n > 0 {
			x.Cycles = &n
		}
		switch strings.ToLower(str(it.Health, "sppower_battery_health")) {
		case "poor", "check battery", "service", "service battery", "service recommended", "replace soon", "replace now":
			x.Service = true
		}
		out = append(out, x)
	}
	return out
}
