//go:build !windows

package agent

import (
	"os"
	"path/filepath"
	"testing"

	"helm/internal/proto"
)

func TestWinHealth(t *testing.T) {
	t.Setenv("HELM_FAKE_HEALTH", "bad")
	h, err := parseWinHealth([]byte(fixtureHealth()))
	if err != nil || len(h.Disks) != 2 || len(h.Batteries) != 1 {
		t.Fatalf("%+v %v", h, err)
	}
	if d := h.Disks[0]; d.Verdict != "ok" || *d.Wear != 7 || d.Kind != "ssd" || d.ID != "S64DNL0T512345" {
		t.Errorf("good disk: %+v", d)
	}
	if d := h.Disks[1]; d.Verdict != "failing" || *d.Realloc != 24 || *d.Pending != 8 || *d.Uncorrect != 8 {
		t.Errorf("failing disk: %+v", d)
	}
	if b := h.Batteries[0]; *b.Capacity != 63 || *b.Cycles != 812 {
		t.Errorf("battery: %+v", b)
	}
	// a virtual disk is "Healthy" to Windows but reports nothing itself
	h, err = parseWinHealth([]byte(`{"disks":[{"number":"0","model":"Msft Virtual Disk","serial":"","bus":"SAS","media":"Unspecified","size":1,"health":"Healthy","wear":null,"temp":null,"hours":null,"readErrors":null,"writeErrors":null,"predict":null,"smart":""}],"batteries":""}`))
	if err != nil || h.Disks[0].Verdict != "" || h.Disks[0].ID != "disk0" {
		t.Errorf("virtual disk: %+v %v", h, err)
	}
	if h, err = parseWinHealth([]byte(`{"disks":[],"batteries":""}`)); err != nil || len(h.Disks) != 0 {
		t.Errorf("no disks: %+v %v", h, err)
	}
}

func files(t *testing.T, m map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for k, v := range m {
		f := filepath.Join(dir, k)
		_ = os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(v+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestParseSmartctl(t *testing.T) {
	var d proto.DiskHealth
	parseSmartctl([]byte(`{"device":{"protocol":"ATA"},"model_name":"WDC WD10EZEX","serial_number":"WD-1","rotation_rate":7200,"smart_status":{"passed":true},
	 "ata_smart_attributes":{"table":[{"id":5,"raw":{"value":3}},{"id":187,"raw":{"value":9}},{"id":188,"raw":{"value":4295032833}},{"id":197,"raw":{"value":1}},{"id":198,"raw":{"value":0}}]},
	 "temperature":{"current":34},"power_on_time":{"hours":41000}}`), &d)
	if d.Verdict != "ok" || d.Kind != "hdd" || d.Bus != "SATA" || *d.Realloc != 3 || *d.Pending != 1 || *d.Uncorrect != 9 || *d.Temp != 34 || *d.Hours != 41000 {
		t.Errorf("SATA: %+v", d)
	}
	nvme := func(passed, warn string) proto.DiskHealth {
		d := proto.DiskHealth{Bus: "NVMe", Kind: "ssd"}
		parseSmartctl([]byte(`{"device":{"protocol":"NVMe"},"serial_number":"N1","smart_status":{"passed":`+passed+`},"nvme_smart_health_information_log":{"critical_warning":`+warn+`,"available_spare":100,"percentage_used":4,"media_errors":0}}`), &d)
		return d
	}
	if d := nvme("true", "0"); d.Verdict != "ok" || *d.Wear != 4 || *d.Spare != 100 || *d.Uncorrect != 0 {
		t.Errorf("NVMe: %+v", d)
	}
	if d := nvme("false", "2"); d.Verdict != "ok" {
		t.Errorf("a warm disk is not a failing one: %+v", d)
	}
	if d := nvme("false", "4"); d.Verdict != "failing" {
		t.Errorf("unreliable: %+v", d)
	}
	usb := proto.DiskHealth{ID: "sdb", Model: "Stick"}
	parseSmartctl([]byte(`{"smartctl":{"exit_status":1,"messages":[{"string":"/dev/sdb: Unknown USB bridge"}]}}`), &usb)
	if usb.Verdict != "" || usb.ID != "sdb" {
		t.Errorf("USB stick: %+v", usb)
	}
}

func TestSysHealth(t *testing.T) {
	emmc := sysMMC(files(t, map[string]string{"size": "61071360", "device/name": "DG4032", "device/type": "MMC", "device/life_time": "0x01 0x0a", "device/pre_eol_info": "0x01"}), "mmcblk0")
	if emmc.Verdict != "ok" || *emmc.Wear != 90 || emmc.Model != "DG4032" {
		t.Errorf("eMMC: %+v", emmc)
	}
	sd := sysMMC(files(t, map[string]string{"size": "61071360", "device/name": "SC32G", "device/type": "SD"}), "mmcblk0")
	if sd.Verdict != "" || sd.Wear != nil {
		t.Errorf("SD card: %+v", sd)
	}
	b := sysBatteries(files(t, map[string]string{
		"BAT0/type": "Battery", "BAT0/charge_full": "3000000", "BAT0/charge_full_design": "5000000", "BAT0/cycle_count": "431",
		"AC/type": "Mains", "hidpp_0/type": "Battery", "hidpp_0/scope": "Device"}))
	if len(b) != 1 || *b[0].Capacity != 60 || *b[0].Cycles != 431 {
		t.Errorf("batteries: %+v", b)
	}
}

func TestMacHealth(t *testing.T) {
	const head = `<?xml version="1.0" encoding="UTF-8"?><!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd"><plist version="1.0"><dict>`
	if v := plistValues(head + `<key>AllDisks</key><array><string>disk0</string><string>disk0s1</string></array><key>WholeDisks</key><array><string>disk0</string><string>disk4</string></array></dict></plist>`)["WholeDisks"]; len(v) != 2 || v[1] != "disk4" {
		t.Errorf("disks: %q", v)
	}
	d := parseDiskutil(head+`<key>BusProtocol</key><string>Apple Fabric</string><key>MediaName</key><string>APPLE SSD AP0512Q</string><key>SMARTDeviceSpecificKeysMayVaryNotGuaranteed</key><dict><key>AVAILABLE_SPARE</key><integer>100</integer><key>MEDIA_ERRORS_0</key><integer>0</integer><key>PERCENTAGE_USED</key><integer>3</integer><key>TEMPERATURE</key><integer>306</integer></dict><key>SMARTStatus</key><string>Verified</string><key>SolidState</key><true/><key>TotalSize</key><integer>500277792768</integer></dict></plist>`, "disk0")
	if d.Verdict != "ok" || d.Kind != "ssd" || *d.Wear != 3 || *d.Temp != 33 || *d.Uncorrect != 0 || d.Size != 500277792768 {
		t.Errorf("internal: %+v", d)
	}
	if d := parseDiskutil(head+`<key>SMARTStatus</key><string>Not Supported</string></dict></plist>`, "disk4"); d.Verdict != "" {
		t.Errorf("USB: %+v", d)
	}
	b := parseMacPower([]byte(`{"SPPowerDataType":[{"_name":"spbattery_information","sppower_battery_health_info":{"sppower_battery_cycle_count":512,"sppower_battery_health":"Good","sppower_battery_health_maximum_capacity":"84%"},"sppower_battery_model_info":{"sppower_battery_device_name":"bq20z451","sppower_battery_serial_number":"F8Y1"}},{"_name":"sppower_information"}]}`))
	if len(b) != 1 || *b[0].Capacity != 84 || *b[0].Cycles != 512 || b[0].Service {
		t.Errorf("battery: %+v", b)
	}
}
