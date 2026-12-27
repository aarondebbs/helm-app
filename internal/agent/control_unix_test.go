//go:build !windows

package agent

import (
	"strings"
	"testing"
)

const sampleIOReg = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><array>
<dict><key>idVendor</key><integer>1507</integer><key>idProduct</key><integer>1552</integer><key>USB Product Name</key><string>USB2.0 Hub</string>
<key>blob</key><data>AAEC</data>
<key>IORegistryEntryChildren</key><array>
 <dict><key>idVendor</key><integer>1921</integer><key>idProduct</key><integer>21889</integer>
 <key>USB Vendor Name</key><string>SanDisk</string><key>USB Product Name</key><string>Ultra</string><key>USB Serial Number</key><string>4c53 0001</string>
 <key>IORegistryEntryChildren</key><array><dict><key>IOClass</key><string>IOUSBMassStorageDriver</string><key>IORegistryEntryChildren</key><array>
  <dict><key>BSD Name</key><string>disk4</string><key>Whole</key><true/><key>IORegistryEntryChildren</key><array>
   <dict><key>BSD Name</key><string>disk4s2</string><key>Whole</key><false/><key>IORegistryEntryChildren</key><array>
    <dict><key>BSD Name</key><string>disk5</string><key>Whole</key><true/><key>IORegistryEntryChildren</key><array><dict><key>BSD Name</key><string>disk5s1</string></dict></array></dict>
   </array></dict></array></dict></array></dict></array></dict>
 <dict><key>idVendor</key><integer>1133</integer><key>idProduct</key><integer>50475</integer><key>USB Product Name</key><string>Mouse</string></dict>
</array></dict>
</array></plist>`

func TestParseIORegDisks(t *testing.T) {
	d, err := parseIORegDisks([]byte(sampleIOReg))
	if err != nil || len(d) != 1 {
		t.Fatalf("%+v %v", d, err)
	}
	if d[0].ID != "0781:5581:4C530001" || d[0].Name != "SanDisk Ultra" || d[0].Dev != "disk4" || strings.Join(d[0].Parts, " ") != "disk4 disk4s2 disk5 disk5s1" {
		t.Fatalf("%+v", d[0])
	}
	if !macOnDisk("disk5s1", d[0].Parts) || macOnDisk("disk55s1", d[0].Parts) || macOnDisk("disk1s1", d[0].Parts) {
		t.Fatal("macOnDisk")
	}
	if d, err := parseIORegDisks(nil); err != nil || len(d) != 0 {
		t.Fatal(d, err)
	}
}

func TestParseMacApps(t *testing.T) {
	out := "    1     0 /sbin/launchd\n  500   501 /Applications/Google Chrome.app/Contents/MacOS/Google Chrome\n  501   501 /usr/libexec/x\n  88   89 /usr/sbin/mDNSResponder"
	seen := map[int]string{7: "gone"}
	ps := parseMacApps(out, seen)
	if len(ps) != 2 || len(seen) != 2 {
		t.Fatalf("%+v %v", ps, seen)
	}
	if blockedApp([]string{"google chrome"}, ps[0]) == "" || blockedApp([]string{"Safari"}, ps[0]) != "" {
		t.Fatal("matching")
	}
	if len(parseMacApps(out, seen)) != 0 {
		t.Fatal("seen programs come once")
	}
}
